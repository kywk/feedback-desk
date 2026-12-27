package automation

import (
	"context"
	"errors"

	"airedale/internal/platform"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

// PM owns a push queue. Its target cannot match a paired instance's
// definition UUID. Pin the policy revision even before the first reserve.
const pmSource = ` FROM tickets t
 JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id AND r.id=t.id
 JOIN source_bindings b ON b.id=s.binding_id
 JOIN workspaces w ON w.id=t.workspace_id
 JOIN organizations o ON o.id=t.organization_id
 JOIN analysis_policies p ON (p.organization_id,p.workspace_id)=(t.organization_id,t.workspace_id) `

const pmAllowed = ` w.state='active' AND o.state='active' AND w.auto_triage
 AND b.enabled AND b.kind='native' AND NOT EXISTS (SELECT FROM source_bindings WHERE kind='native' AND id<>b.id)
 AND NOT r.takeover AND r.deleted_at IS NULL AND r.status IN ('open','in_progress','reopened')
 AND t.source_revision=r.revision::text AND t.control='active' AND NOT t.write_blocked
 AND p.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}' `

// EnqueuePM runs in the intake transaction, with source and ticket locked.
// No matching policy leaves the original human workflow untouched.
func EnqueuePM(ctx context.Context, tx pgx.Tx, org, ws, ticket string) error {
	_, err := tx.Exec(ctx, `INSERT INTO tasks
 (organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT t.organization_id,t.workspace_id,$4,t.id,t.round,t.input_revision,t.source_revision,t.control_version,b.row_version,
 'pm','pm:'||t.control_version||':'||p.revision`+pmSource+`
 WHERE (t.organization_id,t.workspace_id,t.id)=($1,$2,$3) AND `+pmAllowed+`
 AND NOT EXISTS (SELECT FROM tasks k WHERE k.ticket_id=t.id AND k.stage='pm'
 AND (k.round,k.input_revision,k.control_version)=(t.round,t.input_revision,t.control_version)
 AND NOT k.write_blocked)
 FOR SHARE OF b,w,o,p ON CONFLICT DO NOTHING`, org, ws, ticket, platform.NewID())
	return err
}

type pmJob struct {
	Lease
	ticket, phase, execution string
}

func (j pmJob) lock(ctx context.Context, tx pgx.Tx) error {
	// Same lock order as intake and cancellation, including for obsolete tasks.
	for _, sql := range []string{
		"SELECT id FROM reports WHERE id=$1 FOR UPDATE",
		"SELECT id FROM tickets WHERE id=$1 FOR UPDATE",
	} {
		if err := tx.QueryRow(ctx, sql, j.ticket).Scan(nil); err != nil {
			return checked(err)
		}
	}
	return checked(tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE id=$1 AND ticket_id=$2 AND stage='pm' FOR UPDATE`, j.TaskID, j.ticket).Scan(nil))
}

func (j pmJob) allowed(ctx context.Context, tx pgx.Tx) error {
	return checked(tx.QueryRow(ctx, `SELECT 1`+pmSource+` JOIN tasks k ON k.ticket_id=t.id
 WHERE k.id=$1 AND NOT k.write_blocked AND `+pmAllowed+`
 AND k.target='pm:'||t.control_version||':'||p.revision
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 = (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 AND extract(epoch FROM clock_timestamp()-k.dispatched_at)<(p.policy->>'minutes')::numeric*60
 AND $2::bigint<=(p.policy->>'maxAttempts')::bigint FOR SHARE OF b,w,o,p`, j.TaskID, j.Token).Scan(nil))
}

func (j pmJob) block(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE tasks SET write_blocked=true WHERE id=$1 AND NOT write_blocked", j.TaskID)
	return err
}

func (j pmJob) manual(ctx context.Context, tx pgx.Tx) error {
	if err := j.block(ctx, tx); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE tickets t SET progress='manual' FROM tasks k
 JOIN reports r ON r.id=k.ticket_id AND r.revision::text=k.source_revision AND NOT r.takeover AND r.deleted_at IS NULL
 JOIN workspaces w ON w.id=k.workspace_id AND w.state='active'
 JOIN organizations o ON o.id=k.organization_id AND o.state='active'
 WHERE k.id=$1 AND t.id=k.ticket_id AND EXISTS (SELECT FROM source_refs s JOIN source_bindings b
 ON b.id=s.binding_id WHERE s.id=t.source_ref_id AND b.enabled AND b.row_version=k.binding_version)
 AND t.control='active' AND NOT t.write_blocked AND (k.round,k.input_revision,k.source_revision,k.control_version)
 =(t.round,t.input_revision,t.source_revision,t.control_version)`, j.TaskID)
	return err
}

const pmIdle = ` AND NOT EXISTS (SELECT FROM task_attempts a JOIN tasks x ON x.id=a.task_id
 WHERE x.ticket_id=k.ticket_id AND (a.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked')
 OR (x.id=k.id AND a.phase IN ('completed','released'))))
`

// Claim and reserve together. A crash can never leave a PM claim without
// its original route. Once committed, only reconciliation may recover it.
func claimPM(ctx context.Context, tx pgx.Tx) (pmJob, error) {
	j := pmJob{Lease: Lease{Holder: "pm-worker", AttemptID: platform.NewID().String()}}
	err := tx.QueryRow(ctx, `SELECT k.id,k.ticket_id
 FROM tasks k JOIN reports r ON r.id=k.ticket_id
 WHERE k.stage='pm' AND k.target LIKE 'pm:%' AND NOT k.write_blocked
 AND NOT EXISTS (SELECT FROM analysis_policies p WHERE (p.policy->>'maxParallel')::bigint
 <=(SELECT count(*) FROM agent_charges WHERE state='reserved'))
`+pmIdle+`
 ORDER BY k.dispatched_at,k.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).Scan(&j.TaskID, &j.ticket)
	if errors.Is(err, pgx.ErrNoRows) {
		return pmJob{}, nil
	}
	if err != nil {
		return pmJob{}, err
	}
	if err = j.lock(ctx, tx); err != nil {
		return pmJob{}, err
	}
	// A competing worker may have committed after our scan snapshot but
	// before the row lock. Refresh the attempt number and eligibility.
	err = tx.QueryRow(ctx, `SELECT 1+(SELECT count(*) FROM task_attempts WHERE task_id=k.id)
 FROM tasks k WHERE k.id=$1 AND NOT k.write_blocked`+pmIdle, j.TaskID).Scan(&j.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return pmJob{}, nil
	}
	if err != nil {
		return pmJob{}, err
	}
	if err = j.allowed(ctx, tx); errors.Is(err, ErrFenced) {
		return pmJob{}, j.manual(ctx, tx)
	} else if err != nil {
		return pmJob{}, err
	}
	err = pgx.BeginFunc(ctx, tx, func(sub pgx.Tx) error {
		_, e := sub.Exec(ctx, `INSERT INTO task_attempts
 (organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$2,id,$3,source_revision,control_version,binding_version,$4,clock_timestamp()+interval '60 seconds'
 FROM tasks WHERE id=$1`, j.TaskID, j.AttemptID, j.Token, j.Holder)
		if e != nil {
			return e
		}
		if _, e = routing.Reserve(ctx, sub, j.ticket, j.AttemptID); e != nil {
			return e
		}
		return checked(sub.QueryRow(ctx, `UPDATE task_attempts SET phase='sent_unknown'
 WHERE id=$1 AND phase='claimed' AND lease_until>clock_timestamp() RETURNING phase`, j.AttemptID).Scan(&j.phase))
	})
	if errors.Is(err, routing.ErrUnavailable) {
		return pmJob{}, j.manual(ctx, tx)
	}
	return j, err
}

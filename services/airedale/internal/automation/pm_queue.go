package automation

import (
	"context"
	"errors"

	"airedale/internal/intake"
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
	if err := intake.ReenterPM(ctx, tx, org, ws, ticket); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO tasks
 (organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,
 work_item_id,visit_id,subtask_key,item_input_revision,item_control_version)
 SELECT t.organization_id,t.workspace_id,$4,t.id,t.round,t.input_revision,t.source_revision,t.control_version,b.row_version,
 'pm','pm:'||t.control_version||':'||p.revision,
 wi.id,wi.current_visit_id,'pm',wi.input_revision,wi.control_version`+pmSource+intake.FirstAgentItem+` WHERE (t.organization_id,t.workspace_id,t.id)=($1,$2,$3) AND `+pmAllowed+`
 FOR SHARE OF b,w,o,p,wi ON CONFLICT (organization_id,workspace_id,visit_id,subtask_key) DO NOTHING`, org, ws, ticket, platform.NewID())
	return err
}

type pmJob struct {
	Lease
	ticket, phase, execution, issueType string
	input                               []byte
}

func (j pmJob) lock(ctx context.Context, tx pgx.Tx) error {
	// Same lock order as intake and cancellation, including for obsolete tasks.
	locks := []string{
		"SELECT id FROM reports WHERE id=$1 FOR UPDATE",
		"SELECT id FROM tickets WHERE id=$1 FOR UPDATE",
	}
	if j.Holder == externalHolder {
		locks[0] = "SELECT w.id FROM workspaces w JOIN tickets t ON t.workspace_id=w.id WHERE t.id=$1 FOR NO KEY UPDATE OF w"
	}
	for _, sql := range locks {
		if err := tx.QueryRow(ctx, sql, j.ticket).Scan(nil); err != nil {
			return checked(err)
		}
	}
	if err := tx.QueryRow(ctx, intake.LockItem, j.TaskID).Scan(nil); err != nil {
		return checked(err)
	}
	return checked(tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE id=$1 AND ticket_id=$2 AND stage='pm' FOR UPDATE`, j.TaskID, j.ticket).Scan(nil))
}

func (j pmJob) allowed(ctx context.Context, tx pgx.Tx) error {
	return checked(tx.QueryRow(ctx, `SELECT 1`+pmSource+` JOIN tasks k ON k.ticket_id=t.id
 WHERE k.id=$1 AND NOT k.write_blocked AND `+intake.CurrentTask+` AND `+pmAllowed+`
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
	if j.Holder == externalHolder {
		// External intake stays in human review throughout the attempt.
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE tickets t SET progress='manual' FROM tasks k
 JOIN reports r ON r.id=k.ticket_id AND r.revision::text=k.source_revision AND NOT r.takeover AND r.deleted_at IS NULL
 JOIN workspaces w ON w.id=k.workspace_id AND w.state='active'
 JOIN organizations o ON o.id=k.organization_id AND o.state='active'
 WHERE k.id=$1 AND t.id=k.ticket_id AND `+intake.CurrentTask+` AND EXISTS (SELECT FROM source_refs s JOIN source_bindings b
 ON b.id=s.binding_id WHERE s.id=t.source_ref_id AND b.enabled AND b.row_version=k.binding_version)
 AND t.control='active' AND NOT t.write_blocked AND (k.round,k.input_revision,k.source_revision,k.control_version)
 =(t.round,t.input_revision,t.source_revision,t.control_version)`, j.TaskID)
	return err
}

const pmIdle = ` AND ` + intake.CurrentTask + ` AND NOT EXISTS (SELECT FROM task_attempts a JOIN tasks x ON x.id=a.task_id
 WHERE x.work_item_id=k.work_item_id AND (a.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked')
 OR (x.id=k.id AND a.phase IN ('completed','released'))))
`

// Claim and reserve together. A crash can never leave a PM claim without
// its original route. Once committed, only reconciliation may recover it.
func claimPM(ctx context.Context, tx pgx.Tx) (pmJob, error) {
	return (pmQueue{holder: "pm-worker"}).claim(ctx, tx)
}

func (w pmQueue) claim(ctx context.Context, tx pgx.Tx) (pmJob, error) {
	j := pmJob{Lease: Lease{Holder: w.holder, AttemptID: platform.NewID().String()}}
	from := `SELECT k.id,k.ticket_id
 FROM tasks k JOIN reports r ON r.id=k.ticket_id
 WHERE k.stage='pm' AND k.target LIKE 'pm:%' AND NOT k.write_blocked
`
	lock := " FOR UPDATE OF r SKIP LOCKED"
	if w.holder == externalHolder {
		from = `SELECT k.id,k.ticket_id FROM tasks k
 WHERE k.stage='pm' AND k.target LIKE 'external:%' AND NOT k.write_blocked`
		// Lock workspace before ticket and task, then refresh eligibility.
		lock = ""
	}
	err := tx.QueryRow(ctx, from+`
 AND NOT EXISTS (SELECT FROM analysis_policies p WHERE (p.policy->>'maxParallel')::bigint
 <=(SELECT count(*) FROM agent_charges WHERE state='reserved'))
`+pmIdle+`
 ORDER BY k.dispatched_at,k.id LIMIT 1`+lock).Scan(&j.TaskID, &j.ticket)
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
	if err = w.check(ctx, tx, &j); errors.Is(err, ErrFenced) {
		return pmJob{}, j.manual(ctx, tx)
	} else if err != nil {
		return pmJob{}, err
	}
	err = pgx.BeginFunc(ctx, tx, func(sub pgx.Tx) error {
		_, e := sub.Exec(ctx, `INSERT INTO task_attempts
 (organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$2,id,$3,source_revision,control_version,binding_version,$4,clock_timestamp()+interval '120 seconds'
 FROM tasks WHERE id=$1`, j.TaskID, j.AttemptID, j.Token, j.Holder)
		if e != nil {
			return e
		}
		if _, e = j.reserve(ctx, sub); e != nil {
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

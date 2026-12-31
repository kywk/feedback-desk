// Package automation operates on existing work only. Callers authenticate,
// establish tenant scope, and roll back the transaction on any error.
package automation

import (
	"context"
	"errors"
	"time"

	"airedale/internal/intake"
	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

var ErrFenced = errors.New("automation lease or permission lost")

type Lease struct {
	AttemptID, TaskID, Holder string
	Token                     int64
	Until                     time.Time
}

func checked(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrFenced
	}
	return err
}

// Lock the mutable source before the ticket and task, as in the control API.
// Read versions AFTER obtaining locks. The binding, workspace and instance
// must stay authorized through the transaction, including result publication.
func lockWork(ctx context.Context, tx pgx.Tx, org, ws, task, holder string) error {
	// Pairing and revocation lock the instance before any task. Follow
	// that order during background recovery as well.
	if err := tx.QueryRow(ctx, `SELECT 1 FROM agent_instances i
 JOIN agent_definitions d ON d.id=i.definition_id JOIN providers p ON p.id=d.provider_id
 WHERE i.organization_id=$1 AND i.workspace_id=$2 AND i.id::text=$3 AND i.state='paired'
 AND p.enabled AND p.kind='external' AND p.protocol IN ('mcp','bridge')
 FOR SHARE OF i,d,p`, org, ws, holder).Scan(nil); err != nil {
		return checked(err)
	}
	args := []any{org, ws, task}
	for _, query := range []string{
		`SELECT 1 FROM tasks k JOIN tickets t ON t.id=k.ticket_id
 JOIN source_refs s ON s.id=t.source_ref_id JOIN reports r ON r.id=s.report_id
 WHERE (k.organization_id,k.workspace_id,k.id)=($1,$2,$3)
 AND r.deleted_at IS NULL AND r.status IN ('open','in_progress','reopened') FOR UPDATE OF r`,
		`SELECT 1 FROM tickets t JOIN tasks k ON k.ticket_id=t.id
 WHERE (k.organization_id,k.workspace_id,k.id)=($1,$2,$3) FOR UPDATE OF t`,
		`SELECT wi.id FROM work_items wi JOIN tasks k ON wi.id=k.work_item_id AND wi.ticket_id=k.ticket_id
 WHERE (k.organization_id,k.workspace_id,k.id)=($1,$2,$3) FOR SHARE OF wi`,
		`SELECT 1 FROM tasks WHERE (organization_id,workspace_id,id)=($1,$2,$3) AND NOT write_blocked FOR UPDATE`,
	} {
		if err := tx.QueryRow(ctx, query, args...).Scan(nil); err != nil {
			return checked(err)
		}
	}
	return checked(tx.QueryRow(ctx, `SELECT 1 FROM tasks k
 JOIN tickets t ON t.id=k.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id JOIN source_bindings b ON b.id=s.binding_id
 JOIN workspaces w ON w.id=k.workspace_id JOIN organizations o ON o.id=k.organization_id
 JOIN agent_instances i ON i.definition_id::text=k.target
 WHERE (k.organization_id,k.workspace_id,k.id)=($1,$2,$3)
 AND `+intake.CurrentTask+` AND w.state='active' AND o.state='active' AND b.kind='native' AND b.enabled
 AND i.id::text=$4 AND r.id=t.id
 AND t.control='active' AND NOT t.write_blocked AND t.source_revision=r.revision::text
 AND (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 = (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 FOR SHARE OF w,o,b`, org, ws, task, holder).Scan(nil))
}

// Claim never dispatches new work. A lost claim response may already have
// reached the holder, so even a claimed lease cannot silently be recycled.
func Claim(ctx context.Context, tx pgx.Tx, org, ws, taskID, holder string) (Lease, error) {
	if err := lockWork(ctx, tx, org, ws, taskID, holder); err != nil {
		return Lease{}, err
	}
	l := Lease{AttemptID: platform.NewID().String(), TaskID: taskID, Holder: holder}
	err := tx.QueryRow(ctx, `INSERT INTO task_attempts
 (organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT k.organization_id,k.workspace_id,$4,k.id,
 (SELECT coalesce(max(attempt),0)+1 FROM task_attempts WHERE task_id=k.id),
 k.source_revision,k.control_version,k.binding_version,$5,clock_timestamp()+interval '120 seconds'
 FROM tasks k WHERE (k.organization_id,k.workspace_id,k.id)=($1,$2,$3)
 AND NOT EXISTS (SELECT FROM task_attempts WHERE task_id=k.id AND phase NOT IN ('released','not_sent'))
 RETURNING lease_token,lease_until`, org, ws, taskID, l.AttemptID, holder).Scan(&l.Token, &l.Until)
	if err != nil {
		return Lease{}, checked(err)
	}
	return l, nil
}

func lockLease(ctx context.Context, tx pgx.Tx, org, ws string, l *Lease) (string, error) {
	var task, phase string
	err := tx.QueryRow(ctx, `SELECT task_id FROM task_attempts WHERE (organization_id,workspace_id,id)=($1,$2,$3)
 AND holder_ref=$4 AND lease_token=$5`, org, ws, l.AttemptID, l.Holder, l.Token).Scan(&task)
	if err != nil {
		return "", checked(err)
	}
	if l.TaskID != "" && l.TaskID != task {
		return "", ErrFenced
	}
	l.TaskID = task
	if err = lockWork(ctx, tx, org, ws, task, l.Holder); err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `SELECT a.phase,a.lease_until FROM task_attempts a JOIN tasks k ON k.id=a.task_id
 WHERE a.id=$1 AND a.phase IN ('claimed','running') AND least(a.lease_until,a.deadline_at)>clock_timestamp()
 AND (a.source_revision,a.control_version,a.binding_version)=(k.source_revision,k.control_version,k.binding_version)
 FOR UPDATE OF a`, l.AttemptID).Scan(&phase, &l.Until)
	return phase, checked(err)
}

func Guard(ctx context.Context, tx pgx.Tx, org, ws string, l Lease) error {
	phase, err := lockLease(ctx, tx, org, ws, &l)
	if err != nil {
		return err
	}
	if phase != "running" {
		return ErrFenced
	}
	return nil
}

// Authenticated heartbeat or submission is the first proof of execution.
func running(ctx context.Context, tx pgx.Tx, org, ws string, l *Lease, renew bool) error {
	phase, err := lockLease(ctx, tx, org, ws, l)
	if err != nil {
		return err
	}
	if phase == "running" && !renew {
		return nil
	}
	return checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='running',
 execution_ref=coalesce(execution_ref,id::text),started_at=coalesce(started_at,clock_timestamp()),
 lease_until=CASE WHEN $2 THEN least(deadline_at,clock_timestamp()+make_interval(secs=>lease_seconds)) ELSE lease_until END
 WHERE id=$1 AND lease_until>clock_timestamp() RETURNING lease_until`, l.AttemptID, renew).Scan(&l.Until))
}

func Heartbeat(ctx context.Context, tx pgx.Tx, org, ws string, l Lease) (Lease, error) {
	if err := running(ctx, tx, org, ws, &l, true); err != nil {
		return Lease{}, err
	}
	return l, nil
}

// Commit and the recorded result (including any local side effects) belong
// in one transaction. ACK recovery must never execute the result again.
func Commit(ctx context.Context, tx pgx.Tx, org, ws string, l Lease, receiptID string) error {
	if err := running(ctx, tx, org, ws, &l, false); err != nil {
		return err
	}
	return checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='committed_unacked',receipt_id=$2
 WHERE id=$1 AND phase='running' AND lease_until>clock_timestamp() RETURNING id`, l.AttemptID, receiptID).Scan(nil))
}

// MarkSending must commit before a push adapter attempts delivery. Recovery
// cannot distinguish a lost response from a successful send. Pull claims
// instead stay claimed until the authenticated first heartbeat or result.
func MarkSending(ctx context.Context, tx pgx.Tx, org, ws string, l Lease) error {
	phase, err := lockLease(ctx, tx, org, ws, &l)
	if err != nil {
		return err
	}
	if phase != "claimed" {
		return ErrFenced
	}
	return checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='sent_unknown'
 WHERE id=$1 AND phase='claimed' AND lease_until>clock_timestamp() RETURNING id`, l.AttemptID).Scan(nil))
}

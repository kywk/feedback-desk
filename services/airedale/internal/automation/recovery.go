package automation

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Control holds the source and ticket locks before fencing queued work.
// Never infer "not sent" from a missing execution_ref or an expired lease.
func StopTicket(ctx context.Context, tx pgx.Tx, org, ws, ticketID string) error {
	return cancel(ctx, tx, org, ws, ticketID, true)
}

func CancelTask(ctx context.Context, tx pgx.Tx, org, ws, taskID string) error {
	return cancel(ctx, tx, org, ws, taskID, false)
}

func cancel(ctx context.Context, tx pgx.Tx, org, ws, id string, all bool) error {
	tag, err := tx.Exec(ctx, `UPDATE tasks SET write_blocked=true
 WHERE organization_id=$1 AND workspace_id=$2 AND (CASE WHEN $4 THEN ticket_id ELSE id END)=$3`, org, ws, id, all)
	if err != nil {
		return err
	}
	if !all && tag.RowsAffected() == 0 {
		return ErrFenced
	}
	_, err = tx.Exec(ctx, `UPDATE task_attempts a SET phase='stopping' FROM tasks k
 WHERE k.organization_id=$1 AND k.workspace_id=$2 AND (CASE WHEN $4 THEN k.ticket_id ELSE k.id END)=$3
 AND a.task_id=k.id AND a.phase IN ('claimed','sent_unknown','running')`, org, ws, id, all)
	return err
}

// Ack is bookkeeping only. No result or externally visible write may be
// reconstructed from the attempt after a crash.
func Ack(ctx context.Context, tx pgx.Tx, org, ws, attemptID, receiptID string) error {
	tag, err := tx.Exec(ctx, `UPDATE task_attempts SET phase='completed'
 WHERE (organization_id,workspace_id,id,receipt_id)=($1,$2,$3,$4) AND phase='committed_unacked'`, org, ws, attemptID, receiptID)
	if err != nil || tag.RowsAffected() == 1 {
		return err
	}
	return checked(tx.QueryRow(ctx, `SELECT 1 FROM task_attempts
 WHERE (organization_id,workspace_id,id,receipt_id)=($1,$2,$3,$4) AND phase='completed'`, org, ws, attemptID, receiptID).Scan(nil))
}

// Reconcile consumes only durable observations from a trusted verifier.
// Agent cleanup reports are unverified, never stop or release evidence.
// Concurrent recovery is harmless: all transitions compare the old phase.
func Reconcile(ctx context.Context, tx pgx.Tx, org, ws, attemptID string) error {
	var phase, receipt, task, holder string
	var expired bool
	err := tx.QueryRow(ctx, `SELECT phase,coalesce(receipt_id::text,''),task_id,holder_ref,least(lease_until,deadline_at)<=clock_timestamp()
 FROM task_attempts WHERE (organization_id,workspace_id,id)=($1,$2,$3)`, org, ws, attemptID).Scan(&phase, &receipt, &task, &holder, &expired)
	if err != nil {
		return checked(err)
	}
	switch phase {
	case "committed_unacked":
		return Ack(ctx, tx, org, ws, attemptID, receipt)
	case "completed", "released", "not_sent":
		return nil
	case "claimed", "sent_unknown", "running":
		// Push attempts need remote lookup using the original reservation.
		if holder == "pm-worker" || holder == externalHolder || holder == engineeringHolder {
			return nil
		}
		err = lockWork(ctx, tx, org, ws, task, holder)
		if err != nil && !errors.Is(err, ErrFenced) {
			return err
		}
		if phase == "claimed" || phase == "sent_unknown" {
			tag, e := tx.Exec(ctx, `UPDATE task_attempts a SET phase='not_sent',reconciliation_id=c.id
 FROM operation_receipts c WHERE a.id=$1 AND a.phase=$2 AND c.target_ref=a.id::text
 AND c.action='reconcile' AND c.actor_ref='worker' AND c.state='recorded' AND c.checked_at IS NOT NULL
 AND c.result->>'status'='not_sent' AND c.result->>'proofRef' ~ '[^[:space:]]'`, attemptID, phase)
			if e != nil || tag.RowsAffected() == 1 {
				return e
			}
		}
		if !expired && err == nil && phase != "sent_unknown" {
			return nil
		}
		// Recheck after waiting for the ticket: a heartbeat may have won.
		tag, e := tx.Exec(ctx, `UPDATE task_attempts SET phase='stopping'
 WHERE id=$1 AND phase=$2 AND ($3 OR least(lease_until,deadline_at)<=clock_timestamp())`, attemptID, phase, err != nil || phase == "sent_unknown")
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
	}
	// The verified reconciliation binds both independent references to
	// this attempt. Never combine evidence from different executions.
	_, err = tx.Exec(ctx, `UPDATE task_attempts a SET phase='released',
 reconciliation_id=c.id,stop_receipt_id=s.id,release_receipt_id=r.id
 FROM operation_receipts c
 JOIN operation_receipts s ON s.target_ref=c.target_ref AND s.action='stop' AND s.external_ref=c.result->>'stopRef'
 JOIN operation_receipts r ON r.target_ref=c.target_ref AND r.action='release' AND r.external_ref=c.result->>'releaseRef'
 WHERE (a.organization_id,a.workspace_id,a.id)=($1,$2,$3) AND a.phase='stopping'
 AND c.target_ref=a.id::text AND c.action='reconcile' AND c.result->>'status' IN ('cancelled','failed')
 AND c.result->>'proofRef' ~ '[^[:space:]]'
 AND s.external_ref<>r.external_ref AND s.external_ref ~ '[^[:space:]]' AND r.external_ref ~ '[^[:space:]]'
 AND c.actor_ref='worker' AND s.actor_ref='worker' AND r.actor_ref='worker'
 AND c.checked_at IS NOT NULL AND s.checked_at IS NOT NULL AND r.checked_at IS NOT NULL
 AND c.state='recorded' AND s.state='recorded' AND r.state='recorded'`, org, ws, attemptID)
	return err
}

package automation

import (
	"context"
	"crypto/sha256"
	"fmt"

	"airedale/internal/gateway"
	"airedale/internal/platform"
	"airedale/internal/routing"
	"airedale/internal/triage"
	"github.com/jackc/pgx/v5"
)

func (j pmJob) observe(ctx context.Context, tx pgx.Tx, scope platform.Scope, s routing.Selection, r gateway.Receipt) error {
	org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
	id := j.AttemptID
	if j.execution != "" && r.ExecutionRef != "" && j.execution != r.ExecutionRef {
		return ErrFenced
	}
	// An opaque lookup key does not prove execution. Store it separately
	// when we cannot promote the lease to running.
	if j.execution == "" && r.ExecutionRef != "" && (j.phase == "stopping" || r.Status == "unknown" || r.Status == "failed" || r.Status == "cancelled") {
		_, err := tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,checked_at)
 VALUES($1,$2,$3,$4,'worker','remote','pm_lookup',$5,$6,'recorded',$7,clock_timestamp())`,
			org, ws, platform.NewID(), platform.NewID(), id, fmt.Sprintf("%x", sha256.Sum256([]byte(r.ExecutionRef))), r.ExecutionRef)
		if err != nil {
			return err
		}
	}
	if r.Status == "unsent" && j.phase == "sent_unknown" {
		if err := RecordVerification(ctx, tx, org, ws, j.Lease, Verification{Status: "not_sent", ProofRef: "gateway:" + id}); err != nil {
			return err
		}
		return routing.Release(ctx, tx, id)
	}
	if r.Status == "failed" || r.Status == "cancelled" {
		if j.phase != "stopping" {
			if err := j.stop(ctx, tx); err != nil {
				return err
			}
		}
		if !r.Stopped || !r.Reclaimed || r.ExecutionRef == "" ||
			r.StopRef == "" || r.ReleaseRef == "" || r.ReconciliationRef == "" ||
			r.StopRef == r.ReleaseRef || r.StopRef == r.ReconciliationRef || r.ReleaseRef == r.ReconciliationRef {
			return nil
		}
		// Both observations refer to this same execution. Keep separate
		// stop/release receipts only after the adapter verifies both flags.
		proof := Verification{Status: r.Status, ProofRef: r.ReconciliationRef, StopRef: r.StopRef, ReleaseRef: r.ReleaseRef}
		if err := RecordVerification(ctx, tx, org, ws, j.Lease, proof); err != nil {
			return err
		}
		if err := routing.Settle(ctx, tx, id, r.Tokens, nil); err != nil {
			return err
		}
		return Reconcile(ctx, tx, org, ws, id)
	}
	if j.phase == "stopping" {
		return nil
	}
	switch r.Status {
	case "running", "completed", "draft":
	default:
		return nil
	}
	if r.ExecutionRef == "" {
		if r.Status == "running" || j.execution != "" {
			return ErrFenced
		}
		r.ExecutionRef = id
	}
	// A lookup may confirm the execution but cannot extend its lease.
	if err := checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='running',
 execution_ref=coalesce(execution_ref,$2),started_at=coalesce(started_at,clock_timestamp())
 WHERE id=$1 AND phase IN ('sent_unknown','running') AND lease_until>clock_timestamp() RETURNING id`, id, r.ExecutionRef).Scan(nil)); err != nil {
		return err
	}
	if r.Status == "running" {
		return nil
	}
	if err := routing.Settle(ctx, tx, id, r.Tokens, nil); err != nil {
		return err
	}
	receipt := platform.NewID()
	digest := sha256.Sum256(r.Output)
	if r.Status == "draft" || s.Mode == "consultation" {
		digest = sha256.Sum256([]byte(r.Draft))
	}
	_, err := tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,checked_at)
 VALUES($1,$2,$3,$4,'worker','pm','result',$5,$6,'recorded',clock_timestamp())`,
		org, ws, receipt, platform.NewID(), id, fmt.Sprintf("%x", digest))
	if err != nil {
		return err
	}
	if err = checked(tx.QueryRow(ctx, `UPDATE task_attempts SET phase='committed_unacked',receipt_id=$2
 WHERE id=$1 AND phase='running' AND lease_until>clock_timestamp() RETURNING id`, id, receipt).Scan(nil)); err != nil {
		return err
	}
	if j.Holder == externalHolder {
		if r.Status != "completed" || s.Mode != "execution" {
			r.Output = nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO pm_results
 (organization_id,workspace_id,ticket_id,task_id,attempt_id,decision,result)
 VALUES($1,$2,$3,$4,$5,'handoff',$6)`, org, ws, j.ticket, j.TaskID, id, triage.Review(r.Output, externalEvidence(j.TaskID)))
		return err
	}
	if r.Status == "draft" || s.Mode == "consultation" {
		return triage.SaveDraft(ctx, tx, org, ws, j.ticket, j.TaskID, id, r.Draft)
	}
	if s.Mode != "execution" {
		return ErrFenced
	}
	return triage.Apply(ctx, tx, org, ws, j.ticket, j.TaskID, id, r.Output)
}

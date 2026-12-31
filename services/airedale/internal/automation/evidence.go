package automation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Verification is a trusted adapter's independent lookup of the original
// execution. Never populate it from a cleanup request or an agent callback.
type Verification struct {
	Status     string `json:"status"`
	ProofRef   string `json:"proofRef"`
	StopRef    string `json:"stopRef,omitempty"`
	ReleaseRef string `json:"releaseRef,omitempty"`
}

// RecordVerification accepts only conclusive evidence. The caller must
// authenticate the verifier and correlate its lookup with the given lease.
// A lost response can replay identical evidence, never replace it.
func RecordVerification(ctx context.Context, tx pgx.Tx, org, ws string, l Lease, v Verification) error {
	if strings.TrimSpace(v.ProofRef) == "" {
		return ErrFenced
	}
	switch v.Status {
	case "not_sent":
		if v.StopRef != "" || v.ReleaseRef != "" {
			return ErrFenced
		}
	case "cancelled", "failed":
		if strings.TrimSpace(v.StopRef) == "" || strings.TrimSpace(v.ReleaseRef) == "" || v.StopRef == v.ReleaseRef {
			return ErrFenced
		}
	default:
		return ErrFenced
	}
	var phase string
	if err := tx.QueryRow(ctx, `SELECT phase FROM task_attempts
 WHERE (organization_id,workspace_id,id,holder_ref,lease_token)=($1,$2,$3,$4,$5) FOR UPDATE`,
		org, ws, l.AttemptID, l.Holder, l.Token).Scan(&phase); err != nil {
		return checked(err)
	}
	if v.Status == "not_sent" {
		if phase != "claimed" && phase != "sent_unknown" && phase != "not_sent" {
			return ErrFenced
		}
	} else if phase != "stopping" && phase != "released" {
		return ErrFenced
	}
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	for _, item := range []struct{ action, ref string }{{"stop", v.StopRef}, {"release", v.ReleaseRef}, {"reconcile", v.ProofRef}} {
		if item.ref == "" {
			continue
		}
		tag, err := tx.Exec(ctx, `INSERT INTO operation_receipts
 (organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result,checked_at)
 VALUES($1,$2,$3,$4,'worker','verification',$5,$6,$7,'recorded',$8,$9,clock_timestamp())
 ON CONFLICT (organization_id,workspace_id,actor_ref,action,target_ref,operation_key) DO NOTHING`,
			org, ws, platform.NewID(), platform.NewID(), item.action, l.AttemptID, digest, item.ref, payload)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			if err = tx.QueryRow(ctx, `SELECT 1 FROM operation_receipts WHERE actor_ref='worker' AND operation_key='verification'
 AND action=$1 AND target_ref=$2 AND request_digest=$3 AND state='recorded'`, item.action, l.AttemptID, digest).Scan(nil); err != nil {
				return checked(err)
			}
		}
	}
	// Fence an undelivered claim atomically with the evidence. A heartbeat
	// must not start the attempt between verification and the next sweep.
	if v.Status == "not_sent" && phase != "not_sent" {
		return checked(tx.QueryRow(ctx, `UPDATE task_attempts a SET phase='not_sent',reconciliation_id=c.id
 FROM operation_receipts c WHERE a.id=$1 AND c.target_ref=a.id::text
 AND c.actor_ref='worker' AND c.operation_key='verification' AND c.action='reconcile'
 AND c.state='recorded' AND c.request_digest=$2 RETURNING a.id`, l.AttemptID, digest).Scan(nil))
	}
	return nil
}

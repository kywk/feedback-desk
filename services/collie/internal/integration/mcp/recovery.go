package mcp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"collie/internal/agent"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// A revoked credential can deposit one opaque cleanup report for its original
// attempt. It cannot learn task state or acknowledge cancellation. Only a
// separate trusted lookup can authenticate these references.
func (s Server) report(w http.ResponseWriter, r *http.Request) {
	var v struct {
		AttemptID           string
		LeaseToken          int64
		StopRef, ReleaseRef string
		ExitCode            int
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2048))
	if !ok || len(token) != 64 || err != nil || json.Unmarshal(raw, &v) != nil || len(v.StopRef) != 32 || len(v.ReleaseRef) != 32 || v.LeaseToken < 1 {
		w.WriteHeader(400)
		return
	}
	id, err := uuid.NewV7()
	if err == nil {
		err = s.scoped(r.Context(), func(tx pgx.Tx) error {
			_, err := tx.Exec(r.Context(), `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 select $1,a.organization_id,a.workspace_id,'cleanup:'||a.id::text,'report','external.cleanup',i.id::text,$2,'reconciling',$3
 from agent_attempts a join agent_instances i on
 ((not $7 and not a.trial and a.instance_id=i.id) or ($7 and a.trial and a.dispatch_snapshot#>>'{route,Instance}'=i.id::text))
 join operation_receipts o on o.id=a.receipt_id
 where i.credential_hash=$4 and a.id::text=$5 and a.lease_token=$6 and (case when $7 then a.dispatch_snapshot#>>'{route,Protocol}' else o.result#>>'{Route,Protocol}' end)='bridge'
 and a.state not in ('cancelled','failed','completed') for share of a
 on conflict do nothing`, id, digest(raw), v, digest([]byte(token)), v.AttemptID, v.LeaseToken, onlyTrials(r.Context()))
			return err
		})
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(200)
}

// Only trusted stop and release evidence can settle the corresponding report.
// A missing or conflicting report must never block a verified stop.
func recordCleanup(ctx context.Context, tx pgx.Tx, t agent.Task, proof, stop, release string) error {
	if t.Route.Source != "external" || t.Route.Protocol != "bridge" || proof == "" || stop == "" || release == "" || stop == release {
		return nil
	}
	_, err := tx.Exec(ctx, `update operation_receipts
 set state='recorded', checked_at=clock_timestamp(), external_ref=$1
 where organization_id=scope_id('app.organization_id') and workspace_id=scope_id('app.workspace_id')
 and action='external.cleanup' and actor_ref=$2 and operation_key='report' and target_ref=$3
 and state='reconciling' and result->>'AttemptID'=$4 and result->'LeaseToken'=to_jsonb($5::bigint)
 and result->>'StopRef'=$6 and result->>'ReleaseRef'=$7`,
		proof, "cleanup:"+t.Attempt, t.Route.Instance, t.Attempt, t.Lease, stop, release)
	return err
}

type Lookup func(context.Context, agent.Handle) (agent.Event, error)

// Reconcile runs only in the trusted worker. Lookup uses the original handle,
// never a new dispatch. The verifier must authenticate the returned proof.
func (s Server) Reconcile(ctx context.Context, id string, lookup Lookup) (agent.Task, error) {
	t, err := s.Store.Recover(ctx, s.Scope, id)
	if err != nil {
		return agent.Task{}, err
	}
	// Repair reports left pending by earlier workers using the committed proof.
	if t.Route.Source == "external" && t.Route.Protocol == "bridge" && (t.State == "cancelled" || t.State == "failed") {
		return t, s.scoped(ctx, func(tx pgx.Tx) error {
			return recordCleanup(ctx, tx, t, t.Proof, t.Stop, t.Release)
		})
	}
	if lookup == nil || t.Route.Source != "external" || t.State != "cancelling" && t.State != "reconciling" {
		return agent.Task{}, agent.ErrConflict
	}
	e, err := lookup(ctx, t.Handle())
	if err != nil {
		return agent.Task{}, err
	}
	if t.State == "cancelling" && e.Action != "cancelled" || t.State == "reconciling" && e.Action != "found" && e.Action != "found_completed" && e.Action != "found_failed" {
		return agent.Task{}, agent.ErrConflict
	}
	if e.Attempt != t.Attempt || e.Instance != t.Route.Instance || e.Lease != t.Lease {
		return agent.Task{}, agent.ErrConflict
	}
	return s.Store.Apply(ctx, s.Scope, id, e)
}

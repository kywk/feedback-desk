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
 from agent_attempts a join agent_instances i on a.instance_id=i.id join operation_receipts o on o.id=a.receipt_id
 where i.credential_hash=$4 and a.id::text=$5 and a.lease_token=$6 and o.result#>>'{Route,Protocol}'='bridge'
 on conflict do nothing`, id, digest(raw), v, digest([]byte(token)), v.AttemptID, v.LeaseToken)
			return err
		})
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.WriteHeader(200)
}

type Lookup func(context.Context, agent.Handle) (agent.Event, error)

// Reconcile runs only in the trusted worker. Lookup uses the original handle,
// never a new dispatch. The verifier must authenticate the returned proof.
func (s Server) Reconcile(ctx context.Context, id string, lookup Lookup) (agent.Task, error) {
	t, err := s.Store.Recover(ctx, s.Scope, id)
	if err != nil {
		return agent.Task{}, err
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

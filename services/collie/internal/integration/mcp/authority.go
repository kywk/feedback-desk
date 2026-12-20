package mcp

import (
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (p proof) ref(attempt string) string {
	b, _ := json.Marshal([]string{attempt, p.status, p.key, digest(p.result)})
	return digest(b)
}

// NewAuthority wraps the R7 policy and trusted lookup verifier. HTTP callers
// cannot choose a scope, assert recovery privileges or supply receipt metadata.
func NewAuthority(policy authority.Check, lookup authority.Authenticate) (*authority.Authority, error) {
	if policy == nil {
		return nil, agent.ErrDenied
	}
	check := func(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
		p, remote := ctx.Value(identityKey{}).(principal)
		if remote {
			if t.Route.Source != "external" || p.instance != t.Route.Instance || p.protocol != t.Route.Protocol {
				return authority.Decision{}, agent.ErrDenied
			}
			var ok bool
			if err := tx.QueryRow(ctx, `select true from agent_instances where id=$1 and credential_hash=$2 and revoked_at is null for share`, p.instance, p.hash).Scan(&ok); err != nil {
				return authority.Decision{}, err
			}
		}
		if e.Action == "unknown" {
			var expired bool
			if err := tx.QueryRow(ctx, "select clock_timestamp()>=$1::timestamptz", t.Until).Scan(&expired); err != nil {
				return authority.Decision{}, err
			}
			if !expired {
				return authority.Decision{}, agent.ErrConflict
			}
		}
		d, err := policy(ctx, tx, s, t, e)
		if remote {
			d.Recovery = false
			d.Revoke = false
		}
		return d, err
	}
	verify := func(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
		p, remote := ctx.Value(identityKey{}).(principal)
		if !remote && lookup != nil {
			r, err := lookup(ctx, tx, t, ref)
			// Verify and Apply share this transaction. Any rejected receipt
			// rolls back the cleanup update together with the task.
			if err == nil && (r.Status == "cancelled" || r.Status == "failed") {
				err = recordCleanup(ctx, tx, t, r.Proof, r.Stop, r.Release)
			}
			return r, err
		}
		ev, ok := ctx.Value(evidenceKey{}).(proof)
		if !remote || !ok || ev.ref(t.Attempt) != ref || p.instance != t.Route.Instance {
			return authority.Receipt{}, agent.ErrDenied
		}
		// Authenticated pull and submission are synchronous, unmetered operations.
		// Persist the client key and payload digest in the same transaction as Apply.
		id, err := uuid.NewV7()
		if err != nil {
			return authority.Receipt{}, err
		}
		tag, err := tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$4,$5,$6,'recorded') on conflict do nothing`, id, t.Attempt, ev.key, "external."+ev.status, p.instance, ref)
		if err != nil {
			return authority.Receipt{}, err
		}
		if tag.RowsAffected() != 1 {
			return authority.Receipt{}, agent.ErrConflict
		}
		return authority.Receipt{Source: "external", Provider: t.Route.Provider, Protocol: p.protocol, OperationKey: t.Attempt, Attempt: t.Attempt, External: t.Attempt, Context: p.instance, Proof: ref, Status: ev.status, Tokens: t.Tokens, Cost: t.Cost, Result: ev.result}, nil
	}
	return authority.New(check, verify)
}

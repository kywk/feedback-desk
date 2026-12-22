// Package mcp serves authenticated pulls for one server-selected workspace.
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Object = map[string]any
type Server struct {
	Store agent.Store
	Scope platform.Scope
	// Run must use an isolated checkout and return only authorized evidence IDs.
	Run func(context.Context, agent.Task, agent.Event, json.RawMessage) ([]string, error)
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func secret() string         { var b [32]byte; rand.Read(b[:]); return fmt.Sprintf("%x", b) }
func (s Server) scoped(ctx context.Context, fn func(pgx.Tx) error) error {
	return platform.WithScope(ctx, s.Store.DB, s.Scope, fn)
}

// Issue is called only after R7 has authenticated the registering administrator.
func (s Server) Issue(ctx context.Context, instance string) (string, error) {
	code := secret()
	id, err := uuid.NewV7()
	if err != nil {
		return "", err
	}
	err = s.scoped(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `insert into pairing_codes(id,organization_id,workspace_id,instance_id,digest)
 select $1,organization_id,workspace_id,id,$2 from agent_instances where id=$3 and credential_hash is null and revoked_at is null`, id, digest([]byte(code)), instance)
		if err == nil && tag.RowsAffected() != 1 {
			return agent.ErrDenied
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return code, nil
}

func (s Server) pair(ctx context.Context, code, protocol string) (Object, error) {
	token := secret()
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		var instance string
		if err := tx.QueryRow(ctx, `update pairing_codes set used_at=clock_timestamp() where digest=$1 and used_at is null and expires_at>clock_timestamp() returning instance_id::text`, digest([]byte(code))).Scan(&instance); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update agent_instances i set credential_hash=$1
 from agent_definitions d join ai_providers a on a.id=d.provider_id
 join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 where i.id=$2 and i.definition_id=d.id and i.credential_hash is null and i.revoked_at is null
 and a.enabled and a.kind='external' and g.revoked_at is null and 'invoke'=any(g.actions)
 and c.enabled and c.kind=$3`, digest([]byte(token)), instance, protocol)
		if err == nil && tag.RowsAffected() != 1 {
			return agent.ErrDenied
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return Object{"credential": token}, nil
}

type principal struct{ instance, hash, protocol string }
type identityKey struct{}
type evidenceKey struct{}
type proof struct {
	key, status string
	result      json.RawMessage
}

func (s Server) authenticate(ctx context.Context, token, protocol string) (context.Context, error) {
	p := principal{hash: digest([]byte(token)), protocol: protocol}
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select i.id::text from agent_instances i join agent_definitions d on d.id=i.definition_id
 join ai_providers a on a.id=d.provider_id join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 where i.credential_hash=$1 and i.revoked_at is null and a.enabled and a.kind='external' and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled and c.kind=$2`, p.hash, protocol).Scan(&p.instance)
	})
	return context.WithValue(ctx, identityKey{}, p), err
}

func (s Server) list(ctx context.Context, cursor string) (Object, error) {
	p := ctx.Value(identityKey{}).(principal)
	access, _ := ctx.Value(trialsKey{}).(trialAccess)
	ids := []string{}
	next := ""
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select a.trial,a.task_id::text,a.id::text,case when not a.trial then r.result end
 from agent_attempts a join operation_receipts r on r.id=a.receipt_id
 where ((not $4 and not a.trial and a.instance_id=$1) or ($3 and a.trial and r.state='recorded' and a.dispatch_snapshot#>>'{route,Instance}'=$1::uuid::text)) and a.state='dispatched' and a.lease_until>clock_timestamp() and a.task_id::text>$2 order by a.task_id limit 51`, p.instance, cursor, access.integration != nil, onlyTrials(ctx))
		if err != nil {
			return err
		}
		type item struct {
			trial       bool
			id, attempt string
			task        *agent.Task
		}
		tasks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
			var v item
			err := row.Scan(&v.trial, &v.id, &v.attempt, &v.task)
			return v, err
		})
		if err != nil {
			return err
		}
		for i, v := range tasks {
			if i == 50 {
				next = tasks[i-1].id
				break
			}
			if v.trial {
				if _, err := s.authorizeTrial(ctx, tx, access, p, v.attempt, "started"); err == nil {
					ids = append(ids, v.id)
				} else if !errors.Is(err, agent.ErrDenied) && !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				continue
			}
			if v.task == nil {
				return agent.ErrDenied
			}
			t := *v.task
			if t.Route.Instance != p.instance || t.Route.Protocol != p.protocol {
				continue
			}
			g, err := s.Store.Auth.Authorize(ctx, tx, s.Scope, t, agent.Event{Action: "started", Instance: p.instance, Attempt: t.Attempt, Lease: t.Lease})
			if err != nil {
				return err
			}
			if g.Workspace && g.Source && g.Egress && g.Digest == t.Authorization {
				ids = append(ids, t.Task)
			}
		}
		return nil
	})
	return Object{"taskIds": ids, "cursor": next}, err
}

type fields map[string]json.RawMessage

func (f fields) str(k string) string { var v string; json.Unmarshal(f[k], &v); return v }
func (s Server) call(ctx context.Context, name string, f fields) (Object, error) {
	if name == "task_list" {
		return s.list(ctx, f.str("cursor"))
	}
	p := ctx.Value(identityKey{}).(principal)
	if access, _ := ctx.Value(trialsKey{}).(trialAccess); access.integration != nil {
		if out, matched, err := s.trialCall(ctx, access, p, name, f); matched || err != nil {
			return out, err
		}
	}
	if onlyTrials(ctx) {
		return nil, agent.ErrDenied
	}
	var t agent.Task
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select r.result from agent_attempts a join operation_receipts r on r.id=a.receipt_id
 where a.instance_id=$1 and a.ended_at is null and (a.id::text=$2 or a.task_id::text=$3)`, p.instance, f.str("attemptId"), f.str("taskId")).Scan(&t)
	})
	if err != nil {
		return nil, err
	}
	if t.Route.Instance != p.instance || t.Route.Protocol != p.protocol || t.Route.Source != "external" {
		return nil, agent.ErrDenied
	}
	e := agent.Event{Instance: p.instance, Attempt: t.Attempt, Lease: t.Lease, Tokens: t.Tokens, Cost: t.Cost}
	key := f.str("operationKey")
	if name != "task_claim" {
		var lease int64
		if json.Unmarshal(f["leaseToken"], &lease) != nil || lease != t.Lease {
			return nil, agent.ErrConflict
		}
	}
	switch name {
	case "task_claim", "task_submit":
		evidence := proof{key: key, status: "running"}
		e.Action = "started"
		if name == "task_submit" {
			if t.State != "running" {
				return nil, agent.ErrConflict
			}
			e.Action = "completed"
			e.Result = f["result"]
			evidence.status = "completed"
			evidence.result = e.Result
		} else if t.State != "dispatched" {
			return nil, agent.ErrConflict
		}
		e.External = t.Attempt
		e.Context = p.instance
		e.OperationKey = t.Attempt
		e.Proof = evidence.ref(t.Attempt)
		ctx = context.WithValue(ctx, evidenceKey{}, evidence)
	case "task_heartbeat":
		e.Action = "heartbeat"
	case "task_tool_call":
		if s.Run == nil {
			return nil, agent.ErrDenied
		}
		var args struct{ Repository, Command string }
		if json.Unmarshal(f["arguments"], &args) != nil || strings.TrimSpace(args.Repository) == "" {
			return nil, agent.ErrInvalid
		}
		e.Action = "tool"
		e.Tool = f.str("tool")
		e.Repository = args.Repository
		e.Command = args.Command
		e.OperationKey = key
		e.ArgumentsDigest = digest(f["arguments"])
		ctx = context.WithValue(ctx, argumentsKey{}, f["arguments"])
	default:
		return nil, agent.ErrInvalid
	}
	updated, err := s.Store.Apply(ctx, s.Scope, t.Task, e)
	if e.Action == "tool" && errors.Is(err, agent.ErrConflict) && t.State == "running" {
		return s.toolReceipt(ctx, t, e, nil)
	}
	if err != nil {
		return nil, err
	}
	switch name {
	case "task_heartbeat":
		decision := "stop"
		if updated.CanContinue() {
			decision = "continue"
		}
		return Object{"decision": decision, "expiresAt": updated.Until}, nil
	case "task_submit":
		if updated.State == "completed" {
			return Object{"receiptId": updated.ReceiptID, "state": "validating"}, nil
		}
	case "task_claim":
		if updated.State == "running" {
			a := updated.Assignment()
			return Object{"attemptId": a.Attempt, "leaseToken": updated.Lease, "expiresAt": updated.Until, "deadline": a.Deadline, "tools": a.Tools, "instructionId": a.Instruction, "input": a.Input}, nil
		}
	case "task_tool_call":
		if updated.State == "running" {
			return s.runTool(ctx, updated, e, f["arguments"])
		}
	}
	return nil, agent.ErrConflict
}

type argumentsKey struct{}

func Arguments(ctx context.Context) json.RawMessage {
	v, _ := ctx.Value(argumentsKey{}).(json.RawMessage)
	return v
}

func (s Server) runTool(ctx context.Context, t agent.Task, e agent.Event, args json.RawMessage) (Object, error) {
	ctx, cancel := context.WithDeadline(ctx, t.Until)
	defer cancel()
	refs, err := s.Run(ctx, t, e, args)
	if err != nil {
		return nil, err
	}
	if refs == nil {
		return nil, agent.ErrInvalid
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" || seen[ref] {
			return nil, agent.ErrInvalid
		}
		seen[ref] = true
	}
	return s.toolReceipt(ctx, t, e, Object{"evidenceRefs": refs})
}

// Only an exact retry of an authorized, recorded operation can read evidence.
func (s Server) toolReceipt(ctx context.Context, t agent.Task, e agent.Event, result Object) (Object, error) {
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		g, err := s.Store.Auth.Authorize(ctx, tx, s.Scope, t, e)
		if err != nil {
			return err
		}
		if !g.Workspace || !g.Source || !g.Egress || g.Digest != t.Authorization {
			return agent.ErrDenied
		}
		// A runner can finish after cancellation or lease loss. Lock the live
		// attempt before returning evidence, including on receipt replay.
		var live bool
		if err := tx.QueryRow(ctx, `select true from agent_attempts
 where id=$1 and instance_id=$2 and lease_token=$3 and state='running'
 and lease_until>clock_timestamp() for share`, t.Attempt, e.Instance, e.Lease).Scan(&live); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return agent.ErrConflict
			}
			return err
		}
		if result == nil {
			err := tx.QueryRow(ctx, `select result from operation_receipts where actor_ref=$1 and operation_key=$2 and action=$3 and target_ref=$4 and request_digest=$5 and state='recorded' and clock_timestamp()<$6`, t.Attempt, e.OperationKey, "agent.tool."+e.Tool, e.Repository, e.ArgumentsDigest, t.Until).Scan(&result)
			if errors.Is(err, pgx.ErrNoRows) {
				return agent.ErrConflict
			}
			return err
		}
		tag, err := tx.Exec(ctx, `update operation_receipts set state='recorded',result=$3,checked_at=clock_timestamp() where actor_ref=$1 and operation_key=$2 and state='pending' and request_digest=$4`, t.Attempt, e.OperationKey, result, e.ArgumentsDigest)
		if err == nil && tag.RowsAffected() != 1 {
			return agent.ErrConflict
		}
		return err
	})
	return result, err
}

// Sweep never issues a second permit. Only a trusted lookup can resolve unknown work.
func (s Server) Sweep(ctx context.Context) error {
	if err := s.SweepTrials(ctx); err != nil {
		return err
	}
	var ids []string
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select task_id::text from agent_attempts where instance_id is not null and state in ('running','waiting_input','dispatched') and lease_until<=clock_timestamp()`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		t, err := s.Store.Recover(ctx, s.Scope, id)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if t.Route.Source != "external" || time.Now().Before(t.Until) {
			continue
		}
		_, err = s.Store.Apply(ctx, s.Scope, id, agent.Event{Action: "unknown", Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease})
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

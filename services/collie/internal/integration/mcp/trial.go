package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/agentadmin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type trialsKey struct{}
type onlyTrialsKey struct{}

func onlyTrials(ctx context.Context) bool {
	only, _ := ctx.Value(onlyTrialsKey{}).(bool)
	return only
}

// TrialsOnly prevents a management listener from falling through to any
// formal ticket transport, including pairing and cleanup.
func TrialsOnly(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), onlyTrialsKey{}, true)))
	})
}

type trialAccess struct {
	integration *agentadmin.Integration
	check       authority.Check
}

func (s Server) authorizeTrial(ctx context.Context, tx pgx.Tx, access trialAccess, p principal, attempt, action string) (agent.Task, error) {
	if access.integration == nil || access.check == nil || s.Store.Auth == nil {
		return agent.Task{}, agent.ErrDenied
	}
	t, err := access.integration.AuthorizePullTrial(ctx, tx, s.Scope, p.instance, p.protocol, p.hash, attempt)
	if err != nil {
		return agent.Task{}, err
	}
	d, err := access.check(ctx, tx, s.Scope, t, agent.Event{Action: action, Attempt: attempt, Instance: p.instance, Lease: t.Lease})
	if err != nil {
		return agent.Task{}, err
	}
	if !d.Caller || !d.Credential || !d.Source || !d.Egress || strings.TrimSpace(d.Revision) == "" {
		return agent.Task{}, agent.ErrDenied
	}
	return t, nil
}

// WithTrials opts a workspace listener into confirmed synthetic pulls. A
// single-ticket listener must keep using Server.ServeHTTP without this wrapper.
func (s Server) WithTrials(h *agentadmin.Integration, check authority.Check) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), trialsKey{}, trialAccess{h, check})))
	})
}

func (s Server) trialCall(ctx context.Context, access trialAccess, p principal, name string, f fields) (Object, bool, error) {
	var out Object
	var matched bool
	err := s.scoped(ctx, func(tx pgx.Tx) error {
		var attempt string
		err := tx.QueryRow(ctx, `select id::text from agent_attempts where trial and dispatch_snapshot#>>'{route,Instance}'=$1
 and (task_id::text=$2 or id::text=$3)`, p.instance, f.str("taskId"), f.str("attemptId")).Scan(&attempt)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		matched = true
		if name == "task_tool_call" {
			return agent.ErrDenied
		}
		action := map[string]string{"task_claim": "started", "task_heartbeat": "heartbeat", "task_submit": "completed"}[name]
		t, err := s.authorizeTrial(ctx, tx, access, p, attempt, action)
		if err != nil {
			return err
		}
		if name != "task_claim" {
			var lease int64
			if t.State != "running" || json.Unmarshal(f["leaseToken"], &lease) != nil || lease != t.Lease {
				return agent.ErrConflict
			}
		}
		state := "running"
		var output any
		var ref string
		switch name {
		case "task_claim", "task_submit":
			e := agent.Event{Instance: p.instance, Attempt: attempt, Lease: t.Lease, Action: "started", OperationKey: attempt, External: attempt, Context: p.instance}
			if name == "task_submit" {
				if !sampleResult(t.Input, f["result"]) {
					return agent.ErrInvalid
				}
				state = "completed"
				e.Action, e.Result = "completed", f["result"]
				output = Object{"sampleResult": e.Result, "requiresConfirmation": true}
			} else if t.State != "dispatched" {
				return agent.ErrConflict
			}
			evidence := proof{key: f.str("operationKey"), status: state, result: e.Result}
			e.Proof = evidence.ref(attempt)
			if err = s.Store.Auth.Verify(context.WithValue(ctx, evidenceKey{}, evidence), tx, t, e); err != nil {
				return err
			}
			ref = e.Proof
		case "task_heartbeat":
			if _, err = tx.Exec(ctx, "update agent_instances set last_seen_at=clock_timestamp() where id=$1", p.instance); err != nil {
				return err
			}
		default:
			return agent.ErrInvalid
		}
		var until *time.Time
		err = tx.QueryRow(ctx, `update agent_attempts set state=$2,output=$3,external_ref=id::text,context_ref=$4,
 ended_at=case when $2='completed' then clock_timestamp() end,
 lease_until=case when $2!='completed' then least($5::timestamptz,clock_timestamp()+interval '90 seconds') end
 where id=$1 and trial and lease_until>clock_timestamp() returning lease_until`, attempt, state, output, p.instance, t.Deadline).Scan(&until)
		if err != nil {
			return err
		}
		if name == "task_heartbeat" {
			out = Object{"decision": "continue", "expiresAt": until}
			return nil
		}
		if _, err = tx.Exec(ctx, "update agent_tasks set state=$2 where id=$1", t.Task, state); err != nil {
			return err
		}
		eventID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		label := "合成試跑已領件"
		if state == "completed" {
			if _, err = tx.Exec(ctx, "update work_items set state='completed' where id=$1 and stage='agent_trial'", t.Work); err != nil {
				return err
			}
			label = "合成試跑完成，結果僅供人工確認"
			var receiptID string
			if err = tx.QueryRow(ctx, `select id::text from operation_receipts where actor_ref=$1 and operation_key=$2
 and action='external.completed' and target_ref=$3 and request_digest=$4 and state='recorded'`, attempt, f.str("operationKey"), p.instance, ref).Scan(&receiptID); err != nil {
				return err
			}
			out = Object{"receiptId": receiptID, "state": "validating"}
		} else {
			out = Object{"attemptId": attempt, "leaseToken": t.Lease, "expiresAt": until, "deadline": t.Deadline, "tools": []string{}, "instructionId": t.Route.Instruction, "input": t.Input}
		}
		_, err = tx.Exec(ctx, `insert into agent_attempt_events(id,organization_id,workspace_id,attempt_id,event_key,kind,summary,evidence_ref)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$3,$4,$5)`, eventID, attempt, state, Object{"summary": label}, ref)
		return err
	})
	return out, matched, err
}

// Unknown execution remains fenced until a trusted reconciliation. Never
// change a formal dispatch or make a lost sample claimable again.
func (s Server) SweepTrials(ctx context.Context) error {
	return s.scoped(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `with stale as (
 update agent_attempts a set state='reconciling',lease_until=null
 where a.trial and a.state in ('dispatched','running') and a.dispatch_snapshot#>>'{route,Protocol}' in ('bridge','mcp')
 and (a.lease_until<=clock_timestamp() or not exists(select from agent_instances n where n.id::text=a.dispatch_snapshot#>>'{route,Instance}' and n.revoked_at is null))
 returning task_id)
 update agent_tasks set state='reconciling' where id in (select task_id from stale)`)
		return err
	})
}

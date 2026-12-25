package agentadmin

import (
	"context"
	"reflect"

	rt "agent-runtime"
	"collie-contracts/routing"
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
)

type trialResult struct {
	complete, measured bool
	tokens, cost       int64
	output             object
	event              agent.Event
	verify             authority.Authenticate
}

type trialHooks struct {
	check  func(context.Context) error
	result *trialResult
}

func (h trialHooks) Before(ctx context.Context) error                { return h.check(ctx) }
func (h trialHooks) Tool(context.Context, rt.Call) ([]string, error) { return nil, agent.ErrDenied }
func (h trialHooks) Record(_ context.Context, _ []byte, u rt.Usage) error {
	h.result.tokens, h.result.cost, h.result.measured = u.Input+u.Output, u.Cost, true
	return nil
}

func (v Site) execute(ctx context.Context, r sampleRun, check func(context.Context) error) (trialResult, error) {
	var out trialResult
	t := r.task
	if err := check(ctx); err != nil {
		return out, err
	}
	guard := r.guard(check)
	var executor agent.Executor
	switch r.Provider.Executor {
	case routing.Managed:
		l := v.Trial
		if l.InputPrice == nil || l.OutputPrice == nil {
			return out, agent.ErrDenied
		}
		cfg := rt.Config{BaseURL: v.Endpoint, Model: r.Provider.Resource, Protocol: t.Route.Protocol, Currency: l.Currency, InputPrice: *l.InputPrice, OutputPrice: *l.OutputPrice, MaxOutput: min(l.Tokens, 2048), MaxTurns: 1, Capabilities: t.Required, Key: v.secret, Bound: func(_ string, b []byte) (int64, error) { return int64(len(b)) + 256, nil }}
		raw, err := cfg.Run(ctx, rt.Job{Attempt: t.Attempt, Instruction: "Analyze only this synthetic sample. Do not use tools or take actions.", Input: t.Input, Required: t.Required, Tokens: l.Tokens, Cost: l.Cost, Currency: l.Currency}, trialHooks{check, &out})
		if err != nil {
			return out, err
		}
		out.output = object{"sampleResult": raw, "requiresConfirmation": true}
		out.complete = true
		return out, nil
	case routing.ExternalA2A:
		c, err := v.external(r.Provider, t.Route.Pin.Card)
		if err != nil {
			return out, err
		}
		if r.Mode == "consultation" {
			draft, err := c.Consult(ctx, t.Attempt, r.summary, check)
			if err != nil || !draft.RequiresConfirmation {
				return out, agent.ErrDenied
			}
			out.output = object{"draft": draft.Text, "requiresConfirmation": true}
			out.complete = true
			return out, nil
		}
		executor, err = c.Bind(t, guard)
		if err != nil {
			return out, err
		}
		out.verify = c.Authenticate
	case routing.Corgi:
		if r.Provider.Subproject == "" {
			return out, agent.ErrDenied
		}
		g, err := v.project(ctx, r.Provider, t.Route.Pin.Card)
		if err != nil {
			return out, err
		}
		executor, err = g.Bind(t, guard)
		if err != nil {
			return out, err
		}
		out.verify = g.Authenticate
	default:
		return out, agent.ErrDenied
	}
	event, err := executor.Send(ctx, t.Assignment())
	if err != nil && event.Action != "unaccepted" {
		return out, err
	}
	out.event = event
	if event.Action == "completed" {
		out.complete = true
		out.output = object{"sampleResult": event.Result, "requiresConfirmation": true}
	}
	return out, nil
}

func (h *Integration) finish(ctx context.Context, r sampleRun, out trialResult) error {
	t := r.task
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		s := request{Context: ctx, Tx: tx, org: r.Organization, ws: r.Workspace, action: "trial"}
		s.actor.UserID, s.actor.CredentialID = r.Actor, r.credential
		if err := s.scope(); err != nil {
			return err
		}
		live := s.admin() == nil
		if live {
			p, mode, err := s.check(r.role, Candidate{Definition: r.Definition, Level: t.Route.Pin.Level, Repos: []string{}})
			live = err == nil && p.DiscoveryRequest == r.Provider && mode == r.Mode && (p.Executor != routing.Corgi || p.Read && p.Cancel && mode == "execution")
		}
		var current bool
		if err := s.row(`select exists(select from policies p join source_bindings b on b.id=$2 where p.id=$1 and p.enabled and b.enabled_at is not null and b.writer_epoch=$3 and 'read'=any(b.allowed_actions)) and coalesce(lease_until>clock_timestamp(),false) from agent_attempts where id=$4 and trial and state=$5 and task_id=$6 and receipt_id=$7 and lease_token=$8 and ended_at is null for update`, t.Policy, r.binding, t.WriterEpoch, t.Attempt, t.State, t.Task, r.Operation, t.Lease).Scan(&current); err != nil {
			return err
		}
		live = live && current
		e := out.event
		if out.verify != nil && e.Proof == "" {
			live = false
		}
		unaccepted := false
		if out.verify != nil && e.Proof != "" {
			receipt, err := out.verify(ctx, tx, t, e.Proof)
			if err != nil || receipt.Attempt != t.Attempt || receipt.External != e.External || receipt.Context != e.Context || out.complete && receipt.Status != "completed" {
				live = false
			} else if r.Provider.Executor == routing.Corgi {
				unaccepted = receipt.Status == "unaccepted" && e.Action == "unaccepted" && e.Attempt == t.Attempt && receipt.Proof == e.Proof
			} else if r.Provider.Executor == routing.ExternalA2A {
				out.tokens, out.cost, out.measured = receipt.Tokens, receipt.Cost, true
			}
		}
		state, label := "reconciling", "試跑待核對，禁止重送"
		if unaccepted {
			state, label = "failed", "服務未受理試跑"
			out.output = nil
		} else if live && out.complete {
			state, label = "completed", "合成試跑完成，結果僅供人工確認"
		} else {
			out.output = nil
		}
		if out.measured {
			_, err := tx.Exec(ctx, `update agent_usage set quality=case when unit='cost' and source='managed' then 'estimated' else 'measured' end,amount=case when unit='cost' then $2::bigint/100000000::numeric else $3::bigint end,currency=case when unit='cost' then $4::text end where attempt_id=$1`, t.Attempt, out.cost, out.tokens, t.Currency)
			if err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `update agent_attempts set state=$2,output=$3,external_ref=nullif($4,''),context_ref=nullif($5,''),ended_at=case when $2 in ('completed','failed') then now() end,lease_until=case when $2='reconciling' and $10 then lease_until end,
 tokens=case when $6 then $7::bigint end,cost=case when $6 then $8::bigint/100000000::numeric end,currency=case when $6 then $9::text end where id=$1`, t.Attempt, state, out.output, e.External, e.Context, out.measured, out.tokens, out.cost, t.Currency, r.Provider.Executor == routing.Corgi)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "update agent_tasks set state=$2 where id=$1", t.Task, state); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "update work_items set state=$2 where id=$1", t.Work, state); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into agent_attempt_events(id,organization_id,workspace_id,attempt_id,event_key,kind,summary,evidence_ref) values($1,$2,$3,$4,$8,$5,$6,$7)`, id(), r.Organization, r.Workspace, t.Attempt, state, object{"summary": label}, first(e.Proof, r.Operation), "trial/"+t.State)
		return err
	})
}

func (r sampleRun) guard(check func(context.Context) error) func(context.Context, agent.Task, string) error {
	t := r.task
	return func(ctx context.Context, task agent.Task, op string) error {
		lookup := op == "lookup" && r.Provider.Executor == routing.Corgi && r.Mode == "execution"
		if (!lookup && (op != "send" || t.State != "dispatched")) || !reflect.DeepEqual(task, t) {
			return agent.ErrDenied
		}
		return check(ctx)
	}
}

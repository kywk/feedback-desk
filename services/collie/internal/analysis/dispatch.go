package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/queue"

	"github.com/jackc/pgx/v5"
)

var errNoRepositories = errors.New("no readable repositories")
var errManual = errors.New("analysis requires manual processing")

type planner interface {
	Plan(context.Context, pgx.Tx, platform.Scope, agent.Request, agent.Route, int64) (string, error)
}

func (e Engine) digest(ctx context.Context, tx pgx.Tx, r agent.Request, route agent.Route, n int64) (string, error) {
	a, ok := e.Agents.Auth.(planner)
	if !ok {
		return "", agent.ErrDenied
	}
	return a.Plan(ctx, tx, e.Scope, r, route, n)
}

func (e Engine) plan(ctx context.Context, tx pgx.Tx, r Run) (agent.Request, agent.Route, error) {
	j := r.Job
	var route agent.Route
	req := agent.Request{Task: id(), Work: j.ID, Version: j.Version, Policy: r.PolicyID, Phase: j.Stage, WorkLease: j.Token, WriterEpoch: j.Epoch, Key: "analysis:" + j.ID, Required: []string{"text"}, MaxTokens: r.Policy.TokenBudget}
	instance := e.Instance
	role := "pm"
	if j.Stage == "analysis" {
		role = "rd"
		instance = e.RDInstance
	}
	if e.Executor == nil || e.Agents.Auth == nil || e.Agents.DB == nil || req.MaxTokens <= 0 || role == "pm" && e.Conversation == nil || role == "rd" && (e.Decision == nil || e.SelectRepositories == nil) {
		return req, route, errManual
	}
	var summary, instruction string
	var pending bool
	err := tx.QueryRow(ctx, `select a.kind,coalesce(a.endpoint_mode,case when a.kind='corgi' then 'a2a_1.0' when a.kind='external' then c.kind else '' end),
 d.id::text,coalesce((select id::text from agent_instances where definition_id=d.id and a.kind='external' and revoked_at is null and credential_hash is not null and ($4::text='' or id::text=$4) order by id limit 1),''),
 i.version::text,coalesce(a.config->>'currency',''),(p.cost_limit*100000000)::bigint,clock_timestamp()+p.minutes*interval '1 minute',
 left(v.title||E'\n'||v.description,2048),
 exists(select from operation_receipts where target_ref=v.ticket_id::text and action='postMessage' and state in ('accepted','reconciling') and result ? 'analysisAction')
 from role_routes rr join agent_definitions d on d.id=rr.definition_id and d.role=rr.role
 join instructions i on i.id=d.instruction_id join ai_providers a on a.id=d.provider_id
 join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 join policies p on p.id=$1 join ticket_versions v on v.id=$2
 where rr.enabled and rr.role=$3 and p.cost_limit>0 order by rr.priority limit 1`, r.PolicyID, j.Version, role, instance).Scan(&route.Source, &route.Protocol, &route.Definition, &route.Instance, &instruction, &req.Currency, &req.MaxCost, &req.Deadline, &summary, &pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return req, route, errManual
	}
	if err != nil {
		return req, route, err
	}
	if req.Currency == "" {
		req.Currency = e.Currency
	}
	if pending || route.Source == "external" && route.Instance == "" || route.Protocol == "" || req.Currency == "" {
		return req, route, errManual
	}
	input := map[string]any{"schema_version": "1.0", "role": role, "ticket_ref": j.Ticket, "input_revision": strings.TrimPrefix(r.InputRevision, "i"), "summary": summary, "evidence_refs": []string{}, "task_ref": req.Task, "attempt_ref": id(), "policy_revision": r.PolicyRevision, "instruction_revision": instruction}
	if role == "rd" {
		repos, err := e.SelectRepositories(ctx, tx, r)
		if err != nil {
			return req, route, err
		}
		if len(repos) == 0 {
			return req, route, errNoRepositories
		}
		input["repositories"], input["stage"], input["acceptance_criteria"] = repos, "analysis", []string{}
		// R6 has no trusted path arguments. Only dispatch opaque evidence IDs.
		if e.Evidence != nil {
			refs, err := e.Evidence(ctx, tx, r, repos)
			if err != nil {
				return req, route, err
			}
			input["evidence_refs"] = refs
		}
	}
	req.Input, err = json.Marshal(input)
	if err != nil {
		return req, route, err
	}
	req.Authorization, err = e.digest(ctx, tx, req, route, 1)
	if errors.Is(err, agent.ErrDenied) {
		err = errManual
	}
	return req, route, err
}

func event(t agent.Task, action string) agent.Event {
	return agent.Event{Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease, Action: action}
}

func (e Engine) execute(ctx context.Context, j queue.Job, t agent.Task) (agent.Task, error) {
	ctx, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	if t.Route.Source == "external" {
		// Only the authenticated pull adapter may take this assignment.
		for {
			select {
			case <-ctx.Done():
				return t, ctx.Err()
			case <-time.After(time.Second):
			}
			current, err := e.Agents.Recover(ctx, e.Scope, t.Task)
			if err != nil {
				return t, err
			}
			if current.Attempt != t.Attempt {
				return t, agent.ErrConflict
			}
			switch current.State {
			case "completed", "failed", "cancelled":
				return current, nil
			case "cancelling":
				return current, agent.ErrDenied
			}
		}
	}
	if err := e.Queue.Validate(ctx, j); err != nil {
		return t, err
	}
	ev, err := e.Executor.Send(ctx, t.Assignment())
	if err != nil && ev.Action != "failed" {
		ev = event(t, "unknown")
	}
	for {
		t, err = e.Agents.Apply(ctx, e.Scope, t.Task, ev)
		if err != nil {
			return t, err
		}
		switch t.State {
		case "completed", "failed", "cancelled":
			return t, nil
		case "cancelling":
			return t, agent.ErrDenied
		case "reconciling":
		default:
			select {
			case <-ctx.Done():
				return t, ctx.Err()
			case <-time.After(time.Second):
			}
		}
		t, err = e.Agents.Recover(ctx, e.Scope, t.Task)
		if err != nil {
			return t, err
		}
		if t.State == "completed" || t.State == "failed" || t.State == "cancelled" {
			return t, nil
		}
		if t.State != "reconciling" {
			t, err = e.Agents.Apply(ctx, e.Scope, t.Task, event(t, "unknown"))
			if err != nil {
				return t, err
			}
		}
		ev, err = e.Executor.Lookup(ctx, t.Handle())
		if err != nil {
			return t, err
		}
		if ev.Action == "unknown" && t.State == "reconciling" {
			return t, agent.ErrConflict
		}
	}
}

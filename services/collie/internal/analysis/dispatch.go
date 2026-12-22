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

func (e Engine) plan(ctx context.Context, tx pgx.Tx, r Run, previous *agent.Task) (agent.Request, agent.Route, error) {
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
	var summary string
	var pending bool
	err := tx.QueryRow(ctx, `select (p.cost_limit*100000000)::bigint,clock_timestamp()+p.minutes*interval '1 minute',
 left(v.title||E'\n'||v.description,2048),
 exists(select from operation_receipts where target_ref=v.ticket_id::text and action='postMessage' and state in ('accepted','reconciling') and result ? 'analysisAction')
 from policies p join ticket_versions v on v.id=$2 where p.id=$1 and p.cost_limit>0`, r.PolicyID, j.Version).Scan(&req.MaxCost, &req.Deadline, &summary, &pending)
	if errors.Is(err, pgx.ErrNoRows) || pending {
		return req, route, errManual
	}
	if err != nil {
		return req, route, err
	}
	var repos []string
	input := map[string]any{"schema_version": "1.0", "role": role, "ticket_ref": j.Ticket, "input_revision": strings.TrimPrefix(r.InputRevision, "i"), "summary": summary, "evidence_refs": []string{}, "task_ref": req.Task, "attempt_ref": id(), "policy_revision": r.PolicyRevision}
	noRepos := false
	chain, err := agent.Candidates(ctx, tx, role, j.Stage, j.Version, repos)
	if err != nil {
		return req, route, err
	}
	for index, c := range chain {
		if c.Version == 0 && index > 0 {
			break
		}
		if previous != nil && (previous.Number >= int64(r.Policy.MaxAttempts) || previous.Route.Pin.Version != c.Version || previous.Route.Priority >= c.Priority) {
			continue
		}
		next := req
		var instruction, provider string
		route = agent.Route{Definition: c.Definition}
		err = tx.QueryRow(ctx, `select a.id::text,a.kind,coalesce(a.endpoint_mode,''),i.version::text,coalesce(a.config->>'currency','')
 from agent_definitions d join ai_providers a on a.id=d.provider_id and a.enabled join instructions i on i.id=d.instruction_id where d.id=$1`, c.Definition).Scan(&provider, &route.Source, &route.Protocol, &instruction, &next.Currency)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return req, route, err
		}
		if route.Claim() {
			err = tx.QueryRow(ctx, `select id::text from agent_instances x where definition_id=$1 and revoked_at is null and credential_hash is not null and ($2::text='' or id::text=$2)
 and max_parallel>(select count(*) from agent_attempts where instance_id=x.id and ended_at is null) order by id limit 1`, c.Definition, instance).Scan(&route.Instance)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return req, route, err
			}
		}
		if c.Version > 0 {
			next.MaxCost = min(next.MaxCost, c.Budget.CostLimit)
			next.MaxTokens = min(next.MaxTokens, c.Budget.TokenLimit)
			if next.Currency == "" {
				next.Currency = c.Budget.Currency
			}
			next.AllowFallback = c.Fallback || index > 0
		}
		if next.Currency == "" {
			next.Currency = e.Currency
		}
		if next.Currency == "" || next.MaxTokens <= 0 || next.MaxCost <= 0 {
			continue
		}
		candidateCtx := agent.WithRepositoryRoute(ctx, route)
		if role == "rd" {
			repos, err = e.SelectRepositories(candidateCtx, tx, r)
			if errors.Is(err, agent.ErrDenied) || errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return req, route, err
			}
			if len(repos) == 0 {
				noRepos = true
				continue
			}
			input["repositories"], input["stage"], input["acceptance_criteria"] = repos, "analysis", []string{}
		}
		input["instruction_revision"] = instruction
		input["evidence_refs"] = []string{}
		if role == "rd" && c.Level != "basic" && e.Evidence != nil {
			refs, err := e.Evidence(candidateCtx, tx, r, repos)
			if err != nil {
				return req, route, err
			}
			if refs != nil {
				input["evidence_refs"] = refs
			}
		}
		number := int64(1)
		if previous != nil {
			next.Task = previous.Task
			input["task_ref"] = next.Task
			next.Deadline = previous.Deadline
			number = previous.Number + 1
			next.MaxTokens = min(next.MaxTokens, previous.MaxTokens)
			next.MaxCost = min(next.MaxCost, previous.MaxCost)
			if next.Currency != previous.Currency || next.MaxTokens <= previous.Tokens || next.MaxCost <= previous.Cost {
				continue
			}
		}
		next.Input, err = json.Marshal(input)
		if err != nil {
			return req, route, err
		}
		if previous != nil && provider == previous.Route.Provider {
			continue
		}
		next.Authorization, err = e.digest(ctx, tx, next, route, number)
		// An otherwise authorized primary remains usable without retry rights.
		if index == 0 && next.AllowFallback && errors.Is(err, agent.ErrDenied) {
			next.AllowFallback = false
			next.Authorization, err = e.digest(ctx, tx, next, route, number)
		}
		if errors.Is(err, agent.ErrDenied) || errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		return next, route, err
	}
	if noRepos {
		return req, route, errNoRepositories
	}
	return req, route, errManual
}

func event(t agent.Task, action string) agent.Event {
	return agent.Event{Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease, Action: action}
}

func (e Engine) execute(ctx context.Context, j queue.Job, t agent.Task) (agent.Task, error) {
	ctx, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	if t.Route.Claim() {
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

package analysisworker

import (
	"collie-contracts/routing"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/agentadmin"
	"collie/internal/integration/openai"
	"collie/internal/platform"
	"collie/internal/verificationagent/remote"
	"github.com/jackc/pgx/v5"
)

func (w *Worker) route(t agent.Task) config {
	base := &w.cfg
	if t.Phase == "analysis" {
		base = w.cfg.RD
	}
	if base != nil {
		for _, c := range base.options() {
			if c.matches(t.Route) {
				return c
			}
		}
	}
	return config{}
}
func (w *Worker) remote(t agent.Task) remote.Config {
	q := w.engine.Queue
	role := "pm"
	if t.Phase == "analysis" {
		role = "rd"
	}
	return w.route(t).remote(q.Org, q.Workspace, role)
}
func (c config) approved(t agent.Task) bool {
	if c.Definition == "" || !c.matches(t.Route) || t.Currency != c.Currency || !slices.Equal(t.Required, []string{"text"}) {
		return false
	}
	var in struct {
		Role, Summary, Stage string
		Repositories         []string
		Criteria             []string `json:"acceptance_criteria"`
		Evidence             []string `json:"evidence_refs"`
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || in.Evidence == nil || json.Unmarshal(t.Input, &fields) != nil {
		return false
	}
	keys := []string{"schema_version", "role", "ticket_ref", "task_ref", "attempt_ref", "policy_revision", "instruction_revision", "input_revision", "summary", "evidence_refs"}
	switch t.Phase {
	case "triage":
		if in.Role != "pm" || len(in.Evidence) > 0 {
			return false
		}
	case "analysis":
		if in.Role != "rd" || in.Stage != "analysis" || len(in.Repositories) == 0 || in.Criteria == nil || len(in.Criteria) > 0 {
			return false
		}
		keys = append(keys, "stage", "repositories", "acceptance_criteria")
	default:
		return false
	}
	if len(fields) != len(keys) {
		return false
	}
	for _, key := range keys {
		if fields[key] == nil {
			return false
		}
	}
	return slices.Contains(c.SummarySHA256, fmt.Sprintf("%x", sha256.Sum256([]byte(in.Summary))))
}

func (w *Worker) check(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
	var deny authority.Decision
	c := w.route(t)
	if s != w.engine.Scope || !c.approved(t) {
		return deny, agent.ErrDenied
	}
	// Only trusted service calls can recover an old attempt. The MCP authority
	// independently strips recovery rights from all remote calls.
	if e.Action == "recover" || e.Action == "cancel" || e.Action == "cancelled" {
		// Recovery may outlive access, but the task must still belong to this binding.
		var own bool
		err := tx.QueryRow(ctx, `select exists(select from work_items j join workflow_runs r on r.id=j.run_id
 join tickets x on x.id=r.ticket_id where j.id=$1 and r.version_id=$2 and x.binding_id=$3)`, t.Work, t.Version, c.Binding).Scan(&own)
		if err != nil {
			return deny, err
		}
		if !own {
			return deny, agent.ErrDenied
		}
		return authority.Decision{Caller: true, Recovery: true}, nil
	}
	// V1 instructions are immutable. FOR SHARE requires UPDATE, which collie_app lacks.
	route, ok := routing.Resolve(t.Route.Source, t.Route.Protocol)
	if !ok {
		return deny, agent.ErrDenied
	}
	if route.Executor == routing.Corgi || route.Executor == routing.ExternalA2A {
		role := "pm"
		if t.Phase == "analysis" {
			role = "rd"
		}
		if err := agentadmin.CheckCatalog(ctx, tx, t.Route.Definition, role); err != nil {
			return deny, err
		}
	}
	var external string
	err := tx.QueryRow(ctx, `select x.external_id from work_items j
 join ticket_versions v on v.id=$1 join tickets x on x.id=v.ticket_id
 join ai_providers a on a.id=$2 join connection_grants g on g.id=a.grant_id
 join connections c on c.id=g.connection_id join instructions i on i.id=$3
 join users u on u.id=scope_id('app.user_id')
 where j.id=$4 and j.lease_owner=$5 and x.binding_id=$6 and c.endpoint=$7
 and a.endpoint_mode=$11 and c.kind=$12 and (c.kind in ('bridge','mcp') or c.secret_id is not null) and (a.endpoint_mode='a2a_1.0' or g.resource_ref=$10) and (c.kind<>'a2a' or c.auth_scheme=$13) and u.kind='service' and (c.private_workspace_id is null or c.private_workspace_id=x.workspace_id)
 and (a.kind<>'managed' or i.body=$8) and (a.kind<>'corgi' or a.parent_ref=$9)
 for share of j,x,c,u`, t.Version, c.Provider, c.Instruction, t.Work, w.owner, c.Binding, c.Endpoint, c.Guide, c.Parent, c.Target, c.Protocol, route.ConnectionKind, c.Remote.AuthScheme).Scan(&external)
	if errors.Is(err, pgx.ErrNoRows) {
		return deny, agent.ErrDenied
	}
	if err != nil {
		return deny, err
	}
	if _, err = w.engine.Queue.Access(ctx, tx, c.Binding, external, "read"); err != nil {
		return deny, agent.ErrDenied
	}
	diff, err := w.comparison(ctx, tx, t)
	if err != nil {
		return deny, err
	}
	d := authority.Decision{Fallback: c.AllowFallback && t.Route.Pin.Version > 0 && t.Route.Pin.Reason != "manual", Caller: true, Recovery: true, Source: true, Credential: true, Egress: true, Revision: c.revision + diff.revision}
	if t.Phase == "analysis" {
		d.Repositories, err = w.repositories(ctx, tx, t, &d.References)
	}
	return d, err
}

func (w *Worker) authenticate(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	var r authority.Receipt
	if !w.route(t).matches(t.Route) {
		return r, agent.ErrDenied
	}
	route, ok := routing.Resolve(t.Route.Source, t.Route.Protocol)
	if !ok {
		return r, agent.ErrDenied
	}
	switch route.Executor {
	case routing.Corgi, routing.ExternalA2A:
		return w.remote(t).Authenticate(ctx, tx, t, ref)
	case routing.Managed:
		v, err := openai.Journal(w.route(t).Journal).Read(t, ref)
		if err != nil {
			return r, err
		}
		e := v.Event
		key, status := t.Attempt, e.Action
		switch status {
		case "started", "usage":
			status = "running"
		case "cancelled":
			key = "cancel/" + t.Attempt
			if e.OperationKey != key {
				return r, agent.ErrDenied
			}
		case "completed", "failed":
		default:
			return r, agent.ErrDenied
		}
		return authority.Receipt{TokenQuality: e.TokenQuality, CostQuality: e.CostQuality, Source: "managed", Provider: v.Provider, Protocol: v.Protocol, OperationKey: key, Attempt: e.Attempt, External: e.External, Context: e.Context, Proof: e.Proof, Stop: e.Stop, Release: e.Release, Status: status, Tokens: e.Tokens, Cost: e.Cost, Result: e.Result}, nil
	}
	return r, agent.ErrDenied
}

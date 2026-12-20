package analysisworker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/corgi"
	"collie/internal/integration/openai"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

func (c config) approved(t agent.Task) bool {
	if !c.matches(t.Route) || t.Phase != "triage" || t.Currency != c.Currency || !slices.Equal(t.Required, []string{"text"}) {
		return false
	}
	var in struct {
		Role, Summary string
		Evidence      []string `json:"evidence_refs"`
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || in.Role != "pm" || in.Evidence == nil || len(in.Evidence) > 0 || json.Unmarshal(t.Input, &fields) != nil {
		return false
	}
	keys := []string{"schema_version", "role", "ticket_ref", "task_ref", "attempt_ref", "policy_revision", "instruction_revision", "input_revision", "summary", "evidence_refs"}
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
	c := w.cfg
	if s != w.engine.Scope || !c.approved(t) {
		return deny, agent.ErrDenied
	}
	// Only trusted service calls can recover an old attempt. The MCP authority
	// independently strips recovery rights from all remote calls.
	if e.Action == "recover" || e.Action == "cancel" || e.Action == "cancelled" {
		return authority.Decision{Caller: true, Recovery: true}, nil
	}
	// V1 instructions are immutable. FOR SHARE requires UPDATE, which collie_app lacks.
	var external string
	err := tx.QueryRow(ctx, `select x.external_id from work_items j
 join ticket_versions v on v.id=$1 join tickets x on x.id=v.ticket_id
 join ai_providers a on a.id=$2 join connection_grants g on g.id=a.grant_id
 join connections c on c.id=g.connection_id join instructions i on i.id=$3
 join users u on u.id=scope_id('app.user_id')
 where j.id=$4 and j.lease_owner=$5 and x.binding_id=$6 and c.endpoint=$7
 and (a.kind='external' or c.secret_id is not null) and g.resource_ref=$10 and u.kind='service' and (c.private_workspace_id is null or c.private_workspace_id=x.workspace_id)
 and (a.kind<>'managed' or i.body=$8) and (a.kind<>'corgi' or a.parent_ref=$9)
 for share of j,x,c,u`, t.Version, c.Provider, c.Instruction, t.Work, w.owner, c.Binding, c.Endpoint, c.Guide, c.Parent, c.Target).Scan(&external)
	if errors.Is(err, pgx.ErrNoRows) {
		return deny, agent.ErrDenied
	}
	if err != nil {
		return deny, err
	}
	if _, err = w.engine.Queue.Access(ctx, tx, c.Binding, external, "read"); err != nil {
		return deny, agent.ErrDenied
	}
	return authority.Decision{Caller: true, Recovery: true, Source: true, Credential: true, Egress: true, Revision: c.revision}, nil
}

func (w *Worker) corgiConfig() corgi.Config {
	c, q := w.cfg, w.engine.Queue
	return corgi.Config{Origin: c.Endpoint, Parent: c.Parent, Organization: q.Org, Workspace: q.Workspace, Provider: c.Provider, Dir: c.Journal, Version: c.Version, PublicKey: c.PublicKey, Key: c.key}
}

func (w *Worker) authenticate(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	var r authority.Receipt
	if !w.cfg.matches(t.Route) {
		return r, agent.ErrDenied
	}
	switch t.Route.Source {
	case "corgi":
		g, err := corgi.Restore(w.corgiConfig())
		if err != nil {
			return r, err
		}
		return g.Authenticate(ctx, tx, t, ref)
	case "managed":
		v, err := openai.Journal(w.cfg.Journal).Read(t, ref)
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
		return authority.Receipt{Source: "managed", Provider: v.Provider, Protocol: v.Protocol, OperationKey: key, Attempt: e.Attempt, External: e.External, Context: e.Context, Proof: e.Proof, Stop: e.Stop, Release: e.Release, Status: status, Tokens: e.Tokens, Cost: e.Cost, Result: e.Result}, nil
	}
	return r, agent.ErrDenied
}

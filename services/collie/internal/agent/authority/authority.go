// Package authority supplies the transactional authorization boundary for agent.Store.
package authority

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Check must authenticate the caller (including lease owner or instance),
// check live source ACLs, pinned credential and destination, data classification,
// evidence, and exact tool arguments against paths, checkout and rule conditions.
// Tool must explicitly approve the current tool call. Revision binds these decisions and credential versions, stable across events.
// Approval includes R7's verification of the approval reference and plan.
// Use local trusted evidence only. Never call a provider inside the transaction.
type Check func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (Decision, error)
type Decision struct {
	Caller, Source, Credential, Egress, Tool, Recovery, Revoke, Approval, Fallback bool
	Revision                                                                       string
	References, Commands                                                           []string
	Repositories                                                                   map[string][]string // repository UUID -> permitted tools
}

// Authenticate verifies original bytes from proofRef against the pinned source,
// including status, usage, result bytes and both cleanup proofs. Return only
// authenticated fields. OperationKey is the dispatch attempt ID,
// except cancelled uses the trusted cancellation key supplied by the worker.
// Verify the currency against Task.Currency when authenticating cost.
type Authenticate func(context.Context, pgx.Tx, agent.Task, string) (Receipt, error)
type Receipt struct {
	Reconciled                                                                                         bool
	TokenQuality, CostQuality                                                                          string
	Source, Provider, Protocol, OperationKey, Attempt, External, Context, Proof, Stop, Release, Status string
	Tokens, Cost                                                                                       int64
	Result                                                                                             json.RawMessage
}
type Authority struct {
	check        Check
	authenticate Authenticate
}

var _ agent.Authority = (*Authority)(nil)

func New(check Check, authenticate Authenticate) (*Authority, error) {
	if check == nil || authenticate == nil {
		return nil, agent.ErrDenied
	}
	return &Authority{check, authenticate}, nil
}

type input struct {
	Role, Stage  string
	Ticket       string `json:"ticket_ref"`
	Task         string `json:"task_ref"`
	Attempt      string `json:"attempt_ref"`
	Revision     string `json:"input_revision"`
	Policy       string `json:"policy_revision"`
	Instruction  string `json:"instruction_revision"`
	Approval     string `json:"approval_ref"`
	Repositories []string
}

// Plan computes Request.Authorization before Dispatch using a scoped transaction,
// the intended attempt number and the same sparse Route as Dispatch. Dispatch
// independently reloads and compares the snapshot under lock.
func (a *Authority) Plan(ctx context.Context, tx pgx.Tx, s platform.Scope, r agent.Request, route agent.Route, number int64) (string, error) {
	var in input
	if json.Unmarshal(r.Input, &in) != nil {
		return "", agent.ErrInvalid
	}
	g, err := a.evaluate(ctx, tx, s, agent.Task{Request: r, Route: route, Attempt: in.Attempt, Number: number}, agent.Event{Action: "dispatch"}, true)
	return g.Digest, err
}

func (a *Authority) Authorize(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (agent.Grant, error) {
	return a.evaluate(ctx, tx, s, t, e, false)
}

func (a *Authority) evaluate(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event, plan bool) (agent.Grant, error) {
	var g agent.Grant
	if a == nil || a.check == nil || a.authenticate == nil || tx == nil {
		return g, agent.ErrDenied
	}
	var role, kind string
	err := tx.QueryRow(ctx, `select m.role,u.kind from users u
 join organization_members o on o.user_id=u.id and o.state='active'
 join organizations org on org.id=o.organization_id and org.state='active'
 join workspace_members w on w.member_id=o.id and w.state='active'
 join workspaces ws on ws.id=w.workspace_id and ws.state='active'
 join member_roles m on m.member_id=w.id
 where org.id=$1 and ws.id=$2 and u.id=$3 and u.disabled_at is null
 and u.id=scope_id('app.user_id') and m.role in ('admin','developer','reviewer')
 order by m.role limit 1 for share of u,o,org,w,ws`, s.OrganizationID, s.WorkspaceID, s.UserID).Scan(&role, &kind)
	if err != nil {
		return g, denyMissing(err)
	}
	var in input
	if e.Action != "revoke" {
		if json.Unmarshal(t.Input, &in) != nil || in.Task != t.Task || in.Attempt != t.Attempt || t.Number < 1 || role == "reviewer" && in.Role != "reviewer" {
			return g, agent.ErrDenied
		}
		if e.Action != "dispatch" {
			if err := persisted(ctx, tx, t, in, e.Action == "recover"); err != nil {
				return g, err
			}
		}
	}
	switch e.Action {
	case "dispatch", "started", "heartbeat", "tool", "usage", "wait", "resume", "unknown", "found", "found_completed", "found_failed", "completed", "failed":
	case "revoke", "recover", "cancel", "cancelled":
		d, err := a.check(ctx, tx, s, t, e)
		if err != nil {
			return g, err
		}
		if !d.Caller {
			return g, agent.ErrDenied
		}
		g.Recovery = d.Recovery && kind == "service"
		g.Revoke = e.Action == "revoke" && role == "admin" && d.Revoke
		if e.Action == "revoke" && !g.Revoke || e.Action == "recover" && !g.Recovery || !g.Recovery && !g.Revoke && !d.Source {
			return agent.Grant{}, agent.ErrDenied
		}
		g.Workspace = true
		g.Source = d.Source
		return g, nil
	default:
		return g, agent.ErrDenied
	}
	live, err := load(ctx, tx, &t, in, plan)
	if err != nil {
		return g, denyMissing(err)
	}
	d, err := a.check(agent.WithRepositoryRoute(ctx, t.Route), tx, s, t, e)
	if err != nil {
		return g, err
	}
	if !d.Caller || !d.Source || !d.Credential || !d.Egress || e.Action == "tool" && !d.Tool || strings.TrimSpace(d.Revision) == "" || t.AllowFallback && !d.Fallback {
		return g, agent.ErrDenied
	}
	g = agent.Grant{Workspace: true, Source: true, Egress: true, Approval: d.Approval, Fallback: d.Fallback, Recovery: d.Recovery && kind == "service", References: d.References, Commands: d.Commands, Capabilities: live.Capabilities, Repositories: d.Repositories}
	if strings.HasPrefix(e.Action, "found") && !g.Recovery {
		return agent.Grant{}, agent.ErrDenied
	}
	if t.Route.Pin.Level == "basic" {
		// Do not let a wider worker grant expose attachments through wait/resume or results.
		g.References = nil
	}
	for _, ref := range t.Route.Knowledge {
		if !slices.Contains(g.References, ref) {
			return agent.Grant{}, agent.ErrDenied
		}
	}
	if err = live.repositories(ctx, tx, t, in, g, e); err != nil {
		return agent.Grant{}, denyMissing(err)
	}
	// PostgreSQL jsonb changes object ordering and whitespace on reload.
	var payload map[string]any
	if json.Unmarshal(t.Input, &payload) != nil {
		return agent.Grant{}, agent.ErrInvalid
	}
	r := t.Request
	r.Authorization = ""
	r.Input = nil
	r.Deadline = r.Deadline.UTC()
	// Recovery and caller rights are checked per operation, separate from the plan.
	snapshot, err := json.Marshal([]any{s.OrganizationID.String(), s.WorkspaceID.String(), r, payload, t.Number, t.Route, live, d.Revision, d.Approval, d.Fallback, d.References, d.Commands, d.Repositories})
	if err != nil {
		return agent.Grant{}, err
	}
	g.Digest = fmt.Sprintf("%x", sha256.Sum256(snapshot))
	if !plan && g.Digest != t.Authorization {
		return agent.Grant{}, agent.ErrDenied
	}
	return g, nil
}

func denyMissing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return agent.ErrDenied
	}
	return err
}

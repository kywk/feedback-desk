package agentadmin

import (
	"context"
	"errors"
	"slices"

	"collie-contracts/routing"
	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

// DispatchInput comes from the worker's authorized job, never the HTTP body.
// Permit must be a transaction-local policy check (including data egress).
type DispatchInput struct {
	Ticket, Input, Role, Phase string
	Repositories, Required     []string
	Permit                     func(Plan) bool
}

type Plan struct {
	Candidate                                Candidate
	Provider                                 DiscoveryRequest
	Source, Protocol, Mode, Reason, Instance string
	Policy                                   int64
}

// PlanDispatch is for a first send only. A persisted attempt goes back to
// reconciliation, even if the current policy would prefer another route.
// The caller must persist the plan and attempt in the same scoped transaction.
func PlanDispatch(ctx context.Context, tx pgx.Tx, in DispatchInput) (Plan, error) {
	s := &request{Context: ctx, Tx: tx}
	var issue string
	var version int64
	if in.Permit == nil || !slices.Contains(roles, in.Role) || !nonempty(in.Phase) {
		return Plan{}, agent.ErrDenied
	}
	err := s.row(`select t.organization_id::text,t.workspace_id::text,t.row_version,coalesce(v.issue_type,'')
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.id=$1 and v.id=$2 and t.phase=$3 and t.control='active' and t.deleted_at is null and t.closed_at is null
 and t.status not in ('closed','resolved','cancelled') for update of t`, in.Ticket, in.Input, in.Phase).Scan(&s.org, &s.ws, &version, &issue)
	if err != nil {
		return Plan{}, err
	}
	var started bool
	err = s.row(`select exists(select from agent_tasks t join work_items j on j.id=t.work_id
 where t.input_version_id=$1 and t.role=$2 and j.stage=$3 and t.state<>'completed')`, in.Input, in.Role, in.Phase).Scan(&started)
	if err != nil {
		return Plan{}, err
	}
	if started {
		return Plan{}, agent.ErrConflict
	}
	a, err := s.collection(in.Role, in.Phase, true)
	if err != nil {
		return Plan{}, err
	}
	if a.active == 0 {
		return Plan{}, agent.ErrDenied
	}
	items, err := s.candidates(a, a.active)
	if err != nil {
		return Plan{}, err
	}
	var manual choice
	err = s.row(`select result->'Choice' from operation_receipts where target_ref=$1 and action='agent.selection' and state='recorded'
 and result#>>'{Choice,Role}'=$2 and result#>>'{Choice,Phase}'=$3 and result#>>'{Choice,Input}'=$4
 order by checked_at desc,id desc limit 1`, in.Ticket, in.Role, in.Phase, in.Input).Scan(&manual)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, err
	}
	if manual.Definition != "" && (manual.Policy != a.active || manual.Version != version) {
		return Plan{}, agent.ErrConflict
	}
	reason := "priority"
	for _, c := range items {
		if manual.Definition != "" && manual.Definition != c.Definition || !matches(c, issue, in.Repositories) {
			continue
		}
		p, mode, err := s.check(in.Role, c)
		if err != nil && !errors.Is(err, problem(422)) && !errors.Is(err, pgx.ErrNoRows) {
			return Plan{}, err
		}
		plan := Plan{Candidate: c, Provider: p.DiscoveryRequest, Source: p.Kind, Protocol: p.Protocol, Policy: a.active, Mode: mode, Reason: reason}
		if manual.Definition != "" {
			if manual.Provider != p.DiscoveryRequest {
				return Plan{}, agent.ErrDenied
			}
			plan.Reason = "manual_selection"
		}
		if err == nil && p.Executor == routing.Claim {
			err = s.row(`select id::text from agent_instances where definition_id=$1 and revoked_at is null and credential_hash is not null order by id limit 1 for share`, c.Definition).Scan(&plan.Instance)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return Plan{}, err
			}
		}
		if err == nil && mode == "execution" && subset(in.Required, c.Caps) && in.Permit(plan) {
			return plan, nil
		}
		if !c.Fallback || manual.Definition != "" {
			break
		}
		reason = "fallback_before_send"
	}
	return Plan{}, agent.ErrDenied
}

func matches(c Candidate, issue string, repos []string) bool {
	return (len(c.Types) == 0 || slices.Contains(c.Types, issue)) && (len(c.Repos) == 0 || len(repos) > 0 && subset(repos, c.Repos))
}

// CheckCatalog rejects removed aliases, rotated grants and consultation-only
// targets on existing execution paths, independently of discovery success.
func CheckCatalog(ctx context.Context, tx pgx.Tx, definition, role string) error {
	var ok bool
	return tx.QueryRow(ctx, `select true from agent_definitions d join ai_providers p on p.id=d.provider_id
 join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 join ai_catalogs a on a.provider_id=p.id and a.provider_version=p.row_version and a.connection_version=c.row_version
 and a.grant_version=g.row_version and a.scope_ref=d.params->>'scope_ref' and a.state='ready'
 cross join lateral jsonb_array_elements(a.targets) t
 where d.id=$1 and d.role=$2 and p.enabled and p.endpoint_mode='a2a_1.0'
 and g.revoked_at is null and g.actions @> array['invoke','discover'] and c.enabled and c.secret_id is not null
 and (c.private_workspace_id is null or c.private_workspace_id=p.workspace_id)
 and ((p.kind='external' and c.kind='a2a' and a.scope_ref=g.resource_ref)
 or (p.kind='corgi' and c.kind='corgi' and p.parent_ref=g.resource_ref and p.subproject_ref=a.scope_ref
 and exists(select from ai_bindings b where b.provider_id=p.id and b.gateway_ref=c.instance_key and b.parent_ref=p.parent_ref
 and b.subproject_ref=p.subproject_ref and b.state='active')))
 and t->>'alias'=d.target and t->>'cardDigest'=d.params->>'card_digest' and t->>'state'='available'
 and t->>'mode'='execution' and (t->'roles') ? d.role and (t->'capabilities') @> to_jsonb(d.capabilities)
 for share of p,g,c,a`, definition, role).Scan(&ok)
}

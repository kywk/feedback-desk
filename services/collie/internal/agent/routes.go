package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"collie-contracts/routing"
	"github.com/jackc/pgx/v5"
)

func (r Route) Claim() bool {
	x, ok := routing.Resolve(r.Source, r.Protocol)
	return ok && x.Executor == routing.Claim
}

type selection struct {
	Definition, Input string
	Policy, Version   int64
	Provider          selectedProvider
}

// Matches the persisted agentadmin.DiscoveryRequest without importing the HTTP layer.
type selectedProvider struct {
	Organization, Workspace, Provider, Connection, Grant, Resource, Gateway, Parent, Subproject, ExternalID, CreationKey, ETag string
	Executor                                                                                                                   routing.Executor
	CanCreate                                                                                                                  bool
	ProviderVersion, ConnectionVersion, GrantVersion                                                                           int64
}

type Candidate struct {
	choice                        *selection
	ID, Definition, Level, Reason string
	Version, Priority, Revision   int64
	Tools                         []string
	Fallback                      bool
	Conditions                    struct{ TicketTypes, RepositoryIds, Capabilities []string }
	Budget                        struct {
		TokenLimit, CostLimit int64
		Currency              string
	}
}

func (c Candidate) matches(issue string, repos []string) bool {
	if types := c.Conditions.TicketTypes; len(types) > 0 && !slices.Contains(types, issue) {
		return false
	}
	ids := c.Conditions.RepositoryIds
	if len(ids) == 0 {
		return true
	}
	if len(repos) == 0 {
		return false
	}
	for _, id := range repos {
		if !slices.Contains(ids, id) {
			return false
		}
	}
	return true
}

// Candidates returns the ordered chain permitted before any outbound call.
// A draft or an invalid explicit choice must never uncover a projection.
func Candidates(ctx context.Context, tx pgx.Tx, role, phase, version string, repos []string) ([]Candidate, error) {
	return candidates(ctx, tx, role, phase, version, repos, replay{})
}

// Only a completed RD review can supply the immutable selection version.
// Planning and in-flight checks always compare against the live ticket.
func candidates(ctx context.Context, tx pgx.Tx, role, phase, version string, repos []string, review replay) ([]Candidate, error) {
	var active int64
	err := tx.QueryRow(ctx, `select coalesce(active_version,0) from agent_rule_sets where role=$1 and phase=$2 for share`, role, phase).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		rows, err := tx.Query(ctx, `select id::text,definition_id::text,priority,row_version from role_routes where role=$1 and enabled order by priority for share`, role)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Candidate, error) {
			c := Candidate{Reason: "projection"}
			err := row.Scan(&c.ID, &c.Definition, &c.Priority, &c.Revision)
			return c, err
		})
	}
	if err != nil || active == 0 {
		return nil, err
	}
	var issue, ticket string
	var rowVersion int64
	if err = tx.QueryRow(ctx, "select coalesce(v.issue_type,''),v.ticket_id::text,t.row_version from ticket_versions v join tickets t on t.id=v.ticket_id and (t.current_revision=v.revision or $2) where v.id=$1 for share of t", version, review.history).Scan(&issue, &ticket, &rowVersion); err != nil {
		return nil, err
	}
	var choice selection
	err = tx.QueryRow(ctx, `select result->'Choice' from operation_receipts where action='agent.selection' and target_ref=$1 and state='recorded' and result->'Choice'->>'Role'=$2 and result->'Choice'->>'Phase'=$3 and result#>>'{Choice,Input}'=$4 order by checked_at desc,id desc limit 1 for share`, ticket, role, phase, version).Scan(&choice)
	manual := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if review.selectionVersion > 0 {
		if !manual || review.selectionVersion > rowVersion {
			return nil, nil
		}
		rowVersion = review.selectionVersion
	}
	if manual && (choice.Version != rowVersion || choice.Input != version || choice.Policy != active) {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `select id::text,definition_id::text,priority,row_version,conditions,data_level,tools,budget,fallback from agent_rules where role=$1 and phase=$2 and policy_version=$3 and enabled order by priority for share`, role, phase, active)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		c := Candidate{Version: active, Reason: "priority"}
		if err = rows.Scan(&c.ID, &c.Definition, &c.Priority, &c.Revision, &c.Conditions, &c.Level, &c.Tools, &c.Budget, &c.Fallback); err != nil {
			return nil, err
		}
		// RD needs the candidate to determine its readable repositories.
		if role == "rd" && phase == "analysis" && repos == nil {
			if types := c.Conditions.TicketTypes; len(types) > 0 && !slices.Contains(types, issue) {
				continue
			}
		} else if !c.matches(issue, repos) {
			continue
		}
		if manual {
			if choice.Definition != c.Definition {
				continue
			}
			c.choice = &choice
			c.Reason = "manual_selection"
			c.Fallback = false
		} else if len(out) > 0 {
			c.Reason = "fallback_before_send"
		}
		out = append(out, c)
		if !c.Fallback {
			break
		}
	}
	return out, rows.Err()
}

type Pin struct {
	SelectionVersion                                    int64 `json:",omitempty"`
	Rule, Level, Reason, Connection, Grant, Scope, Card string
	Version, Revision, ConnectionVersion, GrantVersion  int64
	Candidates                                          []string
}

// ResolveRoute is shared by planning, admission, live checks and adoption.
func ResolveRoute(ctx context.Context, tx pgx.Tx, t Task) (Route, []string, error) {
	var in struct {
		Role         string
		Repositories []string
		Instruction  string `json:"instruction_revision"`
	}
	if json.Unmarshal(t.Input, &in) != nil {
		return Route{}, nil, ErrInvalid
	}
	chain, err := Candidates(ctx, tx, in.Role, t.Phase, t.Version, in.Repositories)
	if err != nil {
		return Route{}, nil, err
	}
	var c Candidate
	r := Route{Definition: t.Route.Definition, Protocol: t.Route.Protocol, Instance: t.Route.Instance}
	for i, x := range chain {
		r.Pin.Candidates = append(r.Pin.Candidates, x.Definition)
		if x.Definition == r.Definition && c.ID == "" {
			if i > 0 && (x.Version == 0 && t.Number == 1 || x.Version != 0 && !t.AllowFallback) {
				return Route{}, nil, ErrDenied
			}
			c = x
		}
	}
	if c.ID == "" {
		return Route{}, nil, ErrDenied
	}
	r, caps, err := c.resolve(ctx, tx, in.Role, r)
	if err != nil {
		return Route{}, nil, err
	}
	if r.Source != t.Route.Source || t.Route.Pin.Rule != "" && !reflect.DeepEqual(r, t.Route) || c.Version > 0 && !c.permits(t, r, caps) {
		return Route{}, nil, ErrDenied
	}
	var ok bool
	err = tx.QueryRow(ctx, `select true from instructions i,ai_providers a where i.id=$1 and i.version::text=$2 and a.id=$3 and coalesce(nullif(a.config->>'currency',''),$4)=$4`, r.Instruction, in.Instruction, r.Provider, t.Currency).Scan(&ok)
	if err != nil {
		return Route{}, nil, err
	}
	return r, caps, nil
}

func (c Candidate) resolve(ctx context.Context, tx pgx.Tx, role string, r Route) (Route, []string, error) {
	pin := &r.Pin
	pin.Rule, pin.Level, pin.Reason, pin.Version, pin.Revision = c.ID, c.Level, c.Reason, c.Version, c.Revision
	r.Priority = c.Priority
	var caps, actions []string
	var kind, resource string
	err := tx.QueryRow(ctx, `select a.kind,a.id::text,a.row_version,d.target,d.capabilities,i.id::text,i.allowed_tools,i.allowed_commands,i.knowledge_refs,
 g.id::text,g.row_version,c.id::text,c.row_version,c.kind,g.actions,g.resource_ref,coalesce(d.params->>'scope_ref',''),coalesce(d.params->>'card_digest','')
 from agent_definitions d join instructions i on i.id=d.instruction_id and i.role=d.role
 join ai_providers a on a.id=d.provider_id and a.enabled and a.endpoint_mode=$3
 join connection_grants g on g.id=a.grant_id and g.revoked_at is null and 'invoke'=any(g.actions)
 join connections c on c.id=g.connection_id and c.enabled and (c.private_workspace_id is null or c.private_workspace_id=d.workspace_id)
 where d.id=$1 and d.role=$2 and (not $4 or c.kind in ('bridge','mcp') or c.secret_id is not null) for share of a,g,c`, r.Definition, role, r.Protocol, c.Version > 0).Scan(&r.Source, &r.Provider, &r.ProviderVersion, &r.Target, &caps, &r.Instruction, &r.Tools, &r.Commands, &r.Knowledge, &pin.Grant, &pin.GrantVersion, &pin.Connection, &pin.ConnectionVersion, &kind, &actions, &resource, &pin.Scope, &pin.Card)
	if err != nil {
		return Route{}, nil, err
	}
	if r.Claim() && r.Instance != "" {
		var paired bool
		if err = tx.QueryRow(ctx, `select true from agent_instances where id=$1 and definition_id=$2 and credential_hash is not null and revoked_at is null for share`, r.Instance, r.Definition).Scan(&paired); err != nil {
			return Route{}, nil, err
		}
	}
	resolved, ok := routing.Resolve(r.Source, r.Protocol)
	if !ok || resolved.ConnectionKind != kind || r.Claim() != (r.Instance != "") {
		return Route{}, nil, ErrDenied
	}
	if c.choice != nil {
		if role == "rd" {
			pin.SelectionVersion = c.choice.Version
		}
		current := selectedProvider{Provider: r.Provider, ProviderVersion: r.ProviderVersion, Connection: pin.Connection, ConnectionVersion: pin.ConnectionVersion, Grant: pin.Grant, GrantVersion: pin.GrantVersion, Resource: resource, Executor: resolved.Executor, CanCreate: slices.Contains(actions, "create_subproject")}
		err = tx.QueryRow(ctx, `select p.organization_id::text,p.workspace_id::text,c.instance_key,coalesce(p.parent_ref,''),coalesce(p.subproject_ref,''),
 coalesce(b.external_id,''),coalesce(b.creation_key,''),coalesce(k.etag,'')
 from ai_providers p join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 left join ai_bindings b on b.provider_id=p.id and b.gateway_ref=c.instance_key and b.parent_ref=p.parent_ref
 left join ai_catalogs k on k.provider_id=p.id and k.provider_version=p.row_version and k.grant_version=g.row_version and k.connection_version=c.row_version
 and k.scope_ref=coalesce(p.subproject_ref,p.parent_ref,g.resource_ref) where p.id=$1`, r.Provider).Scan(&current.Organization, &current.Workspace, &current.Gateway, &current.Parent, &current.Subproject, &current.ExternalID, &current.CreationKey, &current.ETag)
		if err != nil {
			return Route{}, nil, err
		}
		if current != c.choice.Provider {
			return Route{}, nil, ErrDenied
		}
	}
	if c.Version > 0 {
		if !c.validTools(r, caps) {
			return Route{}, nil, ErrDenied
		}
		r.Tools = slices.DeleteFunc(r.Tools, func(x string) bool { return !slices.Contains(c.Tools, x) })
		if c.Level != "development" {
			r.Tools = []string{}
		}
	}
	if resolved.Executor == routing.ExternalA2A || resolved.Executor == routing.Corgi {
		if c.Version == 0 || resolved.Executor == routing.ExternalA2A && resource != pin.Scope || !slices.Contains(actions, "discover") || pin.Card == "" || pin.Scope == "" || !slices.Contains(actions, "read") || !slices.Contains(actions, "cancel") {
			return Route{}, nil, ErrDenied
		}
		if err = checkCatalog(ctx, tx, r, role, caps); err != nil {
			return Route{}, nil, err
		}
	} else if c.Version > 0 && resource != r.Target {
		return Route{}, nil, ErrDenied
	}
	return r, caps, nil
}
func (c Candidate) permits(t Task, r Route, caps []string) bool {
	b := c.Budget
	if b.Currency != t.Currency || t.MaxTokens > b.TokenLimit || t.MaxCost > b.CostLimit || c.Reason == "fallback_before_send" && !t.AllowFallback {
		return false
	}
	if !c.validTools(r, caps) {
		return false
	}
	for _, required := range t.Required {
		if !slices.Contains(c.Conditions.Capabilities, required) {
			return false
		}
	}
	if c.Level == "basic" {
		p := parse(t.Input)
		if len(r.Knowledge) > 0 || !list(p["evidence_refs"], false, []string{}) || p["diff_refs"] != nil || p["deployment_ref"] != nil || p["run_refs"] != nil {
			return false
		}
	}
	if c.Level != "development" {
		if t.Phase == "repair" {
			return false
		}
		for _, v := range t.Required {
			if v != "text" && v != "structured" && (v != "image" || c.Level == "basic") {
				return false
			}
		}
	}
	return true
}

func checkCatalog(ctx context.Context, tx pgx.Tx, r Route, role string, caps []string) error {
	p := r.Pin
	var ok bool
	if r.Source == "corgi" {
		if err := tx.QueryRow(ctx, `select true from ai_bindings b join ai_providers a on a.id=b.provider_id join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id where b.gateway_ref=c.instance_key and b.subproject_ref=a.subproject_ref and b.provider_id=$1 and b.subproject_ref=$2 and b.parent_ref=a.parent_ref and b.parent_ref=g.resource_ref and b.state='active' for share of b`, r.Provider, p.Scope).Scan(&ok); err != nil {
			return err
		}
	}
	return tx.QueryRow(ctx, `select true from ai_catalogs k where provider_id=$1 and provider_version=$2 and grant_version=$3 and connection_version=$4 and scope_ref=$5 and state='ready'
 and (select count(*) from jsonb_array_elements(targets) x where x->>'alias'=$6)=1
 and exists(select from jsonb_array_elements(targets) x where x->>'alias'=$6 and x->>'cardDigest'=$7 and x->>'mode'='execution' and x->>'state'='available' and x->'roles' ? $8 and x->'capabilities' ?& $9::text[]) for share of k`, r.Provider, r.ProviderVersion, p.GrantVersion, p.ConnectionVersion, p.Scope, r.Target, p.Card, role, caps).Scan(&ok)
}

func (c Candidate) validTools(r Route, caps []string) bool {
	for _, v := range c.Conditions.Capabilities {
		if !slices.Contains(caps, v) {
			return false
		}
	}
	if c.Level == "development" {
		for _, tool := range c.Tools {
			if !slices.Contains(caps, tool) || !slices.Contains(r.Tools, tool) {
				return false
			}
		}
	}
	return true
}

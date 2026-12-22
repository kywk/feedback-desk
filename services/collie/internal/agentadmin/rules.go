package agentadmin

import (
	"bytes"
	"collie-contracts/routing"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"regexp"
	"slices"
)

var roles = []string{"pm", "rd", "reviewer", "qa"}
var money = regexp.MustCompile("^[A-Z]{3}$")

type Candidate struct {
	Definition string   `json:"definitionId"`
	Priority   int32    `json:"priority"`
	Types      []string `json:"ticketTypes"`
	Repos      []string `json:"repositoryIds"`
	Caps       []string `json:"capabilities"`
	Level      string   `json:"dataLevel"`
	Tools      []string `json:"tools"`
	Fallback   bool     `json:"fallback"`
	Tokens     int64    `json:"tokenLimit"`
	Cost       int64    `json:"costLimit"`
	Currency   string   `json:"currency"`
}

func (c *Candidate) UnmarshalJSON(data []byte) error {
	r := &http.Request{Body: io.NopCloser(bytes.NewReader(data))}
	return decode(r, object{"definitionId": &c.Definition, "priority": &c.Priority, "ticketTypes": &c.Types, "repositoryIds": &c.Repos, "capabilities": &c.Caps, "dataLevel": &c.Level, "tools": &c.Tools, "fallback": &c.Fallback, "tokenLimit": &c.Tokens, "costLimit": &c.Cost, "currency": &c.Currency})
}
func unique(values []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !nonempty(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return values != nil
}
func (c Candidate) valid() bool {
	for _, v := range c.Repos {
		if !valid(v) {
			return false
		}
	}
	return valid(c.Definition) && c.Priority >= 0 && unique(c.Types) && unique(c.Repos) && unique(c.Caps) && unique(c.Tools) && slices.Contains([]string{"basic", "deep", "development"}, c.Level) && c.Tokens >= 0 && c.Cost >= 0 && money.MatchString(c.Currency)
}

type rules struct {
	role, phase            string
	draft, active, version int64
}

func (s *request) collection(role, phase string, lock bool) (rules, error) {
	a := rules{role: role, phase: phase}
	if !slices.Contains(roles, role) || !nonempty(phase) {
		return a, problem(422)
	}
	q := `select draft_version,coalesce(active_version,0),row_version from agent_rule_sets where workspace_id=$1 and role=$2 and phase=$3`
	if lock {
		if _, err := s.Exec(s.Context, "select pg_advisory_xact_lock(hashtextextended($1,0))", s.ws+role+phase); err != nil {
			return a, err
		}
		q += " for update"
	}
	err := s.row(q, s.ws, role, phase).Scan(&a.draft, &a.active, &a.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, nil
	}
	return a, err
}
func (s *request) candidates(a rules, v int64) ([]Candidate, error) {
	var out []Candidate
	err := s.row(`select coalesce(jsonb_agg(conditions||budget||jsonb_build_object('definitionId',definition_id,'priority',priority,'dataLevel',data_level,'tools',tools,'fallback',fallback) order by priority),'[]')
 from agent_rules where workspace_id=$1 and role=$2 and phase=$3 and policy_version=$4 and (not $5 or enabled)`, s.ws, a.role, a.phase, v, s.action == "selection").Scan(&out)
	return out, err
}
func (s *request) readRules(r *http.Request) error {
	q := r.URL.Query()
	a, err := s.collection(q.Get("role"), q.Get("phase"), false)
	if err != nil {
		return err
	}
	v := a.draft
	switch q.Get("state") {
	case "active":
		v = a.active
	case "draft":
	default:
		return problem(400)
	}
	items, err := s.candidates(a, v)
	if err != nil {
		return err
	}
	s.etag = tag(a.version)
	s.result = object{"version": v, "role": a.role, "phase": a.phase, "candidates": items}
	return nil
}

func (s *request) changeRules(r *http.Request) error {
	var role, phase string
	var version int64
	var items []Candidate
	fields := object{"role": &role, "phase": &phase}
	if s.action == "save" {
		fields["candidates"] = &items
	} else {
		fields["version"] = &version
	}
	if err := decode(r, fields); err != nil {
		return err
	}
	a, err := s.collection(role, phase, true)
	if err != nil {
		return err
	}
	if err = s.matchVersion(a.version); err != nil {
		return err
	}
	if s.action == "save" {
		err = s.row(`insert into agent_rule_sets(organization_id,workspace_id,role,phase)values($1,$2,$3,$4)
 on conflict(organization_id,workspace_id,role,phase) do update set draft_version=agent_rule_sets.draft_version+1 returning draft_version,row_version`, s.org, s.ws, role, phase).Scan(&version, &a.version)
		if err != nil {
			return err
		}
		seen := map[int32]bool{}
		for _, c := range items {
			if !c.valid() || seen[c.Priority] {
				return problem(422)
			}
			seen[c.Priority] = true
			row, err := s.Exec(s.Context, `insert into agent_rules(id,organization_id,workspace_id,role,phase,policy_version,definition_id,priority,conditions,data_level,tools,budget,fallback)
 select $1,$2,$3,$4,$5,$6,id,$8,$9,$10,$11,$12,$13 from agent_definitions where id=$7 and role=$4`, id(), s.org, s.ws, role, phase, version, c.Definition, c.Priority, object{"ticketTypes": c.Types, "repositoryIds": c.Repos, "capabilities": c.Caps}, c.Level, c.Tools, object{"tokenLimit": c.Tokens, "costLimit": c.Cost, "currency": c.Currency}, c.Fallback)
			if err != nil {
				return err
			}
			if row.RowsAffected() != 1 {
				return problem(422)
			}
		}
	} else {
		if version < 1 || version != a.draft {
			return problem(412)
		}
		items, err = s.candidates(a, version)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return problem(422)
		}
		for _, c := range items {
			if !c.valid() {
				return problem(422)
			}
			if _, _, err = s.check(role, c); err != nil {
				return err
			}
		}
		for _, enabled := range []bool{false, true} {
			_, err = s.Exec(s.Context, `update agent_rules set enabled=$4 where workspace_id=$1 and role=$2 and phase=$3 and (case when $4 then policy_version=$5 else enabled end)`, s.ws, role, phase, enabled, version)
			if err != nil {
				return err
			}
		}
		err = s.row(`update agent_rule_sets set active_version=$4 where workspace_id=$1 and role=$2 and phase=$3 returning row_version`, s.ws, role, phase, version).Scan(&a.version)
		if err != nil {
			return err
		}
	}
	s.result = object{"version": version}
	s.etag = tag(a.version)
	return nil
}

func (s *request) check(role string, c Candidate) (provider, string, error) {
	var key, target string
	var params object
	var caps, tools []string
	err := s.row(`select d.provider_id::text,d.target,d.params,d.capabilities,i.allowed_tools from agent_definitions d join instructions i on i.id=d.instruction_id and i.role=d.role
 where d.id=$1 and d.role=$2 and (select count(*) from repositories where id::text=any($3::text[]))=cardinality($3::text[])`, c.Definition, role, c.Repos).Scan(&key, &target, &params, &caps, &tools)
	if err != nil {
		return provider{}, "", err
	}
	if !subset(c.Caps, caps) || !subset(c.Tools, tools) || !subset(c.Tools, caps) {
		return provider{}, "", problem(422)
	}
	p, err := s.provider(key)
	if err != nil {
		return p, "", err
	}
	alias := ""
	if p.Protocol == "a2a_1.0" {
		alias = target
	}
	name, expected, mode, err := p.target(alias, role, caps)
	if err != nil || name != target || expected["scope_ref"] != params["scope_ref"] || expected["card_digest"] != params["card_digest"] || mode == "consultation" && (c.Level != "basic" || len(c.Tools) > 0) {
		return p, "", problem(422)
	}
	if !p.allowsDecision(s.action, mode) {
		return p, "", problem(422)
	}
	return p, mode, nil
}

// Match ResolveRoute at activation and manual selection. Catalog discovery
// and definition creation remain independent of execution permissions.
func (p provider) allowsDecision(action, mode string) bool {
	if mode != "execution" || (action != "activate" && action != "selection") {
		return true
	}
	switch p.Executor {
	case routing.Corgi, routing.ExternalA2A:
		return p.Read && p.Cancel
	default:
		return true
	}
}

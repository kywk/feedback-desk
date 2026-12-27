package api

import (
	"errors"
	"regexp"
	"strings"

	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

func registerRouting(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/agent-rules", "saveAgentRules", agentRules)
	add("GET /api/v1/workspaces/{workspaceId}/agent-rules", "readAgentRules", agentRules)
	add("POST /api/v1/workspaces/{workspaceId}/agent-rules/activate", "activateAgentRules", agentRules)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/agent-selection", "listTicketAgents", ticketAgents)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/agent-selection", "selectTicketAgent", ticketAgents)
	add("GET /api/v1/workspaces/{workspaceId}/budget", "readBudget", agentBudget)
	add("PUT /api/v1/workspaces/{workspaceId}/budget", "replaceBudget", agentBudget)
	add("GET /api/v1/workspaces/{workspaceId}/tasks/{taskId}/events", "listAgentEvents", agentEvents)
	add("GET /api/v1/workspaces/{workspaceId}/agent-usage", "listAgentUsage", agentUsage)
	add("GET /api/v1/workspaces/{workspaceId}/agent-audit", "listAgentAudit", agentAudit)
}

func (q *request) routingAdmin() {
	q.authenticate()
	q.enter()
	require(q.admin(), 403)
	q.actor = q.member
}

var currencyCode = regexp.MustCompile("^[A-Z]{3}$")

func routingCurrency(m object) string {
	s, _ := m["currency"].(string)
	require(currencyCode.MatchString(s), 400)
	return s
}

func routeNumber(m object, key string) int64 {
	n, ok := m[key].(int64)
	require(ok && n >= 0, 400)
	return n
}

func routeStrings(m object, key string) []string {
	values, ok := m[key].([]string)
	require(ok && values != nil, 400)
	seen := map[string]bool{}
	for _, v := range values {
		require(!seen[v] && strings.TrimSpace(v) != "", 400)
		seen[v] = true
	}
	return values
}

func parseCandidates(v any) []routing.Candidate {
	entries, ok := v.([]object)
	require(ok, 400)
	out := make([]routing.Candidate, 0, len(entries))
	seen := map[string]bool{}
	for _, m := range entries {
		fallback, ok := m["fallback"].(bool)
		require(ok && len(m) == 11, 400)
		level, _ := m["dataLevel"].(string)
		choices([]string{level}, "basic deep development")
		repos := routeStrings(m, "repositoryIds")
		for _, repo := range repos {
			registryID(repo)
		}
		c := routing.Candidate{DefinitionID: registryID(m["definitionId"]), Priority: routeNumber(m, "priority"),
			TicketTypes: routeStrings(m, "ticketTypes"), RepositoryIDs: repos, Capabilities: routeStrings(m, "capabilities"),
			DataLevel: level, Tools: routeStrings(m, "tools"), Fallback: fallback, TokenLimit: routeNumber(m, "tokenLimit"),
			CostLimit: routeNumber(m, "costLimit"), Currency: routingCurrency(m)}
		key := hash(c)
		require(!seen[key], 400)
		seen[key] = true
		out = append(out, c)
	}
	return out
}

func agentRules(q *request) {
	q.routingAdmin()
	role, _ := q.input["role"].(string)
	phase, _ := q.input["phase"].(string)
	read := q.op == "readAgentRules"
	state := q.query.Get("state")
	if read {
		role, phase = q.query.Get("role"), q.query.Get("phase")
		require(len(q.query) == 3 && (state == "draft" || state == "active"), 400)
	} else {
		require(len(q.input) == 3 && len(q.query) == 0, 400)
	}
	choices([]string{role}, "pm rd reviewer qa")
	require(strings.TrimSpace(phase) != "" && !strings.ContainsRune(phase, 0), 400)
	var revision, active int64
	draft, live := []routing.Candidate{}, []routing.Candidate{}
	err := q.row("SELECT revision,draft,active_version,active FROM agent_rules WHERE role=$1 AND phase=$2", role, phase).Scan(&revision, &draft, &active, &live)
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	tag := func() { q.tag(q.session, q.ws, role, phase, revision, active) }
	tag()
	if read {
		if state == "active" {
			draft, revision = live, active
		}
		q.output = object{"role": role, "phase": phase, "version": revision, "candidates": draft}
		return
	}
	if q.replay(q.ws) {
		tag()
		return
	}
	q.precondition()
	if q.op == "saveAgentRules" {
		draft = parseCandidates(q.input["candidates"])
		revision++
		q.exec(`INSERT INTO agent_rules(organization_id,workspace_id,role,phase,revision,draft)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(organization_id,workspace_id,role,phase)
 DO UPDATE SET revision=excluded.revision,draft=excluded.draft`, q.org, q.ws, role, phase, revision, draft)
	} else {
		version := routeNumber(q.input, "version")
		require(version > 0 && phase == role, 400)
		require(version == revision && version > active, 409)
		priorities := map[int64]bool{}
		defs := map[string]bool{}
		for _, c := range draft {
			require(!priorities[c.Priority] && !defs[c.DefinitionID], 422)
			priorities[c.Priority], defs[c.DefinitionID] = true, true
			_, err := c.Resolve(q.ctx, q.tx, role)
			require(err == nil, 422)
		}
		active = revision
		q.exec("UPDATE agent_rules SET active_version=revision,active=draft WHERE role=$1 AND phase=$2", role, phase)
	}
	q.output = object{"version": revision}
	q.finish(false)
	tag()
}

func agentBudget(q *request) {
	q.routingAdmin()
	require(len(q.query) == 0, 400)
	var revision, tokens, cost int64
	currency := "USD"
	err := q.row("SELECT revision,currency,max_tokens,max_cost FROM agent_budgets").Scan(&revision, &currency, &tokens, &cost)
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	q.tag(q.session, q.ws, "budget", revision)
	if q.op == "readBudget" {
		q.output = object{"currency": currency, "maxTokens": tokens, "maxCost": cost}
		return
	}
	q.status = 202
	require(len(q.input) == 3, 400)
	newCurrency := routingCurrency(q.input)
	tokens, cost = routeNumber(q.input, "maxTokens"), routeNumber(q.input, "maxCost")
	if q.replay(q.ws) {
		q.output = q.input
		return
	}
	q.precondition()
	if currency != newCurrency {
		var used bool
		check(q.row("SELECT EXISTS(SELECT FROM agent_charges WHERE state<>'released')").Scan(&used))
		require(!used, 409)
	}
	q.exec(`INSERT INTO agent_budgets(organization_id,workspace_id,revision,currency,max_tokens,max_cost)
 VALUES($1,$2,1,$3,$4,$5) ON CONFLICT(organization_id,workspace_id) DO UPDATE
 SET revision=agent_budgets.revision+1,currency=excluded.currency,max_tokens=excluded.max_tokens,max_cost=excluded.max_cost`, q.org, q.ws, newCurrency, tokens, cost)
	q.output = q.input
	q.finish(false)
}

func ticketAgents(q *request) {
	write := q.op == "selectTicketAgent"
	if write {
		q.authorize("tickets:write")
		require(q.editor(), 403)
	} else {
		q.engineer()
	}
	require(len(q.query) == 0, 400)
	tid := q.r.PathValue("ticketId")
	current := q.readTicket(tid)
	roles := []string{"pm", "rd", "reviewer", "qa"}
	if write {
		if q.replay(tid) {
			q.readTicket(tid)
			return
		}
		q.precondition()
		requireOpenReport(current)
		role, _ := q.input["role"].(string)
		choices([]string{role}, "pm rd reviewer qa")
		require(len(q.input) == 4 && q.input["phase"] == role, 400)
		roles = []string{role}
		registryID(q.input["definitionId"])
		require(routeNumber(q.input, "policyVersion") > 0, 400)
	}
	items := []object{}
	for _, role := range roles {
		var busy bool
		check(q.row(`SELECT EXISTS(SELECT FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 WHERE k.ticket_id=$1 AND k.stage=$2 AND (a.phase NOT IN ('not_sent','released','completed')
 OR ($2='pm' AND a.phase='completed' AND (k.input_revision,k.control_version)=(t.input_revision,t.control_version)))) FROM tickets t WHERE t.id=$1`, tid, role).Scan(&busy))
		if busy {
			continue
		}
		options, err := routing.RoleChoices(q.ctx, q.tx, tid, role)
		check(err)
		for _, s := range options {
			items = append(items, object{"role": role, "phase": role, "definitionId": s.DefinitionID, "name": s.Name,
				"dataLevel": s.DataLevel, "mode": "execution", "policyVersion": s.PolicyVersion})
			if write && s.DefinitionID == q.input["definitionId"] && s.PolicyVersion == q.input["policyVersion"] {
				// Bump the ticket ETag. A blocked task cannot be reused, and
				// its target is unique for the old control and policy versions.
				q.exec(`UPDATE tickets t SET control_version=control_version+CASE WHEN $2='pm' AND EXISTS(
 SELECT FROM tasks k WHERE k.ticket_id=t.id AND k.stage='pm' AND k.write_blocked
 AND (k.input_revision,k.control_version)=(t.input_revision,t.control_version))
 THEN 1 ELSE 0 END WHERE t.id=$1`, tid, role)
				q.exec(`INSERT INTO agent_choices(organization_id,workspace_id,ticket_id,role,phase,definition_id,policy_version,input_revision,control_version,source_revision)
 SELECT organization_id,workspace_id,id,$4,$4,$2,$3,input_revision,control_version,source_revision FROM tickets WHERE id=$1
 ON CONFLICT(organization_id,workspace_id,ticket_id,role,phase) DO UPDATE SET definition_id=excluded.definition_id,
 policy_version=excluded.policy_version,input_revision=excluded.input_revision,control_version=excluded.control_version,source_revision=excluded.source_revision`, tid, s.DefinitionID, s.PolicyVersion, role)
				reason := "已指定工程助手"
				if role == "pm" {
					q.enqueuePM(tid)
					reason = "已指定初判助手"
				}
				q.output = object{"reason": reason, "mode": "execution"}
				q.finish(false)
				q.readTicket(tid)
				return
			}
		}
	}
	require(!write, 409)
	q.output = object{"items": items}
}

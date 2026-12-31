package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

// Synthetic accounting: one token per non-ASCII rune or four ASCII bytes.
// Never calls a model, truncates mandatory content or records raw logs.
func contextTokens(text string) int64 {
	var ascii, other int64
	for _, r := range text {
		if r < 128 {
			ascii++
		} else {
			other++
		}
	}
	return other + (ascii+3)/4
}

type inputPlan struct {
	budget, used    object
	total           int64
	entries         []any
	blockers, rules []string
}

func newPlan(b object) *inputPlan {
	a := object{}
	for _, k := range tokenBuckets {
		a[k] = int64(0)
	}
	return &inputPlan{b, a, 0, []any{}, []string{}, []string{}}
}
func (p *inputPlan) block(code string) {
	if !slices.Contains(p.blockers, code) {
		p.blockers = append(p.blockers, code)
	}
}
func (p *inputPlan) exclude(why string) {
	p.entries = append(p.entries, object{"status": "excluded", "reason": why})
}
func (p *inputPlan) load(category string, ref object, text string, required bool) {
	if unsafeText.MatchString(text) {
		p.exclude("unauthorized")
		if required {
			p.block("source_denied")
		}
		return
	}
	n := max(1, contextTokens(text))
	next := amount(p.used, category) + n
	if next > amount(dispatchMap(p.budget, "allocation"), category) || p.total+n > amount(p.budget, "limit") {
		p.exclude("budget")
		if required {
			p.block("required_overflow")
		}
		return
	}
	p.used[category] = next
	p.total += n
	e := object{"category": category, "required": required, "source": ref, "tokens": n, "status": "loaded"}
	if strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= 2048 {
		e["summary"] = text
	}
	p.entries = append(p.entries, e)
}
func (p *inputPlan) body() object {
	state := "ready"
	if len(p.blockers) > 0 {
		state = "blocked"
	}
	return object{"budget": p.budget, "used": p.used, "totalTokens": p.total, "entries": p.entries, "blockers": p.blockers, "state": state}
}
func (p *inputPlan) save(q *request, r, ctx object, revision int64, key any) {
	m := p.body()
	m["versionId"], m["revision"], m["capturedAt"], m["expected"] = key, revision, q.runTime(), ctx
	m["attemptId"], m["reservationId"] = r["attemptId"], r["reservationId"]
	q.appendRecord("context", key, r["runId"], m)
}
func (q *request) planInputs(c *dispatchCatalog, t itemTicket, v, stage, src, u object, refs []object) *inputPlan {
	current := dispatchMap(v, "current")
	item := current["workItemId"].(string)
	node := dispatchMap(current, "visit")["nodeId"].(string)
	n := t.flow.Node(node)
	limit := min(amount(dispatchMap(src, "permissions"), "tokens"), amount(c.runPolicy(stage, u), "tokenLimit")-amount(u, "usedTokens"))
	b := q.nodeBudget(node, max(1, limit))
	p := newPlan(b)
	if limit < 1 {
		p.block("budget_exhausted")
	}
	if amount(b, "limit") > limit {
		a := dispatchMap(b, "allocation")
		left := max(1, limit)
		for _, k := range tokenBuckets[:5] {
			v := amount(a, k) * max(1, limit) / amount(b, "limit")
			a[k] = v
			left -= v
		}
		a["reserve"] = left
		b["limit"] = max(1, limit)
	}
	l := q.lineage()
	rules := []object{}
	for _, r := range q.contextVersions("rule") {
		scope := dispatchMap(r, "scope")
		key := r["versionId"].(string)
		if r["state"] != "active" || !ruleApplies(scope, node, n.Processor.Roles, item) || scope["layer"] == "stage" && !slices.Contains(n.RuleVersionIDs, key) {
			continue
		}
		ref := sourceRef("rule", key, 1)
		if !l.allowed(ref) {
			p.block("source_denied")
			continue
		}
		p.rules = append(p.rules, key)
		rules = append(rules, r)
		p.load("rules", ref, r["markdown"].(string), true)
	}
	for _, key := range n.RuleVersionIDs {
		if !slices.Contains(p.rules, key) {
			p.block("revoked_rule")
		}
	}
	repos, denied := q.repositoryRules(item)
	if denied {
		p.block("source_denied")
	}
	for _, r := range repos {
		p.load("rules", dispatchMap(r, "source"), r["markdown"].(string), true)
	}
	if ruleConflict(rules, repos) != "" {
		p.block("rule_conflict")
	}
	key := dispatchMap(src, "key")
	p.load("roleSkills", sourceRef("authorization", key["connectionId"], key["bindingVersion"]), "synthetic", true)
	for _, role := range n.Processor.Roles {
		definition := dispatchMap(dispatchMap(c.settings, "roles"), role)
		if definition == nil {
			p.block("source_denied")
			continue
		}
		p.load("roleSkills", sourceRef("role", q.ws, role+":"+hash(definition)), role, true)
	}
	for _, k := range n.Processor.SkillVersionIDs {
		s := c.skills[k]
		if s["enabled"] != true {
			p.block("missing_skill")
			continue
		}
		d := dispatchMap(s, "draft")
		p.load("roleSkills", sourceRef("skill", k, d["version"]), fmt.Sprint(d["instructions"]), true)
	}
	var task string
	check(q.row(`SELECT coalesce((SELECT title||E'\n'||description FROM reports WHERE id=$1),'')`, t.id).Scan(&task))
	if q.external != nil {
		task = q.external.issue.Title + "\n" + q.external.issue.Description
	}
	p.load("task", sourceRef("ticket", t.id, t.version["sourceRevision"]), task, true)
	p.load("task", sourceRef("work_item", item, current["inputRevision"]), v["title"].(string), true)
	for _, r := range refs {
		ref := sourceRef("artifact", r["resultId"], r["revision"])
		if !l.allowed(ref) {
			p.block("source_denied")
			continue
		}
		raw, err := json.Marshal(q.artifactSource(ref)["result"])
		check(err)
		p.load("artifacts", ref, string(raw), true)
	}
	for _, r := range q.contextVersions("memory") {
		if r["state"] != "active" {
			continue
		}
		ref := sourceRef("memory", r["versionId"], r["revision"])
		if !l.allowed(ref) {
			p.exclude("unauthorized")
			continue
		}
		related := false
		for _, raw := range asList(r["sources"]) {
			if raw.(object)["sourceId"] == t.id {
				related = true
			}
		}
		if related {
			p.load("memory", ref, r["markdown"].(string), false)
		} else {
			p.exclude("irrelevant")
		}
	}
	if slices.Contains(n.ContextSources, "knowledge") {
		for _, k := range collect[object](q, `SELECT jsonb_build_object('id',knowledge_id,'version',revision::text,'text',body)
 FROM (SELECT DISTINCT ON(knowledge_id) * FROM knowledge_versions ORDER BY knowledge_id,revision DESC) latest
 WHERE state='confirmed' AND $1=ANY(source_refs) AND NOT EXISTS (SELECT FROM context_records WHERE id=knowledge_id AND kind='memory')
 ORDER BY knowledge_id`, t.id) {
			ref := sourceRef("knowledge", k["id"], k["version"])
			if l.allowed(ref) {
				p.load("memory", ref, k["text"].(string), false)
			} else {
				p.exclude("unauthorized")
			}
		}
	}
	for _, r := range q.records("proposal") {
		if r["state"] == "pending" && dispatchMap(dispatchMap(dispatchMap(r, "proposal"), "expected"), "ticket")["ticketId"] == t.id {
			p.exclude("pending")
		}
	}
	return p
}

func (q *request) checkedRun() *runRecord {
	q.runAccess()
	x := q.loadRun(q.r.PathValue("id"), q.dispatchCatalogView())
	require(x.controller || x.adapter(q), 403)
	x.advance(q, false)
	return x
}
func (q *request) contextHistory(x *runRecord) []object {
	rows := collect[object](q, "SELECT body FROM context_records WHERE kind='context' AND run_id=$1 ORDER BY (body->>'revision')::bigint", x.id)
	l := q.lineage()
	for _, m := range rows {
		for i, raw := range asList(m["entries"]) {
			s := dispatchMap(raw.(object), "source")
			if s == nil || l.allowed(s) {
				continue
			}
			asList(m["entries"])[i] = object{"status": "excluded", "reason": "unauthorized"}
			m["state"] = "blocked"
			if !slices.Contains(asList(m["blockers"]), any("source_denied")) {
				m["blockers"] = append(asList(m["blockers"]), "source_denied")
			}
		}
	}
	return rows
}
func runContext(q *request) {
	x := q.checkedRun()
	rows := q.contextHistory(x)
	q.output = object{"runId": x.id, "versions": rows}
	q.tag(q.actor, q.roles, x.context, x.source, x.Revision, q.output)
	if q.r.Method == "GET" {
		return
	}
	m := q.input
	workflowFields(m, "expected attemptId baseVersionId sources reason", "")
	contextText(m, "reason")
	require(x.controller && q.humanContext(), 403)
	require(hash(m["expected"]) == hash(x.context) && sdlcID(m, "attemptId") == x.reservation["attemptId"], 412)
	key := sdlcID(m, "baseVersionId")
	refs := sourceList(m["sources"])
	l := q.lineage()
	require(l.all(refs), 404)
	require(x.valid && x.latest && x.ticket.writable && x.Stop == nil, 409)
	if !q.contextWrite(x.id) {
		require(l.snapshot(q.recordBody("context", q.output["versionId"])), 404)
		return
	}
	require(len(rows) > 0 && rows[len(rows)-1]["versionId"] == key, 412)
	base := rows[len(rows)-1]
	require(base["state"] == "ready", 409)
	p := newPlan(dispatchMap(base, "budget"))
	p.used = dispatchMap(base, "used")
	p.total = amount(base, "totalTokens")
	p.entries = asList(base["entries"])
	for _, raw := range refs {
		s := raw.(object)
		category, text := "artifacts", s["kind"].(string)
		switch s["kind"] {
		case "run", "session":
			p.exclude("other_agent_log")
			continue
		case "memory", "rule":
			category = "memory"
			if s["kind"] == "rule" {
				category = "rules"
			}
			body := q.recordBody(s["kind"].(string), s["sourceId"])
			if body == nil {
				shared := q.sharedRecords(s["kind"].(string), s["sourceId"])
				require(len(shared) == 1, 404)
				body = shared[0]
			}
			text = body["markdown"].(string)
		case "knowledge":
			category = "memory"
			check(q.row("SELECT body FROM knowledge_versions WHERE knowledge_id=$1 ORDER BY revision DESC LIMIT 1", s["sourceId"]).Scan(&text))
		case "ticket":
			category = "task"
			check(q.row("SELECT coalesce((SELECT title||description FROM reports WHERE id=$1),'ticket')", s["sourceId"]).Scan(&text))
		case "artifact":
			raw, err := json.Marshal(q.artifactSource(s)["result"])
			check(err)
			text = string(raw)
		case "skill":
			category = "roleSkills"
			check(q.row("SELECT draft->>'instructions' FROM dispatch_skills WHERE id=$1", s["sourceId"]).Scan(&text))
		case "role", "authorization":
			category = "roleSkills"
		case "work_item":
			category = "task"
			check(q.row("SELECT title FROM work_items WHERE id=$1", s["sourceId"]).Scan(&text))
		case "repository", "directory":
			category = "rules"
			for _, r := range q.instructions("") {
				if hash(r["source"]) == hash(s) {
					text = r["markdown"].(string)
				}
			}
		case "evidence":
			text = "verified " + s["sourceId"].(string)
		case "handoff":
			text = handoffText(q.recordBody("handoff", s["sourceId"]))
		}
		if !slices.ContainsFunc(p.entries, func(e any) bool { return hash(e.(object)["source"]) == hash(s) }) {
			p.load(category, s, text, false)
		}
	}
	version := id()
	rev := amount(base, "revision") + 1
	p.save(q, x.reservation, x.context, rev, version)
	q.outcome("context.evaluated", version, rev, x)
}

// The hold has already charged workspace capacity. Credit its own tokens
// during a fresh comparison. Optional search results never replace the
// actual inputs of an in-flight attempt.
func (x *runRecord) currentInputs(q *request, c *dispatchCatalog, stage object, refs []object) bool {
	frozen := q.recordBody("context", x.reservation["contextVersionId"])
	if !q.lineage().snapshot(frozen) {
		return false
	}
	if x.State == "released" {
		return true
	}
	var held int64
	var limits object
	check(q.row(`SELECT tokens,(SELECT n->'limits' FROM workflow_versions w CROSS JOIN LATERAL jsonb_array_elements(w.definition->'nodes') n
 WHERE w.id=$2 AND n->>'nodeId'=$3) FROM dispatch_runs WHERE id=$1`, x.id, x.ticket.version["workflowVersionId"], dispatchMap(dispatchMap(x.original, "current"), "visit")["nodeId"]).Scan(&held, &limits))
	if held != amount(dispatchMap(x.source, "permissions"), "tokens") {
		return false
	}
	copyCatalog := *c
	copyCatalog.usage = maps.Clone(c.usage)
	copyCatalog.usage["tokens"] = amount(c.usage, "tokens") - held
	p := q.planInputs(&copyCatalog, x.ticket, x.view, stage, x.source, object{"limits": limits}, refs)
	required := func(entries []any) []any {
		a := []any{}
		for _, e := range entries {
			if e.(object)["required"] == true {
				a = append(a, e)
			}
		}
		return a
	}
	return len(p.blockers) == 0 && hash(required(asList(frozen["entries"])), frozen["budget"]) == hash(required(p.entries), p.budget)
}

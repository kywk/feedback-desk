package api

import (
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var tokenBuckets = []string{"rules", "roleSkills", "task", "memory", "artifacts", "reserve"}

func defaultBudget(node any, limit int64) object {
	a := object{}
	left := limit
	for i, p := range []int64{15, 15, 25, 20, 20} {
		n := limit * p / 100
		a[tokenBuckets[i]] = n
		left -= n
	}
	a["reserve"] = left
	return object{"nodeId": node, "limit": limit, "allocation": a}
}
func (q *request) nodeBudget(node any, limit int64) object {
	for _, b := range q.records("budget") {
		if b["nodeId"] == node {
			return b
		}
	}
	return defaultBudget(node, min(limit, 32000))
}
func validateBudget(b object) {
	workflowFields(b, "nodeId limit allocation", "")
	workflowKey(b, "nodeId")
	sdlcPositive(b, "limit")
	a := workflowObject(b["allocation"])
	workflowFields(a, strings.Join(tokenBuckets, " "), "")
	left := amount(b, "limit")
	for _, k := range tokenBuckets {
		workflowNonnegative(a[k])
		left -= amount(a, k)
		require(left >= 0, 400)
	}
	require(left == 0, 400)
}
func ruleApplies(scope object, node string, roles []string, item string) bool {
	switch scope["layer"] {
	case "stage":
		return scope["nodeId"] == node
	case "role":
		return slices.Contains(roles, scope["role"].(string))
	case "work_item":
		return scope["workItemId"] == item
	}
	return true
}

// Compare explicit directives only. Imported prose is never executed.
func directive(line string) (string, bool) {
	line = strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "#-* ")))
	for _, p := range []string{"must not ", "do not ", "never ", "deny ", "forbid ", "禁止", "不得", "不可", "不允許", "must ", "allow ", "always ", "允許", "必須", "應"} {
		if strings.HasPrefix(line, p) {
			return strings.TrimSpace(strings.TrimRight(strings.TrimPrefix(line, p), "。.")), slices.Contains([]string{"must ", "allow ", "always ", "允許", "必須", "應"}, p)
		}
	}
	return "", false
}
func ruleConflict(rules []object, repos []object) string {
	seen := map[string]bool{}
	mandatory := map[string]bool{}
	for i, v := range slices.Concat(rules, repos) {
		repo := i >= len(rules)
		for line := range strings.SplitSeq(v["markdown"].(string), "\n") {
			key, positive := directive(line)
			if key == "" {
				continue
			}
			if prev, ok := seen[key]; ok && prev != positive && (repo || mandatory[key] || v["mandatory"] == true) {
				if repo {
					return "repository_conflict"
				}
				return "mandatory_conflict"
			}
			seen[key] = positive
			mandatory[key] = mandatory[key] || v["mandatory"] == true || repo
		}
	}
	return ""
}
func (q *request) ruleCatalog(org bool) *dispatchCatalog {
	c := q.dispatchCatalogView()
	l := q.lineage()
	versions := []object{}
	for _, v := range q.records("rule") {
		scope := dispatchMap(v, "scope")
		if scope["layer"] == "work_item" && !l.item(scope["workItemId"]) {
			continue
		}
		if l.ruleSources(v) {
			versions = append(versions, v)
		}
	}
	versions = append(versions, q.sharedRecords("rule", nil)...)
	budgets := q.records("budget")
	var revision int64
	check(q.row("SELECT 1+count(*) FROM context_records WHERE kind IN ('rule','budget')").Scan(&revision))
	q.output = object{"revision": revision, "versions": versions, "repositoryRules": q.instructions(""), "budgets": budgets}
	items := []object{}
	for _, m := range collect[object](q, `SELECT jsonb_build_object('id',i.id,'node',v.node_id,'visit',v.id,'input',i.input_revision,'control',i.control_version,'ticket',t.source_revision,'state',i.state)
 FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id JOIN tickets t ON t.id=i.ticket_id ORDER BY i.id`) {
		if l.item(m["id"]) {
			items = append(items, m)
		}
	}
	c.draft["impact"] = items
	q.tag(q.actor, q.roles, org, q.output, c.draft, c.settings, c.sources, c.skills)
	return c
}
func readRules(q *request) { q.ruleCatalog(q.contextAccess()) }
func (q *request) ruleRights(m object, org bool) object {
	ch := dispatchMap(m, "change")
	scope := dispatchMap(ch, "scope")
	if ch["versionId"] != nil {
		v := q.recordBody("rule", ch["versionId"])
		require(v != nil && q.lineage().ruleSources(v), 404)
		scope = dispatchMap(v, "scope")
	}
	if prev := ch["previousVersionId"]; prev != nil {
		require(q.lineage().ruleSources(q.recordBody("rule", prev)), 404)
	}
	if m["expected"] != nil {
		item := q.itemExpected(dispatchMap(m, "expected"), scope["layer"] == "work_item")
		require(scope["workItemId"] == nil || item == scope["workItemId"], 412)
	}
	switch scope["layer"] {
	case "organization":
		require(org, 403)
	case "work_item":
		require(m["expected"] != nil, 400)
	default:
		require(q.admin() || ch["action"] == "inspect" && q.editor(), 403)
	}
	require(q.lineage().all(asList(ch["sources"])), 404)
	return scope
}
func ruleShape(m object) {
	workflowFields(m, "change", "nodeId instanceId expected")
	if m["nodeId"] != nil {
		workflowKey(m, "nodeId")
	}
	if m["instanceId"] != nil {
		sdlcID(m, "instanceId")
		require(m["nodeId"] != nil, 400)
	}
	if m["expected"] != nil {
		e := workflowObject(m["expected"])
		validateTicketVersion(e)
		validateExpected(object{"expected": e["current"]})
	}
	ch := workflowObject(m["change"])
	switch workflowEnum(ch, "action", "create import approve reject revoke budget inspect") {
	case "create", "import":
		workflowFields(ch, "action scope mandatory markdown", "previousVersionId sources")
		_, ok := ch["mandatory"].(bool)
		require(ok, 400)
		contextText(ch, "markdown")
		if ch["previousVersionId"] != nil {
			sdlcID(ch, "previousVersionId")
		}
		if ch["sources"] != nil || ch["action"] == "import" {
			sourceList(ch["sources"])
		}
		s := workflowObject(ch["scope"])
		switch workflowEnum(s, "layer", "organization workspace stage role work_item") {
		case "stage":
			workflowFields(s, "layer nodeId", "")
			workflowKey(s, "nodeId")
		case "role":
			workflowFields(s, "layer role", "")
			workflowKey(s, "role")
		case "work_item":
			workflowFields(s, "layer workItemId", "")
			sdlcID(s, "workItemId")
		default:
			workflowFields(s, "layer", "")
		}
	case "budget":
		workflowFields(ch, "action budget", "")
		validateBudget(workflowObject(ch["budget"]))
	case "inspect":
		workflowFields(ch, "action", "")
	default:
		workflowFields(ch, "action versionId reason", "")
		sdlcID(ch, "versionId")
		contextText(ch, "reason")
	}
}
func previewRuleChange(q *request) {
	org := q.contextAccess()
	m := q.input
	ruleShape(m)
	c := q.ruleCatalog(org)
	catalog := q.output
	scope := q.ruleRights(m, org)
	stamp := q.etag
	if !q.contextWrite(q.ws) {
		require(q.recordBody("preview", q.output["previewId"])["stamp"] == stamp, 412)
		return
	}
	ch := dispatchMap(m, "change")
	action := ch["action"]
	node, _ := m["nodeId"].(string)
	b := dispatchMap(ch, "budget")
	for _, v := range []any{scope["nodeId"], b["nodeId"]} {
		if v != nil {
			require(node == "" || node == v, 400)
			node = v.(string)
		}
	}
	if node != "" {
		require(c.nodes[node]["kind"] == "stage", 404)
	}
	roles := stringList(workflowProcessor(c.nodes[node])["roles"])
	if scope["role"] != nil {
		roles = []string{scope["role"].(string)}
	}
	limit := amount(c.policy, "workspaceTokens")
	if node != "" {
		stage := dispatchMap(c.stages(), node)
		if stage != nil {
			limit = min(limit, amount(c.runPolicy(stage, nil), "tokenLimit"))
		}
	}
	if m["instanceId"] != nil {
		s := c.byInstance(m["instanceId"])
		require(s != nil && s["bound"] == true && s["enabled"] == true && dispatchMap(s, "permissions")["data"] == true, 403)
		roles = stringList(dispatchMap(s, "definition")["roles"])
		limit = min(limit, amount(dispatchMap(s, "permissions"), "tokens"))
	}
	if b == nil {
		b = q.nodeBudget(node, limit)
	}
	item, _ := dispatchMap(dispatchMap(m, "expected"), "current")["workItemId"].(string)
	rules := []object{}
	ids := []string{}
	texts := []string{}
	for _, v := range catalog["versions"].([]object) {
		if v["versionId"] == ch["previousVersionId"] {
			require(hash(v["scope"]) == hash(scope) && (v["mandatory"] != true || ch["mandatory"] == true), 409)
		}
		selected := v["versionId"] == ch["versionId"]
		if selected {
			require(action == "revoke" && v["state"] == "active" || action != "revoke" && v["state"] == "pending", 409)
		}
		if !(selected && action == "approve" || !selected && v["state"] == "active" && ruleApplies(dispatchMap(v, "scope"), node, roles, item)) {
			continue
		}
		rules = append(rules, v)
		ids = append(ids, v["versionId"].(string))
	}
	if ch["previousVersionId"] != nil {
		require(slices.ContainsFunc(catalog["versions"].([]object), func(v object) bool { return v["versionId"] == ch["previousVersionId"] }), 404)
	}
	if ch["markdown"] != nil {
		rules = append(rules, ch)
	}
	repos, denied := q.repositoryRules(item)
	refs := []object{}
	for _, r := range repos {
		refs = append(refs, dispatchMap(r, "source"))
	}
	var used int64
	for _, r := range slices.Concat(rules, repos) {
		s := r["markdown"].(string)
		texts = append(texts, s)
		used += contextTokens(s)
	}
	conflicts := []object{}
	if action != "reject" && action != "revoke" {
		if denied && item != "" {
			conflicts = append(conflicts, object{"code": "missing_source"})
		}
		if code := ruleConflict(rules, repos); code != "" {
			conflicts = append(conflicts, object{"code": code})
		}
		if amount(b, "limit") > limit || used > amount(dispatchMap(b, "allocation"), "rules") {
			conflicts = append(conflicts, object{"code": "required_overflow"})
		}
	}
	nodes := []string{}
	items := []string{}
	for k, n := range c.nodes {
		if n["kind"] == "stage" && (node == "" || node == k) {
			nodes = append(nodes, k)
		}
	}
	slices.Sort(nodes)
	for _, v := range c.draft["impact"].([]object) {
		if (item == "" || item == v["id"]) && (node == "" || node == v["node"]) {
			items = append(items, v["id"].(string))
		}
	}
	expires := q.runTime().Add(10 * time.Minute)
	ok := len(conflicts) == 0 && action != "inspect"
	q.appendRecord("preview", q.receipt, nil, object{"input": m, "actor": q.actor, "stamp": stamp, "expires": expires.Unix(), "applicable": ok})
	q.output = object{"previewId": q.receipt, "expiresAt": expires, "applicable": ok, "ruleVersionIds": ids, "repositoryRules": refs, "conflicts": conflicts, "affectedNodes": nodes, "affectedWorkItemIds": items}
	if s := strings.Join(texts, "\n\n"); s != "" && utf8.RuneCountInString(s) <= 65536 {
		q.output["effectiveMarkdown"] = s
	}
	q.recordWorkflow("rule.previewed", object{"previewId": q.receipt}, "")
}
func applyRuleChange(q *request) {
	org := q.contextAccess()
	require(q.humanContext(), 403)
	m := q.input
	workflowFields(m, "previewId confirmed", "")
	require(m["confirmed"] == true, 400)
	key := sdlcID(m, "previewId")
	p := q.recordBody("preview", key)
	require(p["actor"] == q.actor, 404)
	input := dispatchMap(p, "input")
	ch := dispatchMap(input, "change")
	q.ruleCatalog(org)
	rev := amount(q.output, "revision") + 1
	q.ruleRights(input, org)
	stamp := q.etag
	if !q.contextWrite(key) {
		return
	}
	require(p["applicable"] == true, 409)
	require(p["stamp"] == stamp && amount(p, "expires") > q.runTime().Unix(), 412)
	version := id()
	switch ch["action"] {
	case "create", "import":
		v := maps.Clone(ch)
		delete(v, "action")
		v["versionId"], v["createdAt"], v["state"] = version, q.runTime(), "pending"
		q.appendRecord("rule", version, nil, v)
	case "budget":
		b := dispatchMap(ch, "budget")
		for _, r := range collect[string](q, "SELECT id FROM context_records WHERE kind='budget' AND body->>'nodeId'=$1 LIMIT 1", b["nodeId"]) {
			version = r
		}
		q.appendRecord("budget", version, nil, b)
	default:
		version = ch["versionId"].(string)
		v := q.recordBody("rule", version)
		v["reviewerId"], v["reason"] = q.user, ch["reason"]
		v["state"] = map[any]string{"approve": "active", "reject": "rejected", "revoke": "revoked"}[ch["action"]]
		q.appendRecord("rule", version, nil, v)
		if ch["action"] == "approve" {
			q.exec("INSERT INTO workflow_resource_versions VALUES($1,$2,$3,'rule','active')", q.org, q.ws, version)
		}
		if ch["action"] == "revoke" {
			q.exec("UPDATE workflow_resource_versions SET state='revoked' WHERE id=$1 AND kind='rule'", version)
		}
	}
	q.outcome("rule.changed", version, rev, nil)
}

func (l *lineage) ruleSources(v object) bool {
	for v != nil {
		if !l.all(asList(v["sources"])) {
			return false
		}
		prev := v["previousVersionId"]
		if prev == nil {
			return true
		}
		v = l.q.recordBody("rule", prev)
	}
	return false
}

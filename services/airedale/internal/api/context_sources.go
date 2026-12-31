package api

import (
	"airedale/internal/repository"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

func registerContext(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/rules", "readRules", readRules)
	add("POST /api/v1/workspaces/{workspaceId}/rules/preview", "previewRuleChange", previewRuleChange)
	add("POST /api/v1/workspaces/{workspaceId}/rules/apply", "applyRuleChange", applyRuleChange)
	add("GET /api/v1/workspaces/{workspaceId}/memory", "readMemory", readMemory)
	add("POST /api/v1/workspaces/{workspaceId}/memory/proposals", "proposeMemory", proposeMemory)
	add("POST /api/v1/workspaces/{workspaceId}/memory/reviews", "reviewMemory", reviewMemory)
	add("GET /api/v1/workspaces/{workspaceId}/markdown", "listMarkdownSources", markdownExchange)
	add("POST /api/v1/workspaces/{workspaceId}/markdown/export", "exportMarkdown", markdownExchange)
	add("GET /api/v1/workspaces/{workspaceId}/runs/{id}/context", "readRunContext", runContext)
	add("POST /api/v1/workspaces/{workspaceId}/runs/{id}/context", "supplementRunContext", runContext)
	add("GET /api/v1/workspaces/{workspaceId}/runs/{id}/handoff", "readRunHandoff", runHandoff)
	add("POST /api/v1/workspaces/{workspaceId}/runs/{id}/handoff", "recordRunHandoff", runHandoff)
}

func (q *request) contextAccess() bool {
	q.authenticate()
	org := q.enter() == "organization_admin"
	q.actor = q.member
	require(q.kind == "session" && (q.editor() || q.admin() || q.humanReviewer() || org), 403)
	return org
}
func (q *request) contextWrite(target string) bool {
	require(q.match != "", 428)
	if q.replay(target) {
		return false
	}
	q.precondition()
	return true
}
func (q *request) appendRecord(kind string, key, run any, body object) {
	q.exec(`INSERT INTO context_records SELECT $1,$2,$3,$4,coalesce(max(revision),0)+1,$5,$6 FROM context_records WHERE id=$3`, q.org, q.ws, key, kind, run, body)
}
func (q *request) records(kind string) []object {
	return collect[object](q, `SELECT DISTINCT ON(id) body FROM context_records WHERE kind=$1 ORDER BY id,revision DESC`, kind)
}
func (q *request) recordBody(kind string, key any) object {
	return q.one(`SELECT (SELECT body FROM context_records WHERE kind=$1 AND id=$2 ORDER BY revision DESC LIMIT 1)`, kind, key)
}
func (q *request) outcome(topic string, key, revision any, x *runRecord) {
	q.output = object{"versionId": key, "revision": revision}
	event := object{"versionId": key, "revision": revision}
	if x != nil {
		event["runId"], event["attemptId"] = x.id, x.reservation["attemptId"]
	}
	q.recordWorkflow(topic, event, "")
}

var unsafeText = regexp.MustCompile(`(?i)(-----BEGIN .*PRIVATE KEY|\bbearer\s+\S+|\b(?:password|api[_-]?key|secret|token)\s*[:=]|<think(?:ing)?>|chain.of.thought|內部推理|https?://[^/\s]*@)`)

func contextText(m object, k string) string {
	s := sdlcString(m, k)
	limit := 2048
	if k == "markdown" {
		limit = 65536
	}
	require(utf8.RuneCountInString(s) <= limit && !unsafeText.MatchString(s), 400)
	return s
}
func sourceRef(kind string, key, version any) object {
	return object{"kind": kind, "sourceId": key, "version": fmt.Sprint(version)}
}
func sourceList(v any) []any {
	a := workflowList(v)
	require(len(a) > 0, 400)
	seen := map[string]bool{}
	for _, raw := range a {
		s := workflowObject(raw)
		workflowFields(s, "kind sourceId version", "")
		workflowEnum(s, "kind", "ticket run evidence artifact repository directory rule role skill memory knowledge work_item session handoff authorization")
		sdlcID(s, "sourceId")
		contextText(s, "version")
		k := hash(s)
		require(!seen[k], 400)
		seen[k] = true
	}
	return a
}
func unionSources(groups ...[]any) []any {
	a := []any{}
	seen := map[string]bool{}
	for _, g := range groups {
		for _, v := range g {
			if k := hash(v); !seen[k] {
				seen[k] = true
				a = append(a, v)
			}
		}
	}
	return a
}
func (q *request) itemExpected(expected object, owner bool) string {
	item := sdlcID(workflowObject(expected["current"]), "workItemId")
	t := q.scopedItemTicket(item)
	v := q.projectItem(t, item, false)
	require(t.writable && hash(expected) == hash(object{"ticket": t.version, "current": v["current"]}), 412)
	if owner {
		require(q.editor() && v["assignee"] == q.user, 403)
	}
	return item
}

// Resolution is scoped to one delivery. A derived source is usable only
// when every edge still resolves. Never cache decisions across requests.
type lineage struct {
	q     *request
	seen  map[string]bool
	valid map[string]bool
}

func (q *request) lineage() *lineage { return &lineage{q, map[string]bool{}, map[string]bool{}} }
func (l *lineage) all(a []any) bool {
	for _, v := range a {
		if !l.allowed(v.(object)) {
			return false
		}
	}
	return true
}
func (l *lineage) allowed(s object) bool {
	k := hash(s)
	if l.seen[k] {
		return l.valid[k]
	}
	l.seen[k] = true
	visibleRun(func() { l.valid[k] = l.resolve(s) })
	return l.valid[k]
}
func (l *lineage) item(item any) bool {
	q := l.q
	m := q.one(`SELECT (SELECT jsonb_build_object('id',ticket_id) FROM work_items WHERE id=$1 FOR SHARE)`, item)
	if m == nil {
		return false
	}
	if q.op == "scanRuns" && !q.exists("SELECT FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id WHERE t.id=$1 AND s.kind='native'", m["id"]) {
		return false
	}
	e, ok := q.ticketAccess(m["id"].(string))
	if !ok {
		return false
	}
	old := q.binding
	defer func() { q.binding = old }()
	if e == nil {
		q.nativeBinding()
	} else {
		q.binding = e.binding.ID
	}
	q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1", item))
	return true
}
func (l *lineage) run(key any) bool {
	q := l.q
	m := q.one(`SELECT (SELECT jsonb_build_object('item',r.work_item_id,'ctx',r.reservation->>'contextVersionId')
 FROM dispatch_runs r JOIN dispatch_sources d ON d.id::text=r.reservation#>>'{key,connectionId}'
 WHERE r.id=$1 AND d.enabled AND d.permissions@>'{"data":true}' AND d.binding_version::text=r.reservation#>>'{key,bindingVersion}'
 AND d.instance->>'instanceId'=r.instance_id::text AND (d.definition->>'scope'<>'personal' OR d.definition->>'ownerId'=$2) FOR SHARE OF d)`, key, q.user)
	return m != nil && l.item(m["item"]) && l.snapshot(q.recordBody("context", m["ctx"]))
}
func (l *lineage) snapshot(m object) bool {
	if m == nil {
		return false
	}
	for _, v := range asList(m["entries"]) {
		if s := dispatchMap(v.(object), "source"); s != nil && !l.allowed(s) {
			return false
		}
	}
	return true
}
func (l *lineage) resolve(s object) bool {
	q := l.q
	key, version := s["sourceId"], s["version"]
	switch s["kind"] {
	case "ticket":
		if q.op == "scanRuns" && !q.exists("SELECT FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id WHERE t.id=$1 AND s.kind='native'", key) {
			return false
		}
		e, ok := q.ticketAccess(key.(string))
		// A later source revision ends write authority, but cannot erase a
		// completed attempt from an authorized aggregate. No content is returned.
		if q.op == "readReport" {
			return ok
		}
		if !ok || e != nil && e.issue.Revision != version {
			return false
		}
		return q.exists("SELECT FROM tickets WHERE id=$1 AND source_revision=$2 FOR SHARE", key, version)
	case "work_item":
		return l.item(key) && q.exists("SELECT FROM work_items WHERE id=$1 AND input_revision=$2 FOR SHARE", key, version)
	case "run", "session":
		return version == "1" && l.run(key)
	case "evidence":
		m := q.one(`SELECT (SELECT jsonb_build_object('run',r.id) FROM dispatch_evidence e JOIN dispatch_runs r ON e.run_id=r.id
 WHERE e.id=$1 AND e.reservation=r.reservation AND e.acceptance=r.acceptance AND e.signal->>'evidenceId'=e.id::text
 AND (r.monitor->'Events' @> jsonb_build_array(jsonb_build_object('signal',e.signal)) OR r.monitor->'Result'=e.signal) FOR SHARE OF e)`, key)
		return version == "1" && m != nil && l.run(m["run"])
	case "artifact":
		r := q.artifactSource(s)
		return r != nil && l.item(r["item"]) && l.result(r)
	case "memory", "rule":
		m := q.recordBody(s["kind"].(string), key)
		if m == nil {
			return (version == "1" || version == key) && len(q.sharedRecords(s["kind"].(string), key)) == 1
		}
		if scope := dispatchMap(m, "scope"); scope["layer"] == "work_item" && !l.item(scope["workItemId"]) {
			return false
		}
		if m["state"] != "active" || version != "1" && version != key {
			return false
		}
		if s["kind"] == "rule" && !l.ruleSources(m) {
			return false
		}
		if s["kind"] == "rule" && !q.exists("SELECT FROM workflow_resource_versions WHERE kind='rule' AND id=$1 AND state='active' FOR SHARE", key) {
			return false
		}
		return l.all(asList(m["sources"]))
	case "handoff":
		h := q.recordBody("handoff", key)
		return h != nil && version == fmt.Sprint(h["revision"]) && l.handoff(h)
	case "repository", "directory":
		for _, r := range q.instructions("") {
			if hash(s) == hash(r["source"]) {
				return true
			}
		}
	case "skill":
		return q.exists("SELECT FROM dispatch_skills s JOIN workflow_resource_versions v USING(id) WHERE s.id=$1 AND v.kind='skill' AND v.state='active' AND enabled AND review='approved' AND (draft->>'version'=$2 OR s.id::text=$2) FOR SHARE", key, version)
	case "role":
		role, proof, ok := strings.Cut(version.(string), ":")
		if !ok || key != q.ws || !sdlcNode.MatchString(role) {
			return false
		}
		definition := q.one("SELECT (SELECT settings->'roles'->$1::text FROM dispatch_settings WHERE workspace_id=$2 FOR SHARE)", role, q.ws)
		return definition != nil && hash(definition) == proof
	case "authorization":
		return q.exists("SELECT FROM dispatch_sources WHERE id=$1 AND enabled AND binding_version::text=$2 AND permissions @> '{\"data\":true,\"dispatch\":true,\"egress\":true}' FOR SHARE", key, version)
	case "knowledge":
		if q.recordBody("memory", key) != nil && !l.allowed(sourceRef("memory", key, 1)) {
			return false
		}
		m := q.one(`SELECT (SELECT jsonb_build_object('sources',source_refs,'revision',revision::text,'state',state) FROM knowledge_versions WHERE knowledge_id=$1 ORDER BY revision DESC LIMIT 1)`, key)
		if m["state"] != "confirmed" || version != m["revision"] {
			return false
		}
		for _, tid := range stringList(m["sources"]) {
			if _, ok := q.ticketAccess(tid); !ok {
				return false
			}
		}
		return true
	}
	return false
}
func (q *request) exists(sql string, args ...any) bool {
	var ok bool
	check(q.row("SELECT EXISTS("+sql+")", args...).Scan(&ok))
	return ok
}
func (q *request) artifactSource(s object) object {
	return q.one(`SELECT (SELECT r||jsonb_build_object('item',i.id) FROM work_items i CROSS JOIN LATERAL jsonb_array_elements(i.manual_detail->'results') r
 WHERE r#>>'{version,resultId}'=$1 AND r#>>'{version,revision}'=$2 AND r->>'valid'='true' AND r#>>'{current,inputRevision}'=i.input_revision
 AND NOT EXISTS(SELECT FROM jsonb_array_elements_text(r#>'{result,evidenceIds}') e(id) WHERE NOT EXISTS(SELECT 1 `+itemEvidenceSQL+` AND a.report_id=i.ticket_id AND a.id=e.id::uuid)))`, s["sourceId"], s["version"])
}
func (q *request) instructions(item string) []object {
	rows, _ := q.repositoryRules(item)
	return rows
}
func (q *request) repositoryRules(item string) ([]object, bool) {
	rows := collect[object](q, `SELECT jsonb_build_object('repo',r.id,'config',r.config,'id',coalesce(i.id,r.id),'version',i.version,'directory',coalesce(i.directory,''),'markdown',i.markdown)
 FROM repositories r LEFT JOIN LATERAL (
 SELECT id,version,directory,markdown FROM repository_instructions WHERE enabled AND repository_id=r.id
 UNION ALL SELECT r.id,NULL,'',NULL WHERE r.mode='local' AND NOT EXISTS(SELECT FROM repository_instructions WHERE enabled AND repository_id=r.id AND directory='')
 ) i ON true
 WHERE (r.mode='local' OR i.id IS NOT NULL) AND ($1='' OR r.id IN (SELECT repository_id FROM item_repositories WHERE work_item_id::text=$1))
 ORDER BY r.id,i.directory FOR SHARE OF r`, item)
	out := []object{}
	denied := false
	for _, r := range rows {
		c, ok := repository.Decode(dispatchMap(r, "config"))
		if !ok {
			denied = true
			continue
		}
		text, err := repository.Instruction(q.ctx, q.tx, q.org, q.ws, q.binding, c, r["directory"].(string))
		version := r["version"]
		if err != nil {
			denied = true
			continue
		}
		if c.Mode != "local" {
			text = r["markdown"].(string)
		} else {
			if version != nil && text != r["markdown"] {
				denied = true
				continue
			}
			if version == nil {
				version = digest(text)
			}
		}
		if strings.TrimSpace(text) == "" {
			continue
		}
		if unsafeText.MatchString(text) {
			denied = true
			continue
		}
		kind := "repository"
		if r["directory"] != "" {
			kind = "directory"
		}
		out = append(out, object{"source": sourceRef(kind, r["id"], version), "markdown": text})
	}
	return out, denied
}
func (l *lineage) handoff(h object) bool {
	c := dispatchMap(h, "content")
	return l.snapshot(l.q.recordBody("context", h["contextVersionId"])) && l.all(asList(c["sources"])) && l.all(asList(c["artifacts"]))
}

// Receipts carry identifiers only. Resolving an old key never bypasses
// today's workspace, underlying run or source permissions.
func (q *request) contextReceipt(action, target string) {
	require(q.kind == "session" && (q.editor() || q.admin() || q.humanReviewer()), 404)
	l := q.lineage()
	k := q.output["resourceId"]
	switch action {
	case "previewRuleChange", "applyRuleChange":
		if action == "previewRuleChange" {
			target = k.(string)
		}
		p := q.recordBody("preview", target)
		require(p["actor"] == q.actor, 404)
		_, role := q.orgAccess()
		q.ruleRights(dispatchMap(p, "input"), role == "organization_admin")
		if action == "applyRuleChange" {
			require(q.humanContext(), 404)
		}
	case "reviewMemory", "proposeMemory":
		if action == "reviewMemory" {
			_, role := q.orgAccess()
			require(q.humanContext() && (q.admin() || role == "organization_admin"), 404)
		} else {
			target = k.(string)
		}
		p := q.recordBody("proposal", target)
		require(p != nil && l.proposal(p), 404)
	case "recordRunHandoff", "supplementRunContext":
		x := q.loadRun(target, q.dispatchCatalogView())
		require(x.controller || x.adapter(q), 404)
		if action == "recordRunHandoff" {
			require(l.handoff(q.recordBody("handoff", k)), 404)
		} else {
			require(l.snapshot(q.recordBody("context", k)), 404)
		}
		q.output["ticketId"] = x.ticket.id
	case "exportMarkdown":
		require(q.humanContext(), 404)
		h := q.recordBody("handoff", k)
		require(l.allowed(sourceRef("memory", k, 1)) || l.allowed(sourceRef("rule", k, 1)) || h != nil && q.editor() && l.handoff(h), 404)
	}
	q.etag = ""
}

func (l *lineage) result(r object) bool {
	if key, ok := r["runId"].(string); ok {
		var dispatch bool
		if l.q.board != nil {
			dispatch = l.q.board.runs[key]
		} else {
			dispatch = l.q.exists("SELECT FROM dispatch_runs WHERE id=$1", key)
		}
		if dispatch && !l.run(key) {
			return false
		}
	}
	for _, v := range asList(r["upstreamResults"]) {
		a := v.(object)
		if !l.allowed(sourceRef("artifact", a["resultId"], a["revision"])) {
			return false
		}
	}
	return true
}

// A promotion remains owned by its origin. Temporarily select that tenant
// only after discovery under the caller's identity. Never reuse the target
// membership, grant or ticket binding in the origin.
func (q *request) sharedRecords(kind string, only any) []object {
	out := []object{}
	if (kind != "memory" && kind != "rule") || q.kind != "session" || q.user == "" {
		return out
	}
	for _, ws := range q.candidates("workspace", "") {
		if ws == q.ws {
			continue
		}
		func() {
			origin := *q
			origin.board = nil
			origin.ws, origin.member, origin.actor, origin.binding, origin.external = ws, "", "", "", nil
			origin.scope(q.user)
			defer q.scope(q.user)
			if !origin.exists("SELECT FROM workspaces WHERE id=$1 AND state='active' FOR SHARE", ws) || !origin.membership() || !origin.team() {
				return
			}
			origin.actor = origin.member
			l := origin.lineage()
			for _, v := range origin.records(kind) {
				if only != nil && only != v["versionId"] || v["state"] != "active" || v["scope"] != "organization" && dispatchMap(v, "scope")["layer"] != "organization" {
					continue
				}
				if l.allowed(sourceRef(kind, v["versionId"], 1)) {
					out = append(out, v)
				}
			}
		}()
	}
	return out
}
func (q *request) contextVersions(kind string) []object {
	return append(q.records(kind), q.sharedRecords(kind, nil)...)
}

package api

import (
	"slices"
	"strings"

	"airedale/internal/knowledge"
)

func (q *request) humanContext() bool {
	return q.kind == "session" && !q.exists("SELECT FROM dispatch_sources WHERE permissions->>'acceptSession'=$1 OR permissions->>'verifySession'=$1", q.session)
}
func (l *lineage) proposal(m object) bool {
	p := dispatchMap(m, "proposal")
	if p == nil || !l.run(p["runId"]) || !l.all(asList(p["evidence"])) {
		return false
	}
	for _, raw := range asList(m["reviews"]) {
		review := raw.(object)
		for _, id := range []any{review["resultVersionId"], dispatchMap(dispatchMap(review, "review"), "decision")["targetVersionId"]} {
			if id != nil {
				v := l.q.recordBody("memory", id)
				if v == nil || !l.all(asList(v["sources"])) {
					return false
				}
			}
		}
	}
	for _, id := range stringList(m["impacts"]) {
		v := l.q.recordBody("memory", id)
		if v == nil || !l.all(asList(v["sources"])) {
			return false
		}
	}
	if k := p["previousProposalVersionId"]; k != nil {
		return l.proposal(l.q.recordBody("proposal", k))
	}
	return true
}
func (q *request) memoryCatalog(review, org bool, query string) {
	if review {
		require((q.admin() || org) && q.humanContext(), 403)
	}
	view := "search"
	if review {
		view = "review"
	}
	matches, history, proposals := []object{}, []object{}, []object{}
	l := q.lineage()
	for _, v := range q.records("memory") {
		if !l.all(asList(v["sources"])) {
			continue
		}
		if v["state"] == "active" {
			matches = append(matches, v)
		}
		if review && (v["scope"] != "organization" || org) {
			history = append(history, v)
		}
	}
	matches = append(matches, q.sharedRecords("memory", nil)...)
	versions := []any{}
	for _, run := range collect[object](q, `SELECT jsonb_build_object('id',r.id,'revision',r.monitor->'Revision','visit',i.current_visit_id,'control',i.control_version,'input',i.input_revision,'source',t.source_revision)
 FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id JOIN tickets t ON t.id=i.ticket_id
 WHERE r.released_at IS NULL ORDER BY r.id`) {
		if l.run(run["id"]) {
			versions = append(versions, hash(run))
		}
	}
	for _, m := range q.records("proposal") {
		if !l.proposal(m) {
			continue
		}
		p := dispatchMap(m, "proposal")
		if review && (p["scope"] != "organization" || org) {
			proposals = append(proposals, m)
		}
		run := q.one("SELECT jsonb_build_object('revision',monitor->'Revision','context',context) FROM dispatch_runs WHERE id=$1", p["runId"])
		versions = append(versions, hash(m, run))
	}
	q.output = object{"view": view, "revision": len(proposals) + len(matches) + len(history) + 1, "matches": matches, "history": history, "proposals": proposals}
	q.tag(q.actor, q.roles, org, q.output, versions)
	if query != "" {
		filter := func(rows []object) []object {
			return slices.DeleteFunc(rows, func(v object) bool {
				text, _ := v["markdown"].(string)
				if p := dispatchMap(v, "proposal"); p != nil {
					text, _ = dispatchMap(p, "change")["markdown"].(string)
					text += " " + p["reason"].(string)
				}
				return !strings.Contains(strings.ToLower(text), strings.ToLower(query))
			})
		}
		q.output["matches"], q.output["history"], q.output["proposals"] = filter(matches), filter(history), filter(proposals)
	}
}
func readMemory(q *request) {
	org := q.contextAccess()
	q.memoryCatalog(q.query.Get("view") == "review", org, q.query.Get("q"))
}
func (q *request) proposalRun(m object) *runRecord {
	x := q.loadRun(m["runId"].(string), q.dispatchCatalogView())
	require(hash(m["expected"]) == hash(x.context) && x.ticket.writable && x.sameInput() && x.latest, 412)
	require(q.lineage().run(x.id), 404)
	if x.adapter(q) {
		require(x.valid && x.Stop == nil && x.Clock != nil && x.now.Before(x.Clock.Lease) && slices.Contains([]string{"running", "warning"}, x.State), 409)
	}
	return x
}
func (q *request) memoryTarget(id any, p object) object {
	v := q.recordBody("memory", id)
	require(v != nil && q.lineage().all(asList(v["sources"])), 404)
	require(v["category"] == p["category"] && v["scope"] == p["scope"], 409)
	return v
}
func (q *request) changeMemoryState(v object, state string) {
	v["state"] = state
	run := dispatchMap(q.recordBody("proposal", v["proposalVersionId"]), "proposal")["runId"]
	q.appendRecord("memory", v["versionId"], run, v)
}
func proposeMemory(q *request) {
	org := q.contextAccess()
	m := q.input
	workflowFields(m, "change category scope expected runId evidence reason conflicts openQuestions", "previousProposalVersionId")
	workflowEnum(m, "category", "decision domain_rule engineering")
	require(workflowEnum(m, "scope", "workspace organization") != "organization" || org && q.humanContext(), 403)
	sdlcID(m, "runId")
	contextText(m, "reason")
	for _, v := range workflowList(m["openQuestions"]) {
		contextText(object{"question": v}, "question")
	}
	conflicts := workflowStrings(m["conflicts"], true)
	ch := workflowObject(m["change"])
	action := workflowEnum(ch, "action", "add amend replace revoke question")
	keys := "action"
	if action != "add" {
		keys += " targetVersionId"
		sdlcID(ch, "targetVersionId")
	}
	if action != "question" && action != "revoke" {
		keys += " markdown"
		contextText(ch, "markdown")
	}
	workflowFields(ch, keys, "")
	x := q.proposalRun(m)
	require(q.editor() && (x.controller || x.adapter(q)), 403)
	refs := sourceList(m["evidence"])
	require(q.lineage().all(refs), 404)
	for _, raw := range refs {
		s := raw.(object)
		key := s["sourceId"]
		switch s["kind"] {
		case "evidence":
			require(q.exists("SELECT FROM dispatch_evidence WHERE id=$1 AND run_id=$2", key, x.id), 404)
		case "ticket":
			require(key == x.ticket.id, 404)
		case "run", "session":
			require(key == x.id, 404)
		case "work_item":
			require(key == x.item, 404)
		case "artifact":
			require(dispatchMap(q.artifactSource(s), "ticket")["ticketId"] == x.ticket.id, 404)
		case "handoff":
			require(q.exists("SELECT FROM context_records WHERE id=$1 AND run_id=$2", key, x.id), 404)
		default:
			require(false, 400)
		}
	}
	impacts := []string{}
	for _, k := range conflicts {
		v := q.recordBody("memory", k)
		require(v != nil && q.lineage().all(asList(v["sources"])), 404)
		impacts = append(impacts, k)
	}
	var target object
	if k := ch["targetVersionId"]; k != nil {
		target = q.memoryTarget(k, m)
		if !slices.Contains(impacts, k.(string)) {
			impacts = append(impacts, k.(string))
		}
	}
	if m["previousProposalVersionId"] != nil {
		prev := q.recordBody("proposal", sdlcID(m, "previousProposalVersionId"))
		require(prev["state"] == "returned" && q.lineage().proposal(prev) && dispatchMap(prev, "proposal")["runId"] == x.id, 409)
	}
	q.memoryCatalog(false, org, "")
	if !q.contextWrite(q.ws) {
		return
	}
	if target != nil {
		require(target["state"] == "active" || target["state"] == "reconfirm" && action != "question", 409)
	}
	if action == "question" {
		q.changeMemoryState(target, "reconfirm")
	}
	k := id()
	q.appendRecord("proposal", k, x.id, object{"proposalVersionId": k, "revision": 1, "proposal": m, "state": "pending", "impacts": impacts, "reviews": []any{}, "createdAt": q.runTime()})
	q.outcome("memory.proposed", k, 1, nil)
}
func reviewMemory(q *request) {
	org := q.contextAccess()
	m := q.input
	workflowFields(m, "proposalVersionId revision decision reason", "")
	key := sdlcID(m, "proposalVersionId")
	sdlcPositive(m, "revision")
	contextText(m, "reason")
	d := workflowObject(m["decision"])
	action := workflowEnum(d, "action", "approve reject return merge edit_approve")
	fields := "action"
	if action == "merge" {
		fields += " targetVersionId"
		sdlcID(d, "targetVersionId")
	}
	if action == "merge" || action == "edit_approve" {
		fields += " markdown"
		contextText(d, "markdown")
	}
	workflowFields(d, fields, "")
	q.memoryCatalog(true, org, "")
	tag := q.etag
	v := q.recordBody("proposal", key)
	require(v != nil && q.lineage().proposal(v), 404)
	p := dispatchMap(v, "proposal")
	require(p["scope"] != "organization" || org, 403)
	x := q.proposalRun(p)
	q.etag = tag
	ch := dispatchMap(p, "change")
	targets := []object{}
	for _, k := range []any{ch["targetVersionId"], d["targetVersionId"]} {
		if k != nil && !slices.ContainsFunc(targets, func(v object) bool { return v["versionId"] == k }) {
			targets = append(targets, q.memoryTarget(k, p))
		}
	}
	if !q.contextWrite(key) {
		require(q.lineage().proposal(v), 404)
		return
	}
	require(v["state"] == "pending" && amount(m, "revision") == amount(v, "revision"), 412)
	now := q.runTime()
	reviewID := id()
	review := object{"reviewId": reviewID, "reviewerId": q.user, "reviewedAt": now, "review": m}
	v["revision"], v["reviews"] = 2, []object{review}
	v["state"] = map[string]string{"approve": "approved", "edit_approve": "approved", "merge": "merged", "reject": "rejected", "return": "returned"}[action]
	result := reviewID
	if action != "reject" && action != "return" {
		sources := unionSources(asList(p["evidence"]), []any{sourceRef("ticket", x.ticket.id, x.ticket.version["sourceRevision"]), sourceRef("run", x.id, 1)})
		replaces := []string{}
		for _, t := range targets {
			require(t["state"] == "active" || t["state"] == "reconfirm" && t["versionId"] == ch["targetVersionId"], 412)
			sources = unionSources(sources, asList(t["sources"]))
			replaces = append(replaces, t["versionId"].(string))
		}
		if ch["action"] == "question" || ch["action"] == "revoke" {
			require(action == "approve", 409)
			if ch["action"] == "revoke" {
				q.changeMemoryState(targets[0], "revoked")
			}
		} else {
			for _, t := range targets {
				q.changeMemoryState(t, "superseded")
			}
			text := ch["markdown"]
			if d["markdown"] != nil {
				text = d["markdown"]
			}
			result = id()
			review["resultVersionId"] = result
			mem := object{"versionId": result, "revision": 1, "proposalVersionId": key, "category": p["category"], "scope": p["scope"], "markdown": text, "state": "active", "sources": sources, "lastVerifiedAt": now, "reviewId": reviewID, "replaces": replaces}
			q.appendRecord("memory", result, x.id, mem)
			// The U projection is indexed with the same version identifier. It
			// must also pass the complete S7 lineage check at presentation time.
			tickets := []string{}
			for _, raw := range sources {
				s := raw.(object)
				if s["kind"] == "ticket" && !slices.Contains(tickets, s["sourceId"].(string)) {
					tickets = append(tickets, s["sourceId"].(string))
				}
			}
			k := knowledge.Version{ID: result, Title: p["category"].(string), Body: text.(string), Sources: tickets, Revision: 1, State: "candidate"}
			check(k.Append(q.ctx, q.tx, q.org, q.ws, q.member, m["reason"].(string)))
			k.Revision, k.State = 2, "confirmed"
			check(k.Append(q.ctx, q.tx, q.org, q.ws, q.member, m["reason"].(string)))
		}
	} else if ch["action"] == "question" && targets[0]["state"] == "reconfirm" {
		q.changeMemoryState(targets[0], "active")
	}
	q.appendRecord("proposal", key, x.id, v)
	q.outcome("memory.reviewed", result, 2, nil)
}

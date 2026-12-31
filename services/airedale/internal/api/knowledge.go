package api

import (
	"strconv"
	"strings"

	"airedale/internal/knowledge"
)

func registerKnowledge(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/knowledge", "searchKnowledge", searchKnowledge)
	add("POST /api/v1/workspaces/{workspaceId}/knowledge", "proposeKnowledge", proposeKnowledge)
	add("GET /api/v1/workspaces/{workspaceId}/knowledge/{knowledgeId}", "readKnowledge", readKnowledge)
	add("POST /api/v1/workspaces/{workspaceId}/knowledge/{knowledgeId}/reviews", "reviewKnowledge", reviewKnowledge)
}

func knowledgeView(v knowledge.Version) object {
	return object{"knowledgeId": v.ID, "revision": strconv.FormatInt(v.Revision, 10), "title": v.Title, "body": v.Body, "sourceRefs": v.Sources, "state": v.State}
}

func searchKnowledge(q *request) {
	q.authorize("tickets:read")
	found, err := knowledge.Search(q.ctx, q.tx, q.ws, q.cursor(), q.query.Get("keyword"), q.limit+1, q.canReadTicket, q.knowledgeLineage)
	check(err)
	items := make([]object, 0, q.limit)
	for _, v := range found {
		items = append(items, knowledgeView(v))
	}
	q.page(items, "knowledgeId")
	if q.output["nextCursor"] == nil {
		delete(q.output, "nextCursor")
	}
}

func (q *request) currentKnowledge() knowledge.Version {
	v, err := knowledge.Latest(q.ctx, q.tx, q.ws, q.r.PathValue("knowledgeId"))
	check(err)
	require(q.knowledgeLineage(v.ID), 404)
	require(v.State == "confirmed" || q.humanReviewer(), 404)
	// Pin both the locally processed input and the live upstream revision.
	// A source may have changed before the next synchronization.
	live := map[string]string{}
	require(v.Visible(func(tid string) bool {
		external, ok := q.ticketAccess(tid)
		if ok && external != nil {
			live[tid] = external.issue.Revision
		}
		return ok
	}), 404)
	var fences []string
	check(q.row(`SELECT array_agg(id::text||':'||input_revision||':'||source_revision ORDER BY id)
 FROM (SELECT id,input_revision,source_revision FROM tickets WHERE id=ANY($1::uuid[]) ORDER BY id FOR SHARE) locked`, v.Sources).Scan(&fences))
	require(len(fences) == len(v.Sources), 404)
	q.tag(v, fences, live)
	return v
}

func readKnowledge(q *request) {
	q.authorize("tickets:read")
	q.output = knowledgeView(q.currentKnowledge())
}

func (q *request) saveKnowledge(v knowledge.Version, reason string) {
	check(v.Append(q.ctx, q.tx, q.org, q.ws, q.member, reason))
	q.output = knowledgeView(v)
	q.finish(false)
}

func proposeKnowledge(q *request) {
	q.authorize("tickets:write")
	require(q.editor(), 403)
	fields(q.input, "title body sourceRefs", "")
	refs := q.input["sourceRefs"].([]string)
	require(len(refs) > 0, 400)
	seen := map[string]bool{}
	for i, ref := range refs {
		ref = strings.ToLower(ref)
		require(uuid7.MatchString(ref) && !seen[ref], 400)
		refs[i], seen[ref] = ref, true
	}
	v := knowledge.Version{ID: id(), Revision: 1, Title: q.input["title"].(string), Body: q.input["body"].(string), Sources: refs, State: "candidate"}
	require(v.Visible(q.canReadTicket), 404)
	q.status = 202
	if !q.replay(q.ws) {
		q.saveKnowledge(v, "")
	}
}

func reviewKnowledge(q *request) {
	q.authorize("tickets:read")
	require(q.humanReviewer(), 403)
	fields(q.input, "action reason", "body")
	action := q.input["action"].(string)
	choices([]string{action}, "confirm reject edit")
	body, _ := q.input["body"].(string)
	require((action == "edit") == (body != ""), 400)
	current := q.currentKnowledge()
	require(q.recordBody("memory", current.ID) == nil, 403)
	q.status = 202
	if q.replay(current.ID) {
		return
	}
	q.precondition()
	next, ok := current.Review(action, body)
	require(ok, 409)
	q.saveKnowledge(next, q.input["reason"].(string))
}

func (q *request) knowledgeLineage(key string) bool {
	if q.recordBody("memory", key) == nil {
		return true
	}
	return q.kind == "session" && q.team() && q.lineage().allowed(sourceRef("memory", key, 1))
}

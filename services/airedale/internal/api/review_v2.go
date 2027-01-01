package api

import (
	"slices"
	"strconv"
	"strings"

	"airedale/internal/repository"
)

func registerReview(add routes) {
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts", "listArtifacts", reviewEndpoint)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}", "readArtifactVersion", reviewEndpoint)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/content", "readArtifactContent", reviewEndpoint)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/annotations", "listAnnotations", reviewEndpoint)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/annotations", "createAnnotation", reviewEndpoint)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/annotation-imports", "importAnnotations", reviewEndpoint)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}", "readAnnotation", reviewEndpoint)
	add("PATCH /api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}", "updateAnnotation", reviewEndpoint)
	add("DELETE /api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}", "withdrawAnnotation", reviewEndpoint)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/annotations/{annotationId}/actions", "actOnAnnotation", reviewEndpoint)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/review-progress", "readReviewProgress", reviewEndpoint)
	add("PUT /api/v2/workspaces/{workspaceId}/work-items/{id}/artifacts/{artifactId}/versions/{revision}/review-progress", "replaceReviewProgress", reviewEndpoint)
}

type reviewScope struct {
	q                         *request
	ticket                    itemTicket
	item, visit, input, state string
	control                   int64
	writable                  bool
	results                   []any
}
type reviewVersion struct {
	*reviewScope
	meta, space object
	aid         string
	rev         int64
	active      bool
	raw         []byte
}

func reviewItem(q *request, item string) *reviewScope {
	require(q.kind == "session" && q.team(), 403)
	t := q.scopedItemTicket(item)
	s := &reviewScope{q: q, ticket: t, item: item}
	var detail object
	var blocked bool
	lock := " FOR UPDATE"
	if q.r.Method == "GET" {
		lock = " FOR SHARE"
	}
	check(q.row("SELECT current_visit_id,input_revision,control_version,state,write_blocked,manual_detail FROM work_items WHERE id=$1 AND ticket_id=$2"+lock, item, t.id).Scan(&s.visit, &s.input, &s.control, &s.state, &blocked, &detail))
	q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", item))
	s.results = asList(detail["results"])
	s.writable = t.writable && !blocked && !slices.Contains([]string{"completed", "paused", "stopping", "reconciliation_required"}, s.state)
	return s
}

func reviewID(raw string) string { require(uuid7.MatchString(raw), 400); return strings.ToLower(raw) }
func reviewRevision(raw string) int64 {
	n, e := strconv.ParseInt(raw, 10, 64)
	require(e == nil && n > 0 && strconv.FormatInt(n, 10) == raw, 400)
	return n
}

func (s *reviewScope) version(aid string, rev int64) *reviewVersion {
	q := s.q
	v := &reviewVersion{reviewScope: s, aid: aid, rev: rev}
	var latest bool
	check(q.row(`SELECT metadata,anchor_space,NOT EXISTS(SELECT FROM review_artifacts b WHERE b.id=a.id AND b.revision>a.revision)
 FROM review_artifacts a WHERE work_item_id=$1 AND id=$2 AND revision=$3`, s.item, aid, rev).Scan(&v.meta, &v.space, &latest))
	visit := v.meta["visitId"]
	var result object
	for _, raw := range s.results {
		r := raw.(object)
		if hash(r["version"]) == hash(v.meta["resultVersion"]) {
			result = r
			break
		}
	}
	require(result != nil && q.lineage().result(result), 404)
	current := result["current"].(object)
	require(current["visit"].(object)["visitId"] == visit, 404)
	for _, e := range asList(result["result"].(object)["evidenceIds"]) {
		require(q.exists("SELECT 1 "+itemEvidenceSQL+" AND a.report_id=$1 AND a.id=$2 FOR SHARE OF a,o", s.ticket.id, e), 404)
	}
	if snap, ok := v.space["snapshot"].(object); ok {
		rid := snap["repo"]
		var config object
		check(q.row(`SELECT r.config FROM repositories r JOIN item_repositories i ON i.repository_id=r.id WHERE i.work_item_id=$1 AND r.id=$2 FOR SHARE OF r`, s.item, rid).Scan(&config))
		c, ok := repository.Decode(config)
		require(ok, 404)
		for _, raw := range asList(v.space["files"]) {
			require(c.AllowsPath(q.binding, "read", raw.(object)["path"].(string)), 404)
		}
	}
	parent := result["ticket"].(object)
	v.active = v.meta["previewState"] != "blocked" && s.writable && latest && result["valid"] == true && visit == s.visit && current["inputRevision"] == s.input && parent["inputRevision"] == s.ticket.version["inputRevision"] && parent["round"] == s.ticket.version["round"]
	actions := []string{}
	if v.meta["previewState"] != "blocked" && amount(v.meta, "size") <= maxUpload {
		actions = append(actions, "download")
		if v.previewable() {
			actions = append(actions, "preview")
		}
		if v.active && (q.editor() || q.humanReviewer()) {
			actions = append(actions, "annotate", "import")
			if q.humanReviewer() && v.space["snapshot"] != nil {
				actions = append(actions, "review")
			}
		}
	}
	v.meta["allowedActions"] = actions
	return v
}

func (v *reviewVersion) previewable() bool {
	return v.meta["previewState"] == "ready" && slices.Contains([]string{"text/plain", "text/markdown", "text/x-diff", "application/json", "image/jpeg", "image/png", "image/webp"}, v.meta["mediaType"].(string))
}
func (v *reviewVersion) content() []byte {
	require(amount(v.meta, "size") <= maxUpload, 413)
	require(v.meta["previewState"] != "blocked", 403)
	if v.raw != nil {
		return v.raw
	}
	var b []byte
	check(v.q.row("SELECT content FROM review_artifacts WHERE id=$1 AND revision=$2", v.aid, v.rev).Scan(&b))
	require(int64(len(b)) == amount(v.meta, "size") && digest(string(b)) == v.meta["digest"], 503)
	v.raw = b
	return b
}

func (s *reviewScope) list() {
	q := s.q
	visit := reviewID(q.query.Get("visitId"))
	require(q.exists("SELECT FROM stage_visits WHERE work_item_id=$1 AND id=$2", s.item, visit), 404)
	cursor, revision := "00000000-0000-0000-0000-000000000000", int64(0)
	if c := q.query.Get("cursor"); c != "" {
		a, b, _ := strings.Cut(c, "/")
		cursor, revision = reviewID(a), reviewRevision(b)
	}
	rows := collect[object](q, `SELECT jsonb_build_object('id',id,'rev',revision) FROM review_artifacts WHERE work_item_id=$1 AND visit_id=$2 AND (id,revision)>($3::uuid,$4::bigint) ORDER BY id,revision LIMIT $5`, s.item, visit, cursor, revision, q.limit+1)
	items := []object{}
	q.output = object{}
	for _, r := range rows {
		v := s.version(r["id"].(string), amount(r, "rev"))
		if len(items) == q.limit {
			q.output["nextCursor"] = cursor + "/" + strconv.FormatInt(revision, 10)
			break
		}
		items = append(items, v.meta)
		cursor, revision = v.aid, v.rev
	}
	q.output["items"] = items
	q.tag(q.actor, s.item, visit, q.output)
}

func reviewEndpoint(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	s := reviewItem(q, q.r.PathValue("id"))
	if q.op == "listArtifacts" {
		s.list()
		return
	}
	var v *reviewVersion
	var entry object
	if a := q.r.PathValue("annotationId"); a != "" {
		v, entry = s.annotation(reviewID(a))
	} else {
		v = s.version(reviewID(q.r.PathValue("artifactId")), reviewRevision(q.r.PathValue("revision")))
	}
	switch q.op {
	case "readArtifactContent":
		q.binary = v.content()
		q.mediaType = "application/octet-stream"
		if v.previewable() {
			q.mediaType = v.meta["mediaType"].(string)
		}
		q.tag(q.actor, v.aid, v.rev, v.meta["digest"], q.mediaType)
	case "readReviewProgress", "replaceReviewProgress":
		v.progress()
	case "readArtifactVersion", "listAnnotations", "createAnnotation", "importAnnotations":
		v.collection()
	default:
		v.change(entry)
	}
}

func (v *reviewVersion) tag(value any) {
	q := v.q
	q.tag(q.actor, q.roles, v.ticket.version, v.item, v.visit, v.input, v.control, v.state, v.meta, value)
}
func (v *reviewVersion) begin(annotation string) bool {
	q := v.q
	require(q.editor() || q.humanReviewer(), 403)
	require(v.active, 409)
	require(slices.Contains(v.meta["allowedActions"].([]string), "annotate"), 403)
	target := v.item + "/" + v.aid + "/" + strconv.FormatInt(v.rev, 10)
	if annotation != "" {
		target += "/" + annotation
	}
	require(q.key != "" && q.match != "", 428)
	if q.replay(target) {
		// Recheck every imported ID before returning a saved source mapping.
		if q.op == "importAnnotations" {
			for _, key := range asList(q.output["ids"]) {
				v.entry(key.(string))
			}
		}
		if q.op == "createAnnotation" || q.op == "importAnnotations" {
			q.status = 201
		}
		return false
	}
	q.precondition()
	return true
}
func (v *reviewVersion) finish(out object) {
	q := v.q
	event := id()
	out["receipt"] = object{"operationId": q.receipt, "receiptId": q.receipt, "eventId": event, "state": "recorded"}
	q.output = out
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", out, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$4::uuid::text,$5,$6,now(),0,0)`, event, q.org, q.ws, q.receipt, q.op, object{"operationId": q.receipt, "workItemId": v.item, "visitId": v.visit})
}

func reviewReceipt(q *request, action, target string) string {
	parts := strings.Split(target, "/")
	require(len(parts) == 3 || len(parts) == 4, 404)
	require(q.kind == "session" && q.team(), 404)
	if q.op == "lookupOperationReceipt" {
		index := 1
		if len(parts) == 4 {
			index = 3
		}
		require(q.input["targetId"] == parts[index], 404)
	}
	s := reviewItem(q, reviewID(parts[0]))
	v := s.version(reviewID(parts[1]), reviewRevision(parts[2]))
	require(q.editor() || q.humanReviewer(), 404)
	if action == "replaceReviewProgress" {
		require(q.humanReviewer(), 404)
	}
	if action == "importAnnotations" {
		ids := collect[string](q, `SELECT jsonb_array_elements_text(result->'ids') FROM operation_receipts WHERE actor_ref=$1 AND target_ref=$2 AND action=$3 AND (operation_key=$4 OR operation_id=nullif($5,'')::uuid)`, q.member, target, action, hash(action, target, q.input["idempotencyKey"]), q.r.PathValue("operationId"))
		require(len(ids) > 0, 404)
		for _, key := range ids {
			v.entry(key)
		}
	}
	if len(parts) == 4 {
		v.entry(reviewID(parts[3]))
	}
	return s.item
}

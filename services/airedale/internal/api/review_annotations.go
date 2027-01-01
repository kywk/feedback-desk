package api

import (
	"strconv"
	"unicode/utf8"
)

func reviewText(m object, k string) string {
	s := sdlcString(m, k)
	require(utf8.RuneCountInString(s) <= 4000, 400)
	return s
}

func (s *reviewScope) annotation(key string) (*reviewVersion, object) {
	var aid string
	var rev int64
	check(s.q.row("SELECT artifact_id,artifact_revision FROM review_annotations WHERE id=$1 ORDER BY revision DESC LIMIT 1", key).Scan(&aid, &rev))
	v := s.version(aid, rev)
	return v, v.entry(key)
}

// Only a particular revision is frozen. A later edit never changes the
// immutable entry referenced by a vote.
func (v *reviewVersion) entries(key string) []object {
	q := v.q
	rows := collect[object](q, `SELECT DISTINCT ON (a.id) entry||jsonb_build_object('frozen',EXISTS(
 SELECT FROM review_feedback_sets f WHERE f.work_item_id=$3 AND f.feedback_refs @>
 jsonb_build_array(jsonb_build_object('annotationId',a.id,'revision',a.revision))))
 FROM review_annotations a WHERE artifact_id=$1 AND artifact_revision=$2
 AND ($4 OR entry->>'role'='feedback') AND ($5::uuid IS NULL OR a.id=$5)
 ORDER BY a.id,a.revision DESC`, v.aid, v.rev, v.item, q.humanReviewer(), nullableReviewID(key))
	if rows == nil {
		rows = []object{}
	}
	for _, e := range rows {
		if e["state"] == "withdrawn" {
			continue
		}
		if ids := asList(e["attachmentIds"]); len(ids) > 0 {
			v.attachments(ids, 404)
		}
	}
	return rows
}
func nullableReviewID(key string) any {
	if key == "" {
		return nil
	}
	return key
}
func (v *reviewVersion) attachments(ids []any, status int) {
	keys := workflowStrings(ids, true)
	visible := collect[string](v.q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1 AND a.id=ANY($2::uuid[]) FOR SHARE OF a,o", v.ticket.id, keys)
	require(len(visible) == len(keys), status)
}
func (v *reviewVersion) entry(key string) object {
	rows := v.entries(key)
	require(len(rows) == 1, 404)
	return rows[0]
}
func (v *reviewVersion) appendEntry(e object, importKey string) {
	q := v.q
	e["at"] = q.runTime()
	e["frozen"] = false
	q.exec(`INSERT INTO review_annotations(organization_id,workspace_id,artifact_id,artifact_revision,id,revision,author_id,entry,import_key)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''))`, q.org, q.ws, v.aid, v.rev, e["annotationId"], e["revision"], e["actor"].(object)["actorId"], e, importKey)
}
func (v *reviewVersion) newEntry(source string) object {
	return object{"annotationId": id(), "revision": int64(1), "artifactId": v.aid, "artifactRevision": v.rev, "visitId": v.visit,
		"actor": object{"kind": "human", "actorId": v.q.user}, "source": source, "role": "feedback", "state": "open", "location": "located", "type": "comment"}
}
func (v *reviewVersion) collection() {
	q := v.q
	rows := v.entries("")
	var version int64
	for _, e := range rows {
		version += amount(e, "revision")
	}
	out := object{"annotations": rows, "version": version}
	if q.op != "listAnnotations" {
		out["metadata"] = v.meta
		out["anchorSpace"] = v.space
	}
	v.tag(out)
	if q.r.Method == "GET" {
		q.output = out
		if q.op == "listAnnotations" {
			h := q.r.Header.Values("If-None-Match")
			require(len(h) == 0 || len(h) == 1 && strongTag.MatchString(h[0]), 400)
			if since := q.query.Get("since"); since != "" {
				n, err := strconv.ParseInt(since, 10, 64)
				require(err == nil && n >= 0, 400)
				if n == version && len(h) == 1 && h[0] == q.etag {
					q.status = 304
					q.output = nil
				}
			}
		}
		return
	}
	if !v.begin("") {
		return
	}
	m := q.input
	require(sdlcID(m, "visitId") == v.visit, 409)
	q.status = 201
	if q.op == "importAnnotations" {
		v.importBatch(version)
		return
	}
	workflowFields(m, "visitId anchor body", "inReplyTo testCaseRef")
	e := v.newEntry("internal")
	e["body"] = reviewText(m, "body")
	anchor := workflowObject(m["anchor"])
	v.checkAnchor(anchor)
	e["anchor"] = anchor
	if m["testCaseRef"] != nil {
		ref := workflowObject(m["testCaseRef"])
		workflowFields(ref, "runId caseId", "")
		v.testCase(ref)
		if anchor["kind"] == "test" {
			require(anchor["caseId"] == ref["caseId"] && anchor["runId"] == ref["runId"], 400)
		}
		e["testCaseRef"] = ref
	}
	if m["inReplyTo"] != nil {
		key := sdlcID(m, "inReplyTo")
		parent := v.entry(key)
		require(parent["role"] == "feedback" && parent["state"] != "withdrawn", 400)
		e["inReplyTo"] = key
	}
	v.appendEntry(e, "")
	v.finish(object{"annotationId": e["annotationId"], "revision": e["revision"]})
}

func (v *reviewVersion) change(e object) {
	q := v.q
	v.tag(e)
	if q.op == "readAnnotation" {
		q.output = e
		return
	}
	mine := e["actor"].(object)["actorId"] == q.user
	require(mine || q.op == "actOnAnnotation" && q.humanReviewer(), 403)
	if !v.begin(e["annotationId"].(string)) {
		return
	}
	require(e["state"] != "withdrawn", 409)
	m := q.input
	switch q.op {
	case "updateAnnotation":
		workflowFields(m, "", "text suggestedCode")
		require(len(m) > 0, 400)
		if m["text"] != nil {
			e["body"] = reviewText(m, "text")
		}
		if m["suggestedCode"] != nil {
			e["suggestedCode"] = reviewText(m, "suggestedCode")
		}
	case "withdrawAnnotation":
		require(e["frozen"] != true && !q.exists(`SELECT FROM review_feedback_sets WHERE work_item_id=$1 AND feedback_refs @> jsonb_build_array(jsonb_build_object('annotationId',$2::uuid))`, v.item, e["annotationId"]), 409)
		for _, key := range []string{"body", "suggestedCode", "originalText", "imageRegion", "testCaseRef", "attachmentIds", "anchor", "reason", "inReplyTo"} {
			delete(e, key)
		}
		e["state"], e["location"] = "withdrawn", "unanchored"
	case "actOnAnnotation":
		fields(m, "action reason", "")
		action := workflowEnum(m, "action", "resolve reopen")
		require((action == "resolve") == (e["state"] == "open"), 409)
		e["state"] = map[string]string{"resolve": "resolved", "reopen": "open"}[action]
		e["reason"] = reviewText(m, "reason")
	default:
		require(false, 400)
	}
	e["revision"] = amount(e, "revision") + 1
	v.appendEntry(e, "")
	v.finish(object{"annotationId": e["annotationId"], "revision": e["revision"]})
}

func checkThreadAnnotations(q *request, refs []any) {
	if refs == nil {
		return
	}
	s := reviewItem(q, q.r.PathValue("id"))
	require(sdlcID(q.input, "visitId") == s.visit, 409)
	s.checkRefs(refs, false)
}

func freezeFeedback(q *request, workItemID string, refs []any) string {
	if refs == nil {
		return ""
	}
	s := reviewItem(q, workItemID)
	s.checkRefs(refs, true)
	key := id()
	q.exec(`INSERT INTO review_feedback_sets(organization_id,workspace_id,id,operation_id,work_item_id,visit_id,input_revision,feedback_refs)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, q.org, q.ws, key, q.receipt, s.item, s.visit, s.input, refs)
	return key
}

func (s *reviewScope) checkRefs(refs []any, freeze bool) {
	require(len(refs) > 0, 400)
	seen := map[string]bool{}
	for _, raw := range refs {
		ref := workflowObject(raw)
		workflowFields(ref, "annotationId revision artifactId artifactRevision", "")
		key := sdlcID(ref, "annotationId")
		aid := sdlcID(ref, "artifactId")
		sdlcPositive(ref, "revision")
		sdlcPositive(ref, "artifactRevision")
		require(!seen[key], 400)
		seen[key] = true
		v, e := s.annotation(key)
		require(v.active && v.aid == aid && v.rev == amount(ref, "artifactRevision") && amount(e, "revision") == amount(ref, "revision"), 409)
		require(e["role"] == "feedback" && e["state"] != "withdrawn" && (!freeze || e["location"] == "located"), 409)
	}
}

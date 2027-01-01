package api

import (
	"encoding/json"
	"slices"
	"strings"
)

func registerThread(add routes) {
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/thread", "readWorkItemThread", readWorkItemThread)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/thread/messages", "postThreadMessage", postThreadMessage)
	add("GET /api/v2/workspaces/{workspaceId}/operations/{operationId}/follow-up", "readOperationFollowUp", readOperationFollowUp)
	add("GET /api/v2/organizations/{organizationId}/me/events", "streamMyEvents", streamMyEvents)
}

func threadMember(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	require(q.team(), 403)
}

type threadHead struct {
	item, visit, input, scope string
	seq                       int64
	writable                  bool
}

// Cursor scope survives appends. The write validator additionally fences
// changes to either input, ownership, control state and the latest sequence.
func loadThread(q *request, item string) threadHead {
	t := q.scopedItemTicket(item)
	var h threadHead
	h.item = item
	var version int64
	var state, access string
	lock := " FOR SHARE OF i"
	if q.r.Method != "GET" {
		lock = " FOR UPDATE OF i"
	}
	check(q.row(`SELECT i.current_visit_id,i.input_revision,i.row_version,i.state,NOT i.write_blocked,
 coalesce((SELECT max(seq) FROM thread_entries WHERE work_item_id=i.id),0)
 FROM work_items i WHERE i.id=$1 AND i.ticket_id=$2 AND i.workflow_version_id=$3`+lock, item, t.id, t.version["workflowVersionId"]).Scan(&h.visit, &h.input, &version, &state, &h.writable, &h.seq))
	q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", item))
	check(q.row(`SELECT jsonb_build_array(w.row_version,o.row_version,b.row_version,
 (SELECT jsonb_build_array(g.row_version,k.row_version) FROM connection_grants g JOIN connections k ON k.id=g.connection_id WHERE g.id=b.grant_id),
 (SELECT jsonb_agg(ARRAY[r.id::text,r.row_version::text] ORDER BY r.id) FROM repositories r JOIN item_repositories x ON x.repository_id=r.id WHERE x.work_item_id=$3),
 (SELECT jsonb_agg(ARRAY[id::text,row_version::text] ORDER BY id) FROM external_accounts WHERE member_id=w.id))::text
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id CROSS JOIN source_bindings b WHERE w.id=$1 AND b.id=$2`, q.member, q.binding, item).Scan(&access))
	h.scope = hash("thread.v1", q.org, q.ws, q.user, q.member, q.roles, q.binding, access, item, h.visit)
	h.writable = h.writable && t.writable && state != "completed"
	q.tag(h.scope, t.version, h.input, version, h.writable, h.seq)
	return h
}

func readWorkItemThread(q *request) {
	threadMember(q)
	h := loadThread(q, q.r.PathValue("id"))
	q.output = h.page(q, q.query.Get("before"))
}

type threadPage struct{ Snapshot, Before int64 }

func (h threadHead) page(q *request, before string) object {
	p := threadPage{Snapshot: h.seq}
	if before != "" {
		threadDecode(q, h.scope, before, &p, 400)
		require(p.Snapshot <= h.seq && p.Before > 1 && p.Before <= p.Snapshot, 400)
		q.tag("history", h.scope, p, q.limit)
	}
	entries := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'entryId',id,'seq',seq,'kind','message','source','team','actor',jsonb_build_object('kind','human','actorId',author_id),
 'at',created_at,'visitId',visit_id,'body',body,'replyTo',reply_to,'operationId',receipt_id,'refs',annotation_refs::text))
 FROM thread_entries WHERE work_item_id=$1 AND seq<=$2 AND ($3::bigint=0 OR seq<$3)
 ORDER BY seq DESC LIMIT $4`, h.item, p.Snapshot, p.Before, q.limit+1)
	out := object{"threadId": h.item, "visitId": h.visit}
	if len(entries) > q.limit {
		entries = entries[:q.limit]
		p.Before = int64(entries[len(entries)-1]["seq"].(float64))
		out["nextCursor"] = threadEncode(q, h.scope, p)
	}
	slices.Reverse(entries)
	for _, entry := range entries {
		if raw, ok := entry["refs"].(string); ok {
			delete(entry, "refs")
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.UseNumber()
			refs := workflowList(workflowValue(dec, 0))
			if entry["visitId"] == h.visit && threadRefsVisible(q, h, refs) {
				entry["annotationRefs"] = refs
			}
		}
	}
	if entries == nil {
		entries = []object{}
	}
	out["entries"] = entries
	return out
}

// A withdrawn or inaccessible reference must not hide the team message.
// Propagate infrastructure failures instead of silently changing the page.
func threadRefsVisible(q *request, h threadHead, refs []any) (ok bool) {
	defer func() {
		if v := recover(); v != nil {
			if f, isFailure := v.(failure); isFailure {
				switch statusOf(f.err) {
				case 403, 404, 409, 412, 422:
					return
				}
			}
			panic(v)
		}
	}()
	probe := *q
	probe.input = object{"visitId": h.visit, "annotationRefs": refs}
	probe.r = q.r.Clone(q.ctx)
	probe.r.SetPathValue("id", h.item)
	checkThreadAnnotations(&probe, refs)
	return true
}

func postThreadMessage(q *request) {
	threadMember(q)
	require(q.editor() || q.humanReviewer(), 403)
	workflowFields(q.input, "visitId body", "replyTo annotationRefs includeThread")
	visit := sdlcID(q.input, "visitId")
	deliveryText(q.input, "body")
	reply := ""
	if q.input["replyTo"] != nil {
		reply = sdlcID(q.input, "replyTo")
	}
	include, ok := q.input["includeThread"].(bool)
	require(ok || q.input["includeThread"] == nil, 400)
	var refs []any
	if q.input["annotationRefs"] != nil {
		refs = workflowList(q.input["annotationRefs"])
		require(len(refs) > 0, 400)
		seen := map[string]bool{}
		for _, raw := range refs {
			ref := workflowObject(raw)
			workflowFields(ref, "annotationId revision artifactId artifactRevision", "")
			key := sdlcID(ref, "annotationId")
			require(!seen[key], 400)
			seen[key] = true
			sdlcID(ref, "artifactId")
			sdlcPositive(ref, "revision")
			sdlcPositive(ref, "artifactRevision")
		}
	}
	h := loadThread(q, q.r.PathValue("id"))
	require(q.match != "", 428)
	if !q.replay(h.item) {
		q.precondition()
		require(h.visit == visit && h.writable, 412)
		if reply != "" {
			var valid bool
			check(q.row("SELECT EXISTS(SELECT FROM thread_entries WHERE work_item_id=$1 AND id=$2)", h.item, reply).Scan(&valid))
			require(valid, 422)
		}
		if len(refs) > 0 {
			checkThreadAnnotations(q, refs)
		}
		h.seq++
		entry, event := id(), id()
		q.exec(`INSERT INTO thread_entries(organization_id,workspace_id,work_item_id,visit_id,id,seq,author_id,receipt_id,input_revision,body,reply_to,annotation_refs)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,'')::uuid,$12)`, q.org, q.ws, h.item, visit, entry, h.seq, q.user, q.receipt, h.input, q.input["body"], reply, q.input["annotationRefs"])
		receipt := object{"receiptId": q.receipt, "operationId": q.receipt, "eventId": event, "state": "recorded"}
		q.output = object{"entryId": entry, "receipt": receipt}
		q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", q.output, q.receipt)
		payload := object{"eventId": event, "operationId": q.receipt, "workItemId": h.item, "visitId": visit, "entryId": entry}
		q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$5,'thread.message_recorded',$6,now(),0,0)`, event, q.org, q.ws, q.receipt, event, payload)
	}
	if include {
		q.output["thread"] = h.page(q, "")
	}
	q.status = 201
	q.etag = ""
}

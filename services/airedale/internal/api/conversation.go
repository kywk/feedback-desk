package api

import (
	"slices"
	"time"
)

func registerConversation(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages", "listMessages", conversation)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages", "postMessage", conversation)
	add("PATCH /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}", "editMessage", conversation)
	add("DELETE /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/messages/{commentId}", "withdrawMessage", conversation)
	add("PUT /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/read-position", "markRead", conversation)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts", "listDrafts", conversation)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts", "createDraft", conversation)
	add("PUT /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts/{draftId}", "updateDraft", conversation)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/drafts/{draftId}/actions", "actOnDraft", conversation)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/attachments", "listAttachments", conversation)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/attachments/{attachmentId}", "downloadAttachment", conversation)
}

func conversation(q *request) {
	tid := q.r.PathValue("ticketId")
	read := q.op == "listMessages" || q.op == "listDrafts" || q.op == "listAttachments" || q.op == "downloadAttachment"
	if read || q.op == "markRead" {
		q.authorize("tickets:read")
	} else {
		q.authorize("messages:write")
	}

	current := q.readTicket(tid)
	if read {
		q.etag = ""
		q.children(tid)
		return
	}
	mid, did := q.r.PathValue("commentId"), q.r.PathValue("draftId")
	teamWriter := q.team() && (q.editor() || slices.Contains(q.roles, "reviewer"))
	visibility := "internal"
	switch q.op {
	case "markRead":
		require(q.kind != "service", 403)
		fields(q.input, "through", "")
	case "postMessage":
		fields(q.input, "body visibility", "attachmentIds")
		visibility = q.input["visibility"].(string)
		choices([]string{visibility}, "public internal")
		require(teamWriter || !q.team() && visibility == "public", 403)
		require(visibility == "public" || q.privateConversation(), 403)
		q.status = 202
	case "editMessage", "withdrawMessage":
		if q.op == "editMessage" {
			fields(q.input, "body", "")
		}
		var author, kind string
		check(q.row("SELECT author_ref,author_kind,visibility FROM messages WHERE report_id=$1 AND id=$2", tid, mid).Scan(&author, &kind, &visibility))
		require(visibility == "public" || q.privateConversation(), 404)
		require(teamWriter && kind == "team" || !q.team() && author == q.actor && (kind == "reporter" || kind == "service"), 403)
	case "createDraft", "updateDraft", "actOnDraft":
		require(teamWriter && q.privateConversation(), 403)
		if q.op == "actOnDraft" {
			fields(q.input, "action", "")
			choices([]string{q.input["action"].(string)}, "publish discard")
			if q.input["action"] == "publish" {
				visibility = "public"
			}
		} else {
			fields(q.input, "body attachmentIds", "")
		}
	default:
		require(false, 400)
	}
	if q.replay(tid + mid + did) {
		return
	}
	if q.kind == "service" {
		require(current["control"] == "active", 409)
	}
	q.precondition()
	if q.op == "markRead" {
		through, err := time.Parse(time.RFC3339Nano, q.input["through"].(string))
		latest, e := time.Parse(time.RFC3339Nano, current["latestActivityAt"].(string))
		require(err == nil && e == nil && through.Nanosecond()%1000 == 0 && !through.After(latest), 422)
		if !through.Equal(latest) {
			var visible bool
			check(q.row(`SELECT EXISTS(SELECT FROM reports WHERE id=$1 AND created_at=$2
 UNION ALL SELECT FROM messages WHERE report_id=$1 AND created_at=$2 AND deleted_at IS NULL AND ($3 OR visibility='public'))`, tid, through, q.privateConversation()).Scan(&visible))
			require(visible, 422)
		}
		q.exec(`INSERT INTO read_positions(id,organization_id,workspace_id,report_id,viewer_ref,last_read_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(organization_id,workspace_id,report_id,viewer_ref)
 DO UPDATE SET last_read_at=greatest(read_positions.last_read_at,excluded.last_read_at)`, id(), q.org, q.ws, tid, q.actor, through)
		q.record(tid)
	} else {
		requireOpenReport(current)
		public := visibility == "public"
		// A reporter reply ends the no-response timer. Changing a supplement
		// also fences work based on its previous body or attachments.
		changedInput, answer := false, false
		if public && mid != "" {
			check(q.row(`SELECT EXISTS(SELECT FROM report_events e JOIN report_events c USING(report_id,revision)
 WHERE e.report_id=$1 AND c.message_id=$2 AND c.kind='comment.created' AND e.payload->>'action'='supplement'),
 EXISTS(SELECT FROM report_events c WHERE c.report_id=$1 AND c.message_id=$2 AND c.kind='comment.created'
 AND c.revision=(SELECT max(revision) FROM report_events WHERE report_id=$1 AND payload->>'action'='request_confirmation'))`, tid, mid).Scan(&changedInput, &answer))
		}
		answered := current["status"] == "waiting" && (answer || changedInput || q.op == "postMessage" && current["reporterRef"] == q.actor)
		var rev int64
		check(q.row(`UPDATE reports SET revision=revision+CASE WHEN $2 THEN 1 ELSE 0 END,
 status=CASE WHEN $4 THEN 'in_progress' ELSE status END,
 confirmation_started_at=CASE WHEN $4 THEN NULL ELSE confirmation_started_at END,
 latest_activity_at=CASE WHEN $3 THEN clock_timestamp() ELSE latest_activity_at END WHERE id=$1 RETURNING revision`, tid, public, public && mid == "", answered).Scan(&rev))
		if changedInput || answered {
			action := "reply"
			if changedInput {
				action = "supplement"
			}
			progress := inputProgress(current)
			q.confirmationControl(tid, action, progress)
			q.event(tid, rev, "ticket.updated", nil, object{"action": action, "progress": progress, "receiptId": q.receipt})
		}
		switch q.op {
		case "postMessage":
			mid = q.message(tid, rev, q.input["body"].(string), visibility)
			q.attach(tid, rev, mid, nil, visibility)
			q.record(mid)
		case "editMessage", "withdrawMessage":
			deleting := q.op == "withdrawMessage"
			body, _ := q.input["body"].(string)
			var changed string
			check(q.row(`UPDATE messages SET body=$3,deleted_at=CASE WHEN $4 THEN clock_timestamp() END,
 revision=CASE WHEN visibility='public' THEN $5 ELSE revision+1 END
 WHERE report_id=$1 AND id=$2 AND deleted_at IS NULL RETURNING id`, tid, mid, body, deleting, rev).Scan(&changed))
			if public {
				kind := "comment.updated"
				if deleting {
					kind = "comment.deleted"
				}
				q.event(tid, rev, kind, mid, object{})
			}
			q.record(mid)
		default:
			q.draft(tid, did, rev)
		}
	}
	q.finish(false)
}

func (q *request) message(tid string, rev int64, body, visibility string) string {
	mid, kind := id(), "reporter"
	if q.team() {
		kind = "team"
	} else if q.kind == "service" {
		kind = "service"
	}
	q.exec(`INSERT INTO messages(id,organization_id,workspace_id,report_id,author_id,author_ref,revision,author_kind,visibility,body,created_at)
 VALUES($1,$2,$3,$4,nullif($5,'')::uuid,$6,$7,$8,$9,$10,CASE WHEN $9='public' THEN (SELECT latest_activity_at FROM reports WHERE id=$4) ELSE clock_timestamp() END)`, mid, q.org, q.ws, tid, q.member, q.actor, rev, kind, visibility, body)
	if visibility == "public" {
		q.event(tid, rev, "comment.created", mid, object{})
	}
	return mid
}

func (q *request) draft(tid, did string, rev int64) {
	if did == "" {
		did = id()
		q.exec(`INSERT INTO message_drafts(id,organization_id,workspace_id,report_id,author_id,body,state)
 VALUES($1,$2,$3,$4,$5,$6,'draft')`, did, q.org, q.ws, tid, q.member, q.input["body"])
	} else {
		var body string
		check(q.row("SELECT body FROM message_drafts WHERE report_id=$1 AND id=$2 AND state='draft' FOR UPDATE", tid, did).Scan(&body))
		switch q.input["action"] {
		case "publish":
			mid := q.message(tid, rev, body, "public")
			q.exec("UPDATE attachments SET message_id=$2,draft_id=NULL,visibility='public',revision=$3 WHERE draft_id=$1 AND object_id IN (SELECT id FROM objects WHERE deleted_at IS NULL AND state='available' AND expires_at IS NULL)", did, mid, rev)
			q.exec("UPDATE message_drafts SET state='published',published_id=$2 WHERE id=$1", did, mid)
			q.record(mid)
			return
		case "discard":
			q.exec("UPDATE message_drafts SET state='discarded' WHERE id=$1", did)
		default:
			q.exec("UPDATE message_drafts SET body=$2 WHERE id=$1", did, q.input["body"])
		}
	}
	q.attach(tid, rev, nil, did, "internal")
	keep, _ := q.input["attachmentIds"].([]string)
	q.exec(`UPDATE objects SET state='deleting',deleted_at=clock_timestamp() WHERE id IN
 (SELECT object_id FROM attachments WHERE draft_id=$1 AND NOT(id::text=ANY(coalesce($2::text[], '{}'))))`, did, keep)
	q.record(did)
}

const authorJoin = ` LEFT JOIN workspace_members w ON w.id=m.author_id LEFT JOIN organization_members om ON om.id=w.member_id LEFT JOIN users u ON u.id=om.user_id `

func (q *request) privateConversation() bool {
	return q.team() && q.rpcID == nil && q.kind != "inspection"
}

func (q *request) children(tid string) {
	args := []any{tid, q.cursor(), q.limit + 1}
	switch q.op {
	case "listMessages":
		q.page(collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('operationId',
 (SELECT op.id FROM operation_receipts op WHERE op.actor_ref=m.author_ref AND op.action IN ('postMessage','actOnDraft') AND op.result->>'resourceId'=m.id::text LIMIT 1),
 'commentId',m.id,'authorRef',m.author_ref,
 'origin',CASE WHEN m.author_kind='agent' THEN 'ai_generated' ELSE 'human' END,
 'authorName',coalesce(u.display_name,r.reporter_name,'報案人'),'revision',m.revision::text,'occurredAt',m.created_at,
 'authorKind',m.author_kind,'visibility',m.visibility,'body',m.body,'attachmentIds',
 ARRAY(SELECT a.id FROM attachments a JOIN objects o ON o.id=a.object_id WHERE a.message_id=m.id AND a.report_id=m.report_id AND ($4 OR a.visibility='public') AND o.expires_at IS NULL AND o.deleted_at IS NULL AND o.state='available' ORDER BY a.id)))
 FROM messages m JOIN reports r ON r.id=m.report_id `+authorJoin+`
 WHERE m.report_id=$1 AND m.id::text>$2 AND m.deleted_at IS NULL AND ($4 OR m.visibility='public') ORDER BY m.id LIMIT $3`, append(args, q.privateConversation())...), "commentId")
		if q.output["nextCursor"] == nil {
			delete(q.output, "nextCursor")
		}
	case "listDrafts":
		require(q.privateConversation(), 403)
		q.page(collect[object](q, `SELECT jsonb_build_object('draftId',m.id,'authorRef',m.author_id,
 'authorName',u.display_name,'revision',m.row_version::text,'occurredAt',m.created_at,'state',m.state,'body',m.body,
 'attachmentIds',ARRAY(SELECT a.id FROM attachments a JOIN objects o ON o.id=a.object_id WHERE draft_id=m.id AND a.report_id=m.report_id AND o.deleted_at IS NULL AND o.state='available' AND o.expires_at IS NULL ORDER BY a.id))
 FROM message_drafts m `+authorJoin+` WHERE m.report_id=$1 AND m.id::text>$2 AND m.state='draft' ORDER BY m.id LIMIT $3`, args...), "draftId")
	case "listAttachments", "downloadAttachment":
		q.attachments(tid)
	}
}

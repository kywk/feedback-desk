package api

import (
	"strconv"
	"strings"
)

func registerInspection(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/inspection/tickets", "inspectTickets", inspectTickets)
	add("POST /api/v1/workspaces/{workspaceId}/inspection/tickets/{ticketId}/actions", "inspectTicketAction", inspectTicketAction)
}

// Use the same native source and version tuple for list and mutation. Neither
// the public response nor the query needs ticket text or private messages.
const inspectionRow = `SELECT jsonb_build_object(
 'ticketId',r.id,'displayKey',r.display_key,'status',CASE WHEN r.status='expired' THEN 'closed' ELSE r.status END,
 'latestActivityAt',r.latest_activity_at,
 'replyNeeded',r.status IN ('open','reopened','in_progress') AND coalesce((
 SELECT m.author_kind='reporter' FROM messages m WHERE m.report_id=r.id AND m.visibility='public'
 AND m.deleted_at IS NULL ORDER BY m.created_at DESC,m.id DESC LIMIT 1),true),
 'version',concat_ws(':',r.row_version,t.row_version,b.row_version,t.source_revision,t.input_revision,t.control_version),
 'blocked',t.write_blocked OR t.control<>'active' OR r.completed_at IS NOT NULL)
 FROM reports r JOIN source_refs s ON s.report_id=r.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 JOIN tickets t ON t.source_ref_id=s.id AND t.id=r.id
 WHERE r.deleted_at IS NULL AND r.workspace_id=$1 AND b.id=nullif($2,'')::uuid`

func (q *request) inspectionTag(row object) string {
	return strconv.Quote(hash("inspection", q.ws, q.actor, q.binding, row))
}

func inspectTickets(q *request) {
	q.authorize("inspection:read")
	require(q.kind == "inspection" && q.team(), 403)
	rows := collect[object](q, inspectionRow+" AND r.id::text>$3 ORDER BY r.id LIMIT $4", q.ws, q.binding, q.cursor(), q.limit+1)
	q.page(rows, "ticketId")
	for _, row := range q.output["items"].([]object) {
		row["etag"] = q.inspectionTag(row)
		row["publicProgress"] = q.publicProgress(row["ticketId"].(string), nil)
		delete(row, "version")
		delete(row, "blocked")
	}
	q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 VALUES($1,$2,$3,$4,$5,$3::uuid::text,$6,'recorded')`, id(), q.org, q.ws, q.actor, q.op, q.trace)
}

func inspectTicketAction(q *request) {
	action, _ := q.input["action"].(string)
	scope := "inspection:reply"
	switch action {
	case "request_confirmation":
		scope = "inspection:confirm"
		fields(q.input, "action body", "")
	case "reply":
		fields(q.input, "action body", "")
	case "edit":
		fields(q.input, "action commentId body", "")
	case "withdraw":
		fields(q.input, "action commentId", "")
	default:
		require(false, 400)
	}
	q.authorize(scope)
	require(q.kind == "inspection" && q.team(), 403)
	tid := q.r.PathValue("ticketId")
	current := q.one(inspectionRow+" AND r.id=$3 FOR UPDATE OF r,t", q.ws, q.binding, tid)
	mid, _ := q.input["commentId"].(string)
	if mid != "" {
		require(uuid7.MatchString(mid), 400)
		mid = strings.ToLower(mid)
		var allowed bool
		check(q.row(`SELECT visibility='public' AND author_kind='team' FROM messages
 WHERE report_id=$1 AND id=$2 FOR UPDATE`, tid, mid).Scan(&allowed))
		require(allowed, 403)
	}
	if q.replay(tid) {
		return
	}
	q.etag = q.inspectionTag(current)
	q.precondition()
	requireOpenReport(current)
	require(current["blocked"] == false, 409)
	confirm := action == "request_confirmation"
	if confirm {
		q.requestDelivery(tid, current)
	}
	// Editing or withdrawing the current answer cancels its expiry timer.
	reset := false
	if mid != "" && current["status"] == "waiting" {
		check(q.row(`SELECT EXISTS(SELECT FROM report_events WHERE report_id=$1 AND message_id=$2 AND kind='comment.created'
 AND revision=(SELECT max(revision) FROM report_events WHERE report_id=$1 AND payload->>'action'='request_confirmation'))`, tid, mid).Scan(&reset))
	}
	var rev int64
	check(q.row(`UPDATE reports SET revision=revision+1,
 latest_activity_at=CASE WHEN $2 THEN clock_timestamp() ELSE latest_activity_at END,
 status=CASE WHEN $3 THEN 'waiting' WHEN $4 THEN 'in_progress' ELSE status END,
 confirmation_started_at=CASE WHEN $3 THEN clock_timestamp() WHEN NOT $4 THEN confirmation_started_at END,
 reminded_days=CASE WHEN $3 THEN '{}'::integer[] ELSE reminded_days END
 WHERE id=$1 RETURNING revision`, tid, mid == "", confirm, reset).Scan(&rev))
	if confirm || reset {
		progress, status, eventAction := "received", "in_progress", "reply"
		if confirm {
			status, progress, _ = confirmationState(current, action)
			eventAction = action
		}
		q.confirmationControl(tid, eventAction, progress)
		q.event(tid, rev, "ticket.updated", nil, object{"action": eventAction, "previousStatus": current["status"], "status": status, "progress": progress, "receiptId": q.receipt})
	}
	body, _ := q.input["body"].(string)
	if mid == "" {
		mid = q.message(tid, rev, body, "public")
	} else {
		deleting := action == "withdraw"
		check(q.row(`UPDATE messages SET body=$3,revision=$4,deleted_at=CASE WHEN $5 THEN clock_timestamp() END,
 origin=CASE WHEN origin='ai_confirmed' AND body<>$3 AND NOT $5 THEN 'ai_assisted' ELSE origin END
 WHERE report_id=$1 AND id=$2 AND deleted_at IS NULL RETURNING id`, tid, mid, body, rev, deleting).Scan(&mid))
		kind := "comment.updated"
		if deleting {
			kind = "comment.deleted"
		}
		q.event(tid, rev, kind, mid, object{})
	}
	q.record(mid)
	q.finish(false)
}

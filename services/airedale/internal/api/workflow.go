package api

import (
	"slices"
	"strings"
)

func registerWorkflow(add routes) {
	add("POST "+ticket+"/actions", "actOnTicket", workflow)
	add("POST "+ticket+"/acceptance", "acceptTicket", workflow)
	add("GET "+ticket+"/acceptance", "listAcceptances", history)
	add("GET "+ticket+"/handoffs", "listHandoffs", history)
	const inspection = workspace + "/inspection/tickets"
	add("GET "+inspection, "inspectTickets", inspect)
	add("POST "+inspection+"/{ticketId}/actions", "inspectTicketAction", inspect)
	add("POST /mcp", "reportMcp", mcp)
}

func history(q *request) {
	q.authorize("tickets:read")
	tid := q.r.PathValue("ticketId")
	q.readTicket(tid)
	q.etag = ""
	if q.op == "listHandoffs" {
		require(q.team(), 403)
		q.page(collect[object](q, `SELECT jsonb_build_object('handoffId',h.id,'authorRef',h.author_id,'authorName',u.display_name,'body',h.body,'occurredAt',h.created_at)
 FROM handoff_notes h JOIN workspace_members w ON w.id=h.author_id JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE h.report_id=$1 AND h.id::text>$2 ORDER BY h.id LIMIT $3`, tid, q.cursor(), q.limit+1), "handoffId")
		return
	}
	items := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('id',id,'outcome',outcome,'reporterRef',reporter_ref,'revision',revision::text,'comment',comment,'occurredAt',created_at))
 FROM report_acceptances WHERE report_id=$1 AND id::text>$2 ORDER BY id LIMIT $3`, tid, q.cursor(), q.limit+1)
	q.page(items, "id")
	for _, m := range items {
		delete(m, "id")
		q.presentReporter(m)
	}
}

func workflow(q *request) {
	q.authorize("tickets:write")
	q.transition()
}

func (q *request) transition() {
	tid := q.r.PathValue("ticketId")
	current := q.readTicket(tid)
	reporter := current["reporterRef"] == q.member || q.kind == "ticket" && current["reporterRef"] == q.actor
	m := q.input
	action, _ := m["action"].(string)
	if q.op == "acceptTicket" {
		require(reporter, 403)
		fields(m, "outcome", "comment")
		action = m["outcome"].(string)
		choices([]string{action}, "resolved unresolved help")
		q.status = 202
	} else {
		extra, ok := map[string]string{"claim": "", "assign": "assigneeId", "handoff": "assigneeId body", "takeover": "", "release": "", "close": "", "reopen": "", "share": "shared", "request_confirmation": "body"}[action]
		require(ok, 400)
		fields(m, "action "+extra, "")
		if action == "close" {
			require(q.admin() || reporter, 403)
		} else {
			require(q.editor(), 403)
		}
	}
	if q.replay(tid) {
		q.etag = ""
		return
	}
	q.precondition()
	status := current["status"].(string)
	manual := current["control"] == "manual_takeover"
	done := status == "closed" || status == "resolved"
	require(done == (action == "reopen"), 409)
	kind := "ticket.updated"
	assignee := current["assigneeId"]
	shared := current["shared"]
	switch action {
	case "claim":
		require(assignee == nil, 409)
		assignee = q.member
	case "assign", "handoff":
		target := m["assigneeId"].(string)
		require(uuid.MatchString(target), 400)
		var active bool
		check(q.row(`SELECT true FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE w.id=$1 AND w.state='active' AND o.state='active' AND u.disabled_at IS NULL AND u.kind='human'
 AND EXISTS(SELECT FROM member_roles WHERE member_id=w.id AND role<>'reporter') FOR SHARE OF o,u`, target).Scan(&active))
		assignee = target
		if action == "handoff" {
			q.exec(`INSERT INTO handoff_notes(id,organization_id,workspace_id,report_id,author_id,body) VALUES($1,$2,$3,$4,$5,$6)`, id(), q.org, q.ws, tid, q.member, m["body"])
		}
	case "share":
		shared = m["shared"]
	case "takeover", "release":
		require(manual != (action == "takeover"), 409)
		manual = !manual
	case "request_confirmation":
		status = "waiting"
	case "close":
		status, manual, kind = "closed", false, "ticket.closed"
	case "reopen":
		status, manual, kind = "reopened", false, "ticket.reopened"
	case "resolved", "unresolved", "help":
		require(action == "resolved" || status == "waiting", 409)
		switch action {
		case "resolved":
			status, manual, kind = "resolved", false, "ticket.closed"
		case "unresolved":
			status, kind = "reopened", "ticket.reopened"
		case "help":
			status, manual = "in_progress", true
		}
	}
	var rev int64
	check(q.row(`UPDATE reports SET status=$2,takeover=$3,assignee_id=$4,shared=$5,revision=revision+1,
 completed_at=CASE WHEN $2 IN ('closed','resolved') THEN clock_timestamp() END,
 latest_activity_at=CASE WHEN $6 THEN clock_timestamp() ELSE latest_activity_at END
 WHERE id=$1 RETURNING revision`, tid, status, manual, assignee, shared, action == "request_confirmation" || q.op == "acceptTicket").Scan(&rev))
	if q.op == "acceptTicket" {
		q.exec(`INSERT INTO report_acceptances(id,organization_id,workspace_id,report_id,revision,reporter_ref,outcome,comment,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id(), q.org, q.ws, tid, rev, current["reporterRef"], action, m["comment"], q.receipt)
	}
	if action == "request_confirmation" {
		q.message(tid, rev, m["body"].(string), "public")
	}
	q.event(tid, rev, kind, nil, object{})
	q.record(tid)
	q.finish(false)
}

func inspect(q *request) {
	if q.op == "inspectTickets" {
		q.authorize("inspection:read")
		require(q.kind == "inspection" && q.team(), 403)
		ids := collect[string](q, "SELECT id::text FROM reports WHERE deleted_at IS NULL AND id::text>$1 ORDER BY id LIMIT $2", q.cursor(), q.limit+1)
		items := []object{}
		for i, tid := range ids {
			m := object{"ticketId": tid}
			if i < q.limit {
				row := q.readTicket(tid)
				for _, k := range []string{"displayKey", "status", "replyNeeded", "latestActivityAt"} {
					m[k] = row[k]
				}
				m["etag"] = q.etag
				q.etag = ""
				q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,'recorded')`, id(), q.org, q.ws, q.actor, q.op, tid, q.trace)
			}
			items = append(items, m)
		}
		q.page(items, "ticketId")
		return
	}
	m := q.input
	if m["action"] == "request_confirmation" {
		q.authorize("inspection:confirm")
		require(q.kind == "inspection", 403)
		q.transition()
		return
	}
	q.authorize("inspection:reply")
	require(q.kind == "inspection" && (q.editor() || slices.Contains(q.roles, "reviewer")), 403)
	switch m["action"] {
	case "reply":
		fields(m, "action body", "")
		q.op = "postMessage"
		m["visibility"] = "public"
	case "edit", "withdraw":
		if m["action"] == "edit" {
			fields(m, "action commentId body", "")
			q.op = "editMessage"
		} else {
			fields(m, "action commentId", "")
			q.op = "withdrawMessage"
		}
		mid := m["commentId"].(string)
		require(uuid.MatchString(mid), 400)
		q.r.SetPathValue("commentId", strings.ToLower(mid))
		delete(m, "commentId")
	default:
		require(false, 400)
	}
	delete(m, "action")
	q.converse(q.r.PathValue("ticketId"), false)
	q.status = 200
}

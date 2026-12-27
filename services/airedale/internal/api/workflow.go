package api

func registerWorkflow(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/actions", "controlTicket", workflow)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/acceptance", "acceptTicket", workflow)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/acceptance", "listAcceptances", history)
}

func (q *request) requireReporter(current object) {
	ref := q.member
	if q.kind == "ticket" {
		ref = q.actor
	}
	require(ref != "" && current["reporterRef"] == ref, 403)
}

func history(q *request) {
	q.authorize("tickets:read")
	tid := q.r.PathValue("ticketId")
	q.requireReporter(q.readTicket(tid))
	q.etag = ""
	items := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('id',id,'outcome',outcome,'reporterRef',reporter_ref,'revision',revision::text,'comment',comment,'occurredAt',created_at))
 FROM report_acceptances WHERE report_id=$1 AND id::text>$2 ORDER BY id LIMIT $3`, tid, q.cursor(), q.limit+1)
	q.page(items, "id")
	for _, m := range items {
		delete(m, "id")
		q.presentReporter(m)
	}
}

func requireOpenReport(current object) {
	require(current["completedAt"] == nil, 409)
	switch current["status"] {
	case "open", "in_progress", "reopened", "waiting":
	default:
		require(false, 409)
	}
}

func workflow(q *request) {
	q.authorize("tickets:write")
	tid := q.r.PathValue("ticketId")
	current := q.readTicket(tid)
	var action string
	switch q.op {
	case "acceptTicket":
		q.requireReporter(current)
		fields(q.input, "outcome", "comment")
		action = q.input["outcome"].(string)
		choices([]string{action}, "resolved unresolved help")
	case "controlTicket":
		require(q.editor(), 403)
		fields(q.input, "action body", "")
		action = q.input["action"].(string)
		require(action == "request_confirmation", 400)
	default:
		require(false, 400)
	}
	q.status = 202
	if q.replay(tid) {
		return
	}
	q.precondition()
	requireOpenReport(current)
	status, progress, event := confirmationState(current, action)
	var rev int64
	check(q.row(`UPDATE reports SET status=$2,revision=revision+1,
 completed_at=CASE WHEN $2='resolved' THEN clock_timestamp() END,
 latest_activity_at=clock_timestamp() WHERE id=$1 RETURNING revision`, tid, status).Scan(&rev))
	stopping := q.confirmationControl(tid, action, progress)
	if action == "request_confirmation" {
		q.message(tid, rev, q.input["body"].(string), "public")
	} else {
		q.exec(`INSERT INTO report_acceptances(id,organization_id,workspace_id,report_id,revision,reporter_ref,outcome,comment,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id(), q.org, q.ws, tid, rev, current["reporterRef"], action, q.input["comment"], q.receipt)
	}
	q.event(tid, rev, event, nil, object{})
	q.record(tid)
	if stopping {
		q.output["state"] = "stopping"
	}
	q.finish(false)
}

// A reporter can close their own report directly. Only a pending answer
// can be disputed or escalated. A new round never releases human control.
func confirmationState(current object, action string) (status, progress, event string) {
	switch action {
	case "request_confirmation":
		return "waiting", "waiting_confirmation", "ticket.updated"
	case "resolved":
		return "resolved", "completed", "ticket.closed"
	case "unresolved":
		require(current["status"] == "waiting", 409)
		progress = "received"
		if current["control"] != "active" {
			progress = "manual"
		}
		return "reopened", progress, "ticket.reopened"
	case "help":
		require(current["status"] == "waiting", 409)
		return "in_progress", "manual", "ticket.updated"
	default:
		require(false, 400)
		return
	}
}

func (q *request) confirmationControl(tid, action, progress string) bool {
	// Lock the dispatch authority before inspecting attempts. The dispatch
	// trigger takes a conflicting share lock, including on a late claim.
	var version int64
	check(q.row(`UPDATE tickets SET progress=$2,
 control=CASE WHEN $3='resolved' THEN 'paused'
 WHEN $3='help' AND control<>'manual_takeover' THEN 'awaiting_human' ELSE control END,
 write_blocked=write_blocked OR $3 IN ('resolved','help'),
 control_version=control_version+CASE WHEN $3 IN ('resolved','help') THEN 1 ELSE 0 END,
 round=round+CASE WHEN $3='unresolved' THEN 1 ELSE 0 END,
 input_revision=CASE WHEN $3='unresolved' THEN 'i'||(substring(input_revision FROM 2)::numeric+1)::text ELSE input_revision END
 WHERE id=$1 RETURNING control_version`, tid, progress, action).Scan(&version))
	if action != "resolved" && action != "help" {
		return false
	}
	q.exec(`UPDATE task_attempts SET phase='stopping' WHERE task_id IN
 (SELECT id FROM tasks WHERE ticket_id=$1) AND phase IN ('claimed','sent_unknown','running')`, tid)
	var stopping bool
	check(q.row(`SELECT EXISTS(SELECT FROM task_attempts a JOIN tasks t ON t.id=a.task_id
 WHERE t.ticket_id=$1 AND a.phase='stopping')`, tid).Scan(&stopping))
	return stopping
}

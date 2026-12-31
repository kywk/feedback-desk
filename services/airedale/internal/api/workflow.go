package api

func registerWorkflow(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/handoffs", "listHandoffs", handoffs)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/supplements", "supplementTicket", workflow)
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
	items := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('id',id,'outcome',outcome,'reporterRef',reporter_ref,'revision',revision::text,'comment',comment,'occurredAt',created_at,
 'publicResultIds',(SELECT e.payload->'publicResultIds' FROM report_events e WHERE e.report_id=report_acceptances.report_id
 AND e.revision=report_acceptances.revision AND e.payload->>'action'='unresolved' LIMIT 1)))
 FROM report_acceptances WHERE report_id=$1 AND id::text>$2 ORDER BY id LIMIT $3`, tid, q.cursor(), q.limit+1)
	q.page(items, "id")
	for _, m := range items {
		delete(m, "id")
		q.presentReporter(m)
	}
	q.tag(q.output)
}

func requireOpenReport(current object) {
	require(current["completedAt"] == nil, 409)
	switch current["status"] {
	case "open", "in_progress", "reopened", "waiting":
	default:
		require(false, 409)
	}
}

func handoffs(q *request) {
	q.authorize("tickets:read")
	require(q.editor(), 403)
	items := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('handoffId',h.id,'authorRef',h.author_id,
 'authorName',u.display_name,'occurredAt',h.created_at,'body',h.body,'assigneeId',o2.user_id) || h.context)
 FROM handoff_notes h JOIN workspace_members w ON w.id=h.author_id
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 LEFT JOIN workspace_members a ON a.id=h.assignee_id LEFT JOIN organization_members o2 ON o2.id=a.member_id
 WHERE h.report_id=$1 AND h.id::text>$2 ORDER BY h.id LIMIT $3`, q.r.PathValue("ticketId"), q.cursor(), q.limit+1)
	for _, note := range items {
		if current, ok := note["current"].(object); ok {
			q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", current["workItemId"]))
		}
	}
	q.page(items, "handoffId")
	q.tag(q.output)
}

func (q *request) workflowAction(current object) string {
	switch q.op {
	case "acceptTicket":
		q.requireReporter(current)
		return acceptanceInput(q.input)
	case "supplementTicket":
		if !q.editor() {
			q.requireReporter(current)
		}
		fields(q.input, "body", "attachmentIds")
		return "supplement"
	case "controlTicket":
		action, _ := q.input["action"].(string)
		if isReview(action) {
			require(q.humanReviewer(), 403)
			fields(q.input, "action planId planRevision inputRevision policyRevision bases reason", "")
			return action
		}
		require(q.editor(), 403)
		switch action {
		case "pause", "return_ai", "guide":
			require(q.kind == "session", 403)
			if action == "guide" {
				fields(q.input, "action body", "")
			} else {
				fields(q.input, "action", "")
			}
		case "assign":
			fields(q.input, "action assigneeId", "")
		case "handoff":
			fields(q.input, "action assigneeId body", "")
		case "share":
			fields(q.input, "action shared", "")
		case "request_confirmation":
			confirmationInput(q.input)
		case "classify":
			fields(q.input, "action severity priority reason", "")
			choices([]string{q.input["severity"].(string)}, "S1 S2 S3 S4")
			choices([]string{q.input["priority"].(string)}, "P0 P1 P2 P3")
		case "retry":
			fields(q.input, "action operationId", "")
			registryID(q.input["operationId"])
		case "claim", "takeover", "close", "reopen", "analyze", "cancel", "reconcile":
			fields(q.input, "action", "")
		default:
			require(false, 400)
		}
		return action
	}
	require(false, 400)
	return ""
}

// Public assignee IDs come from listWorkspaceMembers. Persist the scoped
// membership key only after checking that the developer is still active.
func (q *request) assignee(action string, current object) any {
	switch action {
	case "claim":
		require(current["assigneeId"] == nil, 409)
		return q.member
	case "takeover":
		return q.member
	case "assign", "handoff":
		user := q.input["assigneeId"].(string)
		require(uuid7.MatchString(user), 400)
		var member string
		check(q.row(`SELECT w.id FROM workspace_members w JOIN organization_members o ON o.id=w.member_id
 JOIN users u ON u.id=o.user_id JOIN member_roles r ON r.member_id=w.id
 WHERE u.id=$1 AND u.kind='human' AND u.disabled_at IS NULL AND o.state='active'
 AND w.state='active' AND r.role='developer' FOR SHARE OF w,o,u`, user).Scan(&member))
		return member
	}
	return nil
}

func (q *request) canObjectToExpiry(current object) bool {
	return current["status"] == "expired" && current["reporterRef"] == q.actor &&
		(q.kind != "service" || current["control"] == "paused")
}

func (q *request) requireWorkflowState(current object, action string) {
	// Expiry pauses automation. Only the reporter's objection may cross that fence.
	if action == "unresolved" && q.canObjectToExpiry(current) {
		return
	}
	if q.kind == "service" {
		require(current["control"] == "active", 409)
	}
	if action == "reopen" {
		require(current["sourceState"] == "closed", 409)
	} else {
		requireOpenReport(current)
	}
}

// readTicket holds both rows. Match the exact expiry fence and the most
// recent confirmation, even when reminders advanced the source revision.
// An older PM reply cannot authorize a later human confirmation.
func (q *request) resumeExpiredPM(tid string) bool {
	tag, err := q.tx.Exec(q.ctx, `UPDATE tickets t SET control='active',write_blocked=false,control_version=control_version+1
 FROM reports r JOIN report_events e ON e.report_id=r.id AND e.revision=r.revision
 JOIN LATERAL (SELECT actor_ref,payload,snapshot FROM report_events
 WHERE report_id=r.id AND kind='ticket.updated' AND payload->>'action'='request_confirmation'
 ORDER BY revision DESC LIMIT 1) answer ON true
 JOIN pm_publications pub ON pub.ticket_id=r.id AND pub.kind='reply' AND pub.receipt_id::text=answer.payload->>'receiptId'
 WHERE t.id=$1 AND t.id=r.id AND r.status='expired' AND r.reporter_ref=$2 AND NOT r.takeover
 AND t.source_revision=r.revision::text AND t.control='paused' AND t.write_blocked AND t.progress='completed'
 AND e.kind='ticket.closed' AND e.actor_ref='system:confirmation'
 AND e.payload @> '{"closureReason":"expired","previousControl":"active"}'
 AND e.snapshot @> jsonb_build_object('control','paused','progress','completed','controlVersion',t.control_version,
 'round',t.round,'inputRevision',t.input_revision)
 AND answer.actor_ref='agent:pm' AND answer.snapshot @> jsonb_build_object('control','active',
 'progress','waiting_confirmation','controlVersion',t.control_version-1,'round',t.round,'inputRevision',t.input_revision)
 AND EXISTS (SELECT FROM workspaces aw JOIN organizations ao ON ao.id=aw.organization_id
 JOIN analysis_policies ap ON ap.workspace_id=aw.id AND ap.organization_id=ao.id
 WHERE aw.id=r.workspace_id AND aw.state='active' AND ao.state='active' AND aw.auto_triage
 AND ap.policy @> '{"enabled":true,"routes":[{"role":"pm","enabled":true}]}'
 FOR SHARE OF aw,ao,ap)`, tid, q.actor)
	check(err)
	return tag.RowsAffected() == 1
}

func workflow(q *request) {
	requested, _ := q.input["action"].(string)
	if q.op == "controlTicket" && isReview(requested) {
		q.authorize("tickets:read")
	} else {
		q.authorize("tickets:write")
	}
	tid := q.r.PathValue("ticketId")
	current := q.readTicket(tid)
	if q.external != nil {
		q.reconcileExternalTicket(tid)
		return
	}
	action := q.workflowAction(current)
	q.status = 202
	if q.replay(tid) {
		return
	}
	q.precondition()
	q.requireWorkflowState(current, action)
	switch action {
	case "request_confirmation":
		q.requestDelivery(tid, current)
	case "resolved", "unresolved":
		q.acceptDelivery(tid, current, action)
	case "approve", "reject", "request_changes":
		q.reviewControl(tid, action, current)
		return
	case "assign", "claim", "handoff":
		q.assignResponsibility(tid, action, current)
		return
	case "pause", "guide", "return_ai", "cancel", "reconcile", "analyze", "retry", "classify":
		q.analysisControl(tid, action, current)
		return
	}
	status, progress, event := confirmationState(current, action)
	auto := current["control"] == "active"
	if action == "unresolved" && current["status"] == "expired" {
		auto = current["control"] == "paused" && q.canObjectToExpiry(current) && q.resumeExpiredPM(tid)
		progress = "manual"
		if auto {
			progress = "received"
		}
	}
	member := q.assignee(action, current)
	var rev int64
	check(q.row(`UPDATE reports SET status=$2,revision=revision+1,
 completed_at=CASE WHEN $2 IN ('resolved','closed') THEN clock_timestamp() END,
 confirmation_started_at=CASE WHEN $3='request_confirmation' THEN clock_timestamp() WHEN $2='waiting' THEN confirmation_started_at END,
 reminded_days=CASE WHEN $3='request_confirmation' THEN '{}'::integer[] ELSE reminded_days END,
 auto_close_blocked=coalesce($4,auto_close_blocked),assignee_id=coalesce($5,assignee_id),
 shared=coalesce($6,shared),takeover=takeover OR $3='takeover',
 latest_activity_at=clock_timestamp() WHERE id=$1 RETURNING revision`, tid, status, action, q.input["preventAutoClose"], member, q.input["shared"]).Scan(&rev))
	stopping := q.confirmationControl(tid, action, progress)
	switch action {
	case "request_confirmation", "supplement":
		mid := q.message(tid, rev, q.input["body"].(string), "public")
		q.attach(tid, rev, mid, nil, "public")
	case "resolved", "unresolved", "help":
		q.exec(`INSERT INTO report_acceptances(id,organization_id,workspace_id,report_id,revision,reporter_ref,outcome,comment,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id(), q.org, q.ws, tid, rev, current["reporterRef"], action, q.input["comment"], q.receipt)
	}
	payload := object{"action": action, "previousStatus": current["status"], "status": status, "progress": progress, "receiptId": q.receipt}
	if ids := q.input["publicResultIds"]; ids != nil {
		payload["publicResultIds"] = ids
	}
	q.event(tid, rev, event, nil, payload)
	if auto && (action == "supplement" || action == "unresolved" || action == "reopen") {
		q.enqueuePM(tid)
	}
	q.record(tid)
	if stopping {
		q.output["state"] = "stopping"
	}
	q.finish(false)
}

func inputProgress(current object) string {
	if current["control"] != "active" {
		return "manual"
	}
	return "received"
}

func confirmationState(current object, action string) (status, progress, event string) {
	switch action {
	case "share":
		return current["status"].(string), current["progress"].(string), "ticket.updated"
	case "request_confirmation":
		return "waiting", "waiting_confirmation", "ticket.updated"
	case "close":
		return "closed", "completed", "ticket.closed"
	case "resolved":
		return "resolved", "completed", "ticket.closed"
	case "unresolved", "reopen":
		require(action == "reopen" || current["status"] == "waiting" || current["status"] == "expired", 409)
		return "reopened", inputProgress(current), "ticket.reopened"
	case "supplement":
		return "in_progress", inputProgress(current), "ticket.updated"
	case "help", "takeover":
		return "in_progress", "manual", "ticket.updated"
	default:
		require(false, 400)
		return
	}
}

func (q *request) confirmationControl(tid, action, progress string) bool {
	// Fence dispatch before requesting cancellation. Reopening never implicitly
	// returns a paused or manually controlled ticket to automation.
	if action == "supplement" || action == "reopen" {
		q.invalidateDelivery(tid)
	}
	block := action == "resolved" || action == "close" || action == "help" || action == "takeover"
	round := action == "unresolved" || action == "reopen"
	q.exec(`UPDATE tickets SET progress=$2,
 control=CASE WHEN $3 IN ('resolved','close') THEN 'paused' WHEN $3='takeover' THEN 'manual_takeover'
 WHEN $3='help' AND control<>'manual_takeover' THEN 'awaiting_human' ELSE control END,
 write_blocked=write_blocked OR $4,
 control_version=control_version+CASE WHEN $4 THEN 1 ELSE 0 END,
 round=round+CASE WHEN $5 THEN 1 ELSE 0 END,
 input_revision=CASE WHEN $5 OR $3='supplement' THEN 'i'||(substring(input_revision FROM 2)::numeric+1)::text ELSE input_revision END
 WHERE id=$1`, tid, progress, action, block, round)
	if !block && !round && action != "supplement" && action != "request_confirmation" {
		return false
	}
	q.stopTasks(tid)
	if !block {
		return false
	}
	var stopping bool
	check(q.row(`SELECT EXISTS(SELECT FROM task_attempts a JOIN tasks t ON t.id=a.task_id
 WHERE t.ticket_id=$1 AND a.phase='stopping')`, tid).Scan(&stopping))
	return stopping
}

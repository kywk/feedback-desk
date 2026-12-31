package api

import (
	"strings"

	"airedale/internal/automation"
	"airedale/internal/intake"
)

func registerControl(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tasks", "listTasks", tasks)
	add("GET /api/v1/workspaces/{workspaceId}/tasks/{taskId}", "readTask", task)
	add("POST /api/v1/workspaces/{workspaceId}/tasks/{taskId}/cancel", "cancelTask", task)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/events", "listTicketEvents", ticketEvents)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/jobs", "listTicketJobs", ticketJobs)
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/receipts", "listTicketReceipts", ticketReceipts)
	add("POST /api/v1/workspaces/{workspaceId}/operations/{operationId}/reconcile", "reconcileOperation", reconcileOperation)
}

func (q *request) stopTasks(tid string) {
	for _, item := range collect[string](q, "SELECT i.id FROM work_items i JOIN dispatch_runs r ON r.work_item_id=i.id WHERE i.ticket_id=$1 AND r.released_at IS NULL ORDER BY i.id", tid) {
		q.releaseUnsent(item)
		q.stopDispatch(item)
	}
	check(automation.StopTicket(q.ctx, q.tx, q.org, q.ws, tid))
}

// Source visibility is part of the query, before pagination. A claim alone
// is not proof of execution. Never project holder credentials or lease tokens.
const taskRows = `WITH work AS NOT MATERIALIZED (
 SELECT k.*,a.id attempt_id,a.attempt,a.lease_until,a.started_at,a.execution_ref,a.receipt_id,
 a.stop_receipt_id,a.release_receipt_id,a.reconciliation_id,a.phase,
 CASE WHEN a.phase='released' THEN 'stopped'
 WHEN a.phase='not_sent' THEN 'failed'
 WHEN a.phase IN ('committed_unacked','completed') THEN 'completed'
 WHEN a.phase='stopping' THEN 'stopping'
 WHEN a.phase='sent_unknown' OR a.lease_until<=statement_timestamp()
 OR NOT ` + intake.CurrentTask + ` OR k.source_revision<>r.revision::text OR k.write_blocked OR t.write_blocked OR t.control<>'active' OR r.status IN ('closed','expired','resolved')
 OR (k.source_revision,k.input_revision,k.control_version,k.round,k.binding_version)
 <> (t.source_revision,t.input_revision,t.control_version,t.round,b.row_version) THEN 'reconciling'
 WHEN a.phase='running' THEN 'running' ELSE 'queued' END AS state
 FROM tasks k JOIN tickets t ON t.id=k.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 JOIN reports r ON r.id=s.report_id AND r.id=t.id AND r.deleted_at IS NULL
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 LEFT JOIN LATERAL (SELECT * FROM task_attempts WHERE task_id=k.id ORDER BY attempt DESC LIMIT 1) a ON true
) `

const taskSelect = taskRows + `SELECT jsonb_build_object('taskId',id,'ticketId',ticket_id,'round',round,
 'sourceRevision',source_revision,'inputRevision',input_revision,'controlVersion',control_version,
 'stage',stage,'target',target,'attempt',coalesce(attempt,1),'status',
 ` + taskStatus + `) FROM work WHERE `

const taskStatus = ` jsonb_build_object('state',state) || CASE state
 WHEN 'queued' THEN jsonb_build_object('dispatchedAt',dispatched_at)
 WHEN 'running' THEN jsonb_build_object('executionRef',execution_ref,'startedAt',started_at,'leaseId',attempt_id)
 WHEN 'stopped' THEN jsonb_build_object('blocked',true,'stopReceiptId',stop_receipt_id,'releaseReceiptId',release_receipt_id)
 WHEN 'completed' THEN jsonb_build_object('receiptId',receipt_id)
 WHEN 'failed' THEN jsonb_build_object('receiptId',reconciliation_id)
 ELSE jsonb_build_object('blocked',true) END`

func (q *request) controlCursor() string {
	c := q.query.Get("cursor")
	if c == "" {
		return ""
	}
	pos, proof, ok := strings.Cut(c, ".")
	require(ok && uuid7.MatchString(pos) && proof == q.controlBinding(pos), 400)
	return pos
}

func (q *request) controlBinding(pos string) string {
	return hash(q.ws, q.actor, q.kind, q.op, q.r.PathValue("ticketId"), q.query.Get("state"), q.query.Get("eventId"), q.query.Get("operationId"), pos)
}

func (q *request) controlPage(items []object, key string) {
	q.page(items, key)
	if pos, ok := q.output["nextCursor"].(string); ok {
		q.output["nextCursor"] = pos + "." + q.controlBinding(pos)
	} else if q.op == "listTasks" {
		delete(q.output, "nextCursor")
	}
}

func (q *request) engineer() {
	q.authorize("tickets:read")
	require(q.editor(), 403)
}

func tasks(q *request) {
	q.engineer()
	q.controlPage(collect[object](q, taskSelect+"($1='' OR id>nullif($1,'')::uuid) ORDER BY id LIMIT $2", q.controlCursor(), q.limit+1), "taskId")
}

func task(q *request) {
	cancel := q.op == "cancelTask"
	if cancel {
		fields(q.input, "reason", "")
		q.authorize("tickets:write")
		require(q.editor(), 403)
	} else {
		q.engineer()
	}
	taskID := q.r.PathValue("taskId")
	var tid string
	check(q.row("SELECT ticket_id FROM tasks WHERE id=$1", taskID).Scan(&tid))
	q.visible(tid)
	if cancel {
		q.status = 202
		current := q.readTicket(tid)
		if q.replay(tid + taskID) {
			return
		}
		require(current["control"] == "active" && current["sourceState"] != "closed", 409)
		var eligible bool
		check(q.row(`SELECT EXISTS(SELECT FROM tasks k JOIN tickets t ON t.id=k.ticket_id
 JOIN source_refs s ON s.id=t.source_ref_id JOIN source_bindings b ON b.id=s.binding_id
 WHERE k.id=$1 AND NOT k.write_blocked AND NOT t.write_blocked AND `+intake.CurrentTask+` AND
 (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)=
 (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version))`, taskID).Scan(&eligible))
		require(eligible, 409)
	}
	q.output = q.one(taskSelect+"id=$1", taskID)
	q.tag(q.output)
	if !cancel {
		return
	}
	q.precondition()
	state := q.output["status"].(object)["state"]
	require(state == "queued" || state == "running" || state == "reconciling", 409)
	// Changing the shared control version invalidates all sibling leases.
	check(q.row(`UPDATE tickets SET control='paused',write_blocked=true,control_version=control_version+1,
 progress='manual' WHERE id=$1 AND control='active' AND NOT write_blocked RETURNING id`, tid).Scan(nil))
	q.stopTasks(tid)
	q.ticketRecord(tid, taskID)
	q.output["state"] = "reconciling"
	if q.one(taskSelect+"id=$1", taskID)["status"].(object)["state"] == "stopping" {
		q.output["state"] = "stopping"
	}
	q.finish(false)
}

func reconcileOperation(q *request) {
	fields(q.input, "reason", "")
	// Only the original operator may reconcile a control receipt.
	q.authorize("tickets:write")
	require(q.editor(), 403)
	op := q.r.PathValue("operationId")
	var tid, action string
	check(q.row(`SELECT left(target_ref,36),action FROM operation_receipts
 WHERE operation_id=$1 AND actor_ref=$2 AND action IN ('cancelTask','controlTicket','acceptTicket','postMessage')`, op, q.actor).Scan(&tid, &action))
	q.visible(tid)
	if action == "postMessage" {
		require(q.external != nil, 404)
	} else {
		q.readTicket(tid)
	}
	q.status = 202
	if q.replay(tid + op) {
		return
	}
	readAuthorizedOperation(q)
	q.tag(q.output)
	q.precondition()
	if action == "postMessage" {
		q.reconcileExternalPost(op)
	} else {
		ids := collect[string](q, `SELECT a.id FROM task_attempts a JOIN tasks k ON k.id=a.task_id
 JOIN operation_receipts o ON o.operation_id=$2
 WHERE k.ticket_id=$1 AND k.control_version < (o.result->>'controlVersion')::bigint
 AND (o.action<>'cancelTask' OR k.id::text=o.result->>'resourceId')
 AND a.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked') ORDER BY k.id`, tid, op)
		for _, attempt := range ids {
			check(automation.Reconcile(q.ctx, q.tx, q.org, q.ws, attempt))
		}
	}
	// The original control receipt is immutable. Record this observation separately,
	// without scheduling an outbox delivery or issuing a new dispatch.
	readAuthorizedOperation(q)
	q.output = q.one(`UPDATE operation_receipts SET state='recorded',checked_at=clock_timestamp(),
 result=$1::jsonb || jsonb_build_object('checkedAt',statement_timestamp()) WHERE id=$2 RETURNING result`, q.output, q.receipt)
	q.etag = ""
}

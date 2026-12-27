package api

import (
	"slices"

	"airedale/internal/automation"
)

func isReview(action string) bool {
	return action == "approve" || action == "reject" || action == "request_changes"
}

func (q *request) humanReviewer() bool {
	return q.kind == "session" && slices.Contains(q.roles, "reviewer")
}

// Responsibility is internal metadata. Advancing the source revision here
// would invalidate a running task even though its input has not changed.
func (q *request) assignResponsibility(tid, action string, current object) {
	member := q.assignee(action, current)
	q.exec("UPDATE reports SET assignee_id=$2 WHERE id=$1", tid, member)
	if action == "handoff" {
		q.handoffNote(tid, member)
	}
	q.record(tid)
	q.finish(false)
}

func (q *request) handoffNote(tid string, member any) string {
	note := id()
	q.exec(`INSERT INTO handoff_notes(id,organization_id,workspace_id,report_id,author_id,assignee_id,body)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, note, q.org, q.ws, tid, q.member, member, q.input["body"])
	return note
}

// Workbench checks are advisory. The command validates the live ticket
// route and budget again under the dispatch locks.
func (q *request) offerDispatch(tid string) bool {
	if !q.dispatchReady(tid) {
		return false
	}
	_, analyze := q.queuePM()
	return analyze && q.queueBudgetAvailable()
}

// Only the PM's own handoff may be guided out of awaiting_human.
// Reporter help advances the source and control versions, even after a PM handoff.
// Check the durable evidence even for terminal attempts. A stop intent,
// an expired lease or receipts from another attempt cannot authorize dispatch.
func (q *request) dispatchReady(tid string) bool {
	var ready bool
	check(q.row(`SELECT r.revision::text=t.source_revision AND r.status IN ('open','in_progress','reopened')
 AND ((t.control='active' AND NOT t.write_blocked AND NOT r.takeover)
 OR (t.control IN ('paused','manual_takeover') AND t.write_blocked)
 OR (t.control='awaiting_human' AND t.write_blocked AND NOT r.takeover AND EXISTS (
 SELECT FROM pm_results p JOIN tasks k ON k.id=p.task_id JOIN task_attempts a ON a.id=p.attempt_id
 WHERE p.ticket_id=t.id AND k.ticket_id=t.id AND a.task_id=k.id AND p.decision='handoff'
 AND a.phase='completed' AND k.stage='pm' AND (k.round,k.input_revision,k.source_revision,k.control_version+1)
 =(t.round,t.input_revision,t.source_revision,t.control_version))))
 AND NOT EXISTS (
 SELECT FROM tasks k JOIN task_attempts a ON a.task_id=k.id
 LEFT JOIN operation_receipts c ON c.id=a.reconciliation_id AND c.target_ref=a.id::text
 AND c.action='reconcile' AND c.actor_ref='worker' AND c.checked_at IS NOT NULL AND c.state='recorded'
 AND c.result->>'proofRef' ~ '[^[:space:]]'
 LEFT JOIN operation_receipts s ON s.id=a.stop_receipt_id AND s.target_ref=c.target_ref
 AND s.action='stop' AND s.actor_ref='worker' AND s.checked_at IS NOT NULL AND s.state='recorded'
 AND s.external_ref=c.result->>'stopRef'
 LEFT JOIN operation_receipts l ON l.id=a.release_receipt_id AND l.target_ref=c.target_ref
 AND l.action='release' AND l.actor_ref='worker' AND l.checked_at IS NOT NULL AND l.state='recorded'
 AND l.external_ref=c.result->>'releaseRef'
 WHERE k.ticket_id=t.id AND (a.phase='completed'
 OR a.phase='not_sent' AND c.result->>'status'='not_sent'
 OR a.phase='released' AND c.result->>'status' IN ('failed','cancelled') AND s.id<>l.id AND s.external_ref<>l.external_ref) IS NOT TRUE)
 FROM reports r JOIN tickets t ON t.id=r.id WHERE t.id=$1`, tid).Scan(&ready))
	return ready
}

// The source and ticket are locked. Activation and enqueue are atomic:
// if live routing rejects this version the old fence stays in place.
func (q *request) prepareHumanDispatch(tid, action string, current object) {
	if action == "guide" {
		require(current["control"] == "active" || current["control"] == "awaiting_human", 409)
	} else {
		require(current["control"] == "manual_takeover" || current["control"] == "paused", 409)
	}
	require(q.dispatchReady(tid), 409)
	q.stopTasks(tid)
	payload := object{"action": action, "receiptId": q.receipt}
	if action == "guide" {
		payload["handoffId"] = q.handoffNote(tid, nil)
		payload["focus"] = automation.GuidanceFocus(q.input["body"].(string))
	}
	var rev int64
	check(q.row(`UPDATE reports SET revision=revision+1,latest_activity_at=clock_timestamp(),takeover=false
 WHERE id=$1 AND (NOT takeover OR $2='return_ai') RETURNING revision`, tid, action).Scan(&rev))
	q.exec(`UPDATE tickets SET control='active',write_blocked=false,control_version=control_version+1,
 progress='received', input_revision=CASE WHEN $2='guide' THEN 'i'||(substring(input_revision FROM 2)::numeric+1)::text ELSE input_revision END
 WHERE id=$1`, tid, action)
	q.event(tid, rev, "ticket.updated", nil, payload)
}

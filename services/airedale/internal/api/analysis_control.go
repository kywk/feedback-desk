package api

import (
	"airedale/internal/automation"
	"airedale/internal/intake"
	"airedale/internal/routing"
)

// Ticket-level analysis can only address the intake card, even when other
// cards on this ticket are running PM work at the same stage.
const intakePM = intake.FirstAgentItem + `
 AND (k.work_item_id,k.visit_id,k.item_input_revision,k.item_control_version)
 = (wi.id,wi.current_visit_id,wi.input_revision,wi.control_version)
 AND k.stage='pm' AND k.subtask_key='pm' `

// The caller holds the source and ticket locks and has checked the engineer,
// operation key and current ticket ETag. Reconciliation never dispatches.
func (q *request) analysisControl(tid, action string, current object) {
	state := "accepted"
	resource := tid
	switch action {
	case "cancel", "pause":
		require(current["control"] == "active", 409)
		q.exec(`UPDATE tickets SET control='paused',write_blocked=true,control_version=control_version+1,progress='manual' WHERE id=$1`, tid)
		// Keep a plan-level fence even before the worker creates its first intent.
		q.exec(`INSERT INTO repair_stops(organization_id,workspace_id,ticket_id,plan_id)
 SELECT p.organization_id,p.workspace_id,p.ticket_id,p.id FROM repair_plans p
 WHERE p.ticket_id=$1 ORDER BY p.created_at DESC,p.id DESC LIMIT 1 ON CONFLICT DO NOTHING`, tid)
		q.stopTasks(tid)
		if action == "cancel" {
			state = "reconciling"
		}
		if q.hasPendingAttempt(tid) {
			state = "stopping"
		}
	case "reconcile":
		var matches bool
		check(q.row(`SELECT r.revision::text=t.source_revision FROM reports r JOIN tickets t ON r.id=t.id WHERE t.id=$1`, tid).Scan(&matches))
		require(matches, 409)
		attempts := collect[string](q, `SELECT a.id FROM task_attempts a JOIN tasks k ON k.id=a.task_id
 WHERE k.ticket_id=$1 AND a.phase IN ('claimed','running','sent_unknown','stopping','committed_unacked') ORDER BY k.id`, tid)
		for _, attempt := range attempts {
			check(automation.Reconcile(q.ctx, q.tx, q.org, q.ws, attempt))
		}
		if q.hasPendingAttempt(tid) {
			state = "reconciling"
		}
	case "classify":
		// Preserve the original report and the PM suggestion. Store an explicit
		// override even when both values happen to match the previous suggestion.
		var rev int64
		check(q.row(`UPDATE reports SET revision=revision+1,latest_activity_at=clock_timestamp() WHERE id=$1 RETURNING revision`, tid).Scan(&rev))
		q.stopTasks(tid)
		q.exec(`UPDATE tickets SET severity=$2,control_version=control_version+1,
 progress=CASE WHEN progress IN ('received','analysis','waiting_review') THEN 'manual' ELSE progress END WHERE id=$1`, tid, q.input["severity"])
		q.event(tid, rev, "ticket.updated", nil, q.input)
	case "analyze", "retry", "guide", "return_ai":
		if action == "guide" || action == "return_ai" {
			q.prepareHumanDispatch(tid, action, current)
		} else {
			require(current["control"] == "active" && !q.hasPendingAttempt(tid), 409)
		}
		var pinned string
		if action == "retry" {
			pinned = q.prepareRetry(tid)
		} else if action == "analyze" {
			var prior bool
			check(q.row(`SELECT EXISTS(SELECT FROM tasks k JOIN tickets t ON k.ticket_id=t.id `+intakePM+`
 WHERE t.id=$1 AND (k.round,k.input_revision)=(t.round,t.input_revision))`, tid).Scan(&prior))
			require(!prior, 409)
		}
		choices, err := routing.Choices(q.ctx, q.tx, tid)
		check(err)
		available := false
		for _, option := range choices {
			if pinned == "" || option.DefinitionID == pinned {
				available = true
				break
			}
		}
		require(available, 409)
		q.enqueuePM(tid)
		check(q.row(`SELECT coalesce((SELECT k.id::text FROM tasks k JOIN tickets t ON t.id=k.ticket_id
 `+intakePM+` WHERE t.id=$1 AND NOT k.write_blocked
 AND (k.round,k.input_revision,k.source_revision,k.control_version)=(t.round,t.input_revision,t.source_revision,t.control_version)
),'')`, tid).Scan(&resource))
		require(resource != "", 409)
		q.exec("UPDATE tickets SET progress='received' WHERE id=$1", tid)
	}
	q.ticketRecord(tid, resource)
	q.output["state"] = state
	q.finish(false)
}

func (q *request) hasPendingAttempt(tid string) bool {
	var pending bool
	check(q.row(`SELECT EXISTS(SELECT FROM task_attempts a JOIN tasks k ON k.id=a.task_id
 WHERE k.ticket_id=$1 AND a.phase NOT IN ('released','not_sent','completed'))`, tid).Scan(&pending))
	return pending
}

// A verified non-delivery stays on the original task, preserving its attempt
// count and fallback limits. A released execution needs two distinct receipts
// and a new control version. Neither case can unlock a paused ticket.
func (q *request) prepareRetry(tid string) string {
	var phase, task, definition string
	var version int64
	check(q.row(`SELECT a.phase,k.id,c.definition_id,c.policy_version
 FROM tasks k JOIN tickets t ON t.id=k.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 JOIN source_bindings b ON b.id=s.binding_id JOIN task_attempts a ON a.task_id=k.id
 JOIN operation_receipts o ON o.id=a.reconciliation_id AND o.target_ref=a.id::text
 JOIN agent_charges c ON c.attempt_id=a.id
 JOIN analysis_policies p ON p.workspace_id=t.workspace_id AND p.revision=c.analysis_version
 JOIN agent_rules ar ON ar.role='pm' AND ar.phase='pm' AND ar.active_version=c.policy_version
 JOIN agent_budgets ab ON ab.revision=c.budget_version
 JOIN agent_definitions d ON d.id=c.definition_id JOIN providers v ON v.id=d.provider_id AND v.row_version=c.provider_revision
 `+intakePM+` WHERE t.id=$1 AND o.operation_id=$2 AND o.actor_ref='worker' AND o.action='reconcile' AND o.state='recorded' AND o.checked_at IS NOT NULL
 AND k.stage='pm' AND k.target='pm:'||t.control_version||':'||p.revision AND a.holder_ref='pm-worker'
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 =(t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 AND ((a.phase='not_sent' AND c.state='released' AND NOT k.write_blocked)
 OR (a.phase='released' AND c.state='settled' AND a.stop_receipt_id<>a.release_receipt_id))
 AND NOT EXISTS(SELECT FROM task_attempts newer WHERE newer.task_id=k.id AND newer.attempt>a.attempt)
 AND (SELECT count(*) FROM tasks x JOIN task_attempts y ON y.task_id=x.id
 WHERE x.work_item_id=k.work_item_id AND x.input_revision=t.input_revision AND x.stage='pm')<(p.policy->>'maxAttempts')::bigint
 AND clock_timestamp()<k.dispatched_at+make_interval(mins=>(p.policy->>'minutes')::int)
 FOR UPDATE OF k,a`, tid, q.input["operationId"]).Scan(&phase, &task, &definition, &version))
	if phase == "released" {
		q.exec("UPDATE tasks SET write_blocked=true WHERE id=$1", task)
		q.exec("UPDATE tickets SET control_version=control_version+1 WHERE id=$1", tid)
		q.exec(`INSERT INTO agent_choices(organization_id,workspace_id,ticket_id,role,phase,definition_id,policy_version,input_revision,control_version,source_revision)
 SELECT organization_id,workspace_id,id,'pm','pm',$2,$3,input_revision,control_version,source_revision FROM tickets WHERE id=$1
 ON CONFLICT(organization_id,workspace_id,ticket_id,role,phase) DO UPDATE SET definition_id=excluded.definition_id,
 policy_version=excluded.policy_version,input_revision=excluded.input_revision,control_version=excluded.control_version,source_revision=excluded.source_revision`, tid, definition, version)
		return definition
	}
	return ""
}

package api

import (
	"slices"
	"strings"
	"unicode/utf8"

	"airedale/internal/automation"
	"airedale/internal/intake"
)

// Only explicitly seeded synthetic PM work is eligible. Never project a
// report body or grant a tool before dispatch and export policy exist.
const eligibleClaim = ` FROM tasks k JOIN tickets t ON t.id=k.ticket_id
 JOIN source_refs s ON s.id=t.source_ref_id JOIN source_bindings b ON b.id=s.binding_id
 JOIN reports r ON r.id=s.report_id
 JOIN agent_definitions d ON d.id::text=k.target
 JOIN agent_instances i ON i.definition_id=d.id
 WHERE i.id=$1 AND ` + intake.CurrentTask + ` AND d.role='pm' AND k.stage='synthetic_pm'
 AND NOT k.write_blocked AND NOT t.write_blocked AND t.control='active'
 AND b.enabled AND b.kind='native' AND r.deleted_at IS NULL
 AND r.status IN ('open','in_progress','reopened') AND t.source_revision=r.revision::text
 AND (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 = (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)
 AND NOT EXISTS (SELECT FROM task_attempts WHERE task_id=k.id AND phase NOT IN ('released','not_sent'))
 AND i.concurrency > (SELECT count(*) FROM task_attempts WHERE holder_ref=i.id::text
 AND phase NOT IN ('released','not_sent','completed'))`

func (q *request) claimList(holder, cursor string) object {
	ids := collect[string](q, "SELECT k.id::text"+eligibleClaim+" AND k.id>coalesce(nullif($2,'')::uuid,'00000000-0000-0000-0000-000000000000'::uuid) ORDER BY k.id LIMIT 51", holder, cursor)
	next := ""
	if len(ids) > 50 {
		next = ids[49]
		ids = ids[:50]
	}
	return object{"taskIds": ids, "cursor": next}
}

func (q *request) takeClaim(holder string, a object) object {
	task := a["taskId"].(string)
	var ticket, revision, instruction string
	check(q.row("SELECT k.ticket_id,k.input_revision,d.instruction_revision::text"+eligibleClaim+" AND k.id=$2", holder, task).Scan(&ticket, &revision, &instruction))
	q.op, q.key, q.input = "task_claim", a["operationKey"].(string), a
	// A claim may already be executing. Never return the payload a second time.
	require(!q.replay(task), 409)
	l, err := automation.Claim(q.ctx, q.tx, q.org, q.ws, task, holder)
	checkLease(err)
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", object{"attemptId": l.AttemptID, "ticketId": ticket}, q.receipt)
	input := object{"schema_version": "1.0", "role": "pm", "task_ref": task, "attempt_ref": l.AttemptID,
		"ticket_ref": ticket, "input_revision": revision, "instruction_revision": instruction, "policy_revision": "synthetic_pm",
		"summary": "合成 PM 租約測試", "evidence_refs": []string{}}
	return object{"attemptId": l.AttemptID, "leaseToken": l.Token, "expiresAt": l.Until, "deadline": q.claimDeadline(l),
		"tools": []string{}, "instructionId": instruction, "input": input}
}

func (q *request) submitClaim(l automation.Lease, a object) object {
	var task, revision, instruction string
	check(q.row(`SELECT k.id,k.input_revision,d.instruction_revision::text FROM task_attempts x
 JOIN tasks k ON k.id=x.task_id JOIN agent_definitions d ON d.id::text=k.target
 JOIN agent_instances i ON i.definition_id=d.id
 WHERE x.id=$1 AND x.holder_ref=$2 AND x.lease_token=$3 AND i.id::text=x.holder_ref
 AND k.stage='synthetic_pm' AND d.role='pm'`, l.AttemptID, l.Holder, l.Token).Scan(&task, &revision, &instruction))
	result := a["result"].(object)
	validatePMResult(result, task, l.AttemptID, revision, instruction)
	q.op, q.key, q.input = "result", a["operationKey"].(string), a
	if q.replay(l.AttemptID) {
		return object{"receiptId": q.output["receiptId"], "state": "validating"}
	}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", object{"receiptId": q.receipt, "result": result}, q.receipt)
	checkLease(automation.Commit(q.ctx, q.tx, q.org, q.ws, l, q.receipt))
	q.claimDeadline(l) // roll back even if the deadline passed while acquiring worker locks
	return object{"receiptId": q.receipt, "state": "validating"}
}

func validatePMResult(r object, task, attempt, revision, instruction string) {
	require(r["schema_version"] == "1.0" && r["role"] == "pm" && r["policy_revision"] == "synthetic_pm" &&
		r["task_ref"] == task && r["attempt_ref"] == attempt && r["input_revision"] == revision && r["instruction_revision"] == instruction, 422)
	classification, _ := r["classification"].(string)
	action, _ := r["next_action"].(string)
	require(slices.Contains(strings.Fields("explanation needs_information bug change_request environment data duplicate unclassified"), classification), 422)
	require(slices.Contains([]string{"ask", "reply", "technical_analysis", "handoff"}, action), 422)
	questions, ok := r["questions"].([]string)
	require(ok && (len(questions) > 0) == (action == "ask") && (action != "reply" || r["reply_draft"] != nil), 422)
	require(r["summary"] != nil && r["evidence_refs"] != nil, 422)
	valid := func(s string) bool { return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 2048 }
	for k, v := range r {
		switch k {
		case "questions", "evidence_refs", "steps", "missing", "suggested_repositories":
			items, ok := v.([]string)
			require(ok, 422)
			seen := map[string]bool{}
			for _, s := range items {
				require(valid(s) && !seen[s], 422)
				seen[s] = true
			}
		case "schema_version", "role", "policy_revision", "task_ref", "attempt_ref", "input_revision", "instruction_revision", "classification", "next_action", "summary", "reply_draft", "title", "expected", "actual", "impact", "urgency":
			s, ok := v.(string)
			require(ok && valid(s), 422)
		default:
			require(false, 422)
		}
	}
}

package api

import "slices"

func readOperationFollowUp(q *request) {
	threadMember(q)
	operation := q.r.PathValue("operationId")
	var action, target, item, input string
	// Use the recorded input. A later visit of this item cannot establish
	// acceptance of the original operation.
	check(q.row(`SELECT o.action,o.target_ref,
 coalesce(m.work_item_id::text,e.payload#>>'{current,workItemId}',o.result#>>'{item,current,workItemId}',''),
 coalesce(m.input_revision,e.payload#>>'{current,inputRevision}',o.result#>>'{item,current,inputRevision}',''),
 jsonb_build_object('receiptId',o.id,'routeState','recorded','updatedAt',o.updated_at)
 FROM operation_receipts o
 LEFT JOIN thread_entries m ON m.receipt_id=o.id
 LEFT JOIN outbox_events e ON e.receipt_id=o.id AND e.id::text=o.result#>>'{receipt,eventId}'
 WHERE o.operation_id=$1 AND o.actor_ref=$2 AND o.state='recorded'`, operation, q.actor).Scan(&action, &target, &item, &input, &q.output))
	require(uuid7.MatchString(item) && sdlcRevision.MatchString(input), 404)
	switch action {
	case "postThreadMessage":
		require(target == item, 404)
		loadThread(q, item)
	case "actOnWorkItemV2", "actOnWorkItem":
		require(target == item && q.editor(), 404)
		t := q.scopedItemTicket(item)
		v := q.projectItem(t, item, false)
		require(v["assignee"] == nil || v["assignee"] == q.user, 404)
	case "voteDecisionV2", "voteDecision":
		_, v, _, view := q.loadDecision(target)
		approval, _ := view["approval"].(object)
		eligible, _ := approval["eligibleIds"].([]string)
		require(v["current"].(object)["workItemId"] == item && slices.Contains(eligible, q.user), 404)
	default:
		require(false, 404)
	}
	q.output["inputRevision"] = input
	if action != "postThreadMessage" {
		dispatchFollowUp(q, item, operation, input, q.output)
	}
	q.tag(q.actor, q.output)
}

package api

import (
	"maps"
	"slices"
)

func registerActionsV2(add routes) {
	add("POST /api/v2/workspaces/{workspaceId}/operation-receipt-lookup", "lookupOperationReceipt", lookupOperationReceipt)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/actions", "actOnWorkItemV2", actOnWorkItemV2)
	add("POST /api/v2/workspaces/{workspaceId}/decisions/{id}/votes", "voteDecisionV2", voteDecisionV2)
}

// Keep the complete intent in q.input for beginReceipt, including optional
// projection flags. Only the shared v1 validators see the narrower object.
func actionInput(q *request) object {
	if q.op != "actOnWorkItemV2" && q.op != "voteDecisionV2" {
		return q.input
	}
	m := maps.Clone(q.input)
	if raw, ok := m["includeThread"]; ok {
		_, valid := raw.(bool)
		require(valid, 400)
		delete(m, "includeThread")
	}
	if raw, ok := m["feedbackRefs"]; ok {
		if q.op == "actOnWorkItemV2" {
			workflowEnum(m, "action", "submit answer choose supplement request_evidence")
		}
		refs := workflowList(raw)
		require(len(refs) > 0, 400)
		seen := map[string]bool{}
		for _, raw := range refs {
			ref := workflowObject(raw)
			require(len(ref) == 4, 400)
			key := sdlcID(ref, "annotationId")
			require(!seen[key], 400)
			seen[key] = true
			sdlcID(ref, "artifactId")
			sdlcPositive(ref, "revision")
			sdlcPositive(ref, "artifactRevision")
		}
		delete(m, "feedbackRefs")
	}
	if q.op == "voteDecisionV2" {
		b := workflowObject(m["expected"])
		for _, k := range []string{"results", "repositoryBases"} {
			a := workflowList(b[k])
			rows := make([]object, len(a))
			for i, v := range a {
				rows[i] = workflowObject(v)
			}
			b[k] = rows
		}
	} else {
		for _, part := range []object{m, objectPart(m, "help"), objectPart(m, "result")} {
			for _, k := range []string{"options", "waitingItemIds", "evidenceIds"} {
				if raw, ok := part[k]; ok {
					part[k] = workflowStrings(raw, k != "options")
				}
			}
		}
		if m["evidenceIds"] != nil {
			q.input["evidenceIds"] = m["evidenceIds"]
		}
	}
	return m
}

func objectPart(m object, key string) object {
	v, _ := m[key].(object)
	return v
}

func actOnWorkItemV2(q *request) {
	actOnWorkItem(q)
	finishActionV2(q, q.r.PathValue("id"))
}

func voteDecisionV2(q *request) {
	voteDecision(q)
	current := q.input["expected"].(object)["current"].(object)
	finishActionV2(q, current["workItemId"].(string))
}

// Freeze against the source visit before the action can move the card.
// The dispatch binding below uses the resulting visit, even on a return.
func freezeActionFeedback(q *request, item string) {
	if refs, ok := q.input["feedbackRefs"].([]any); ok {
		require(uuid7.MatchString(freezeFeedback(q, item, refs)), 409)
	}
}

func finishActionV2(q *request, item string) {
	operation := q.output["receipt"].(object)["operationId"].(string)
	fresh := operation == q.receipt
	refs := asList(q.input["feedbackRefs"])
	var head threadHead
	if q.input["includeThread"] == true || !fresh && len(refs) > 0 {
		head = loadThread(q, item)
		q.etag = ""
	}
	if q.input["includeThread"] == true {
		q.output["thread"] = head.page(q, "")
	}
	var feedback any
	if len(refs) > 0 {
		set := q.one(`SELECT jsonb_build_object('feedbackSetId',id,'operationId',operation_id,
 'visitId',visit_id,'inputRevision',input_revision,'feedbackRefs',feedback_refs)
 FROM review_feedback_sets WHERE work_item_id=$1 AND operation_id=$2`, item, operation)
		// Replays must never disclose withdrawn or inaccessible annotations.
		if fresh || set["visitId"] == head.visit && set["inputRevision"] == head.input && threadRefsVisible(q, head, refs) {
			q.output["feedbackSet"] = set
		}
		feedback = set["feedbackSetId"]
	}
	if fresh {
		q.exec(`INSERT INTO action_dispatch_inputs(organization_id,workspace_id,work_item_id,visit_id,input_revision,control_version,operation_id,feedback_set_id)
 SELECT organization_id,workspace_id,id,current_visit_id,input_revision,control_version,$2,$3 FROM work_items WHERE id=$1`, item, operation, feedback)
	}
}

func dispatchInput(q *request, item string) (operation, feedback string) {
	check(q.row(`SELECT coalesce(x.operation_id::text,''),coalesce(x.feedback_set_id::text,'')
 FROM work_items w LEFT JOIN LATERAL (
 SELECT a.operation_id,a.feedback_set_id FROM action_dispatch_inputs a
 WHERE a.organization_id=w.organization_id AND a.workspace_id=w.workspace_id
 AND a.work_item_id=w.id AND a.visit_id=w.current_visit_id
 AND a.input_revision=w.input_revision AND a.control_version=w.control_version
 ORDER BY a.sequence DESC LIMIT 1) x ON true WHERE w.id=$1`, item).Scan(&operation, &feedback))
	return
}

func dispatchFeedback(q *request, workItemID string) string {
	_, feedback := dispatchInput(q, workItemID)
	return feedback
}

func dispatchOperationID(q *request, workItemID string) string {
	operation, _ := dispatchInput(q, workItemID)
	return operation
}

// Workspace rotation does not renew the original authentication time.
func requireRecentVote(q *request) {
	var recent bool
	check(q.row(`SELECT coalesce(root.desktop_authenticated_at,root.created_at)>clock_timestamp()-interval '15 minutes'
 FROM credentials c JOIN credentials root ON root.id=coalesce(c.device_session_id,c.id)
 WHERE c.id=$1 AND c.user_id=$2 AND c.kind='session' AND root.user_id=c.user_id
 AND root.kind='session' AND root.device_session_id IS NULL AND root.expires_at=c.expires_at`, q.session, q.user).Scan(&recent))
	require(recent, 403)
}

func lookupOperationReceipt(q *request) {
	require(len(q.query) == 0 && len(q.input) == 3 && len(q.r.Header.Values("Idempotency-Key")) == 0 && len(q.r.Header.Values("If-Match")) == 0, 400)
	q.authenticate()
	q.enter()
	q.actor = q.member
	op := workflowEnum(q.input, "operation", `actOnWorkItemV2 voteDecisionV2 reconcileOperationV2 decideDeliveryV2
 postMessageV2 editMessageV2 withdrawMessageV2 acceptTicketV2 supplementTicketV2 postThreadMessage
 createAnnotation importAnnotations updateAnnotation withdrawAnnotation actOnAnnotation replaceReviewProgress`)
	action := businessOperation(op)
	target := sdlcID(q.input, "targetId")
	key := sdlcString(q.input, "idempotencyKey")
	require(operationKey.MatchString(key), 400)

	// Resolve composite paths only within the actor's workspace. Different
	// artifact versions can share the last resource ID and original key.
	targets := []string{target}
	switch action {
	case "editMessage", "withdrawMessage", "reconcileOperation":
		targets = collect[string](q, `SELECT DISTINCT target_ref FROM operation_receipts
 WHERE actor_ref=$1 AND action=$2 AND length(target_ref)=72 AND right(target_ref,36)=$3`, q.actor, action, target)
	case "createAnnotation", "importAnnotations", "replaceReviewProgress":
		targets = collect[string](q, `SELECT DISTINCT target_ref FROM operation_receipts
 WHERE actor_ref=$1 AND action=$2 AND split_part(target_ref,'/',2)=$3`, q.actor, action, target)
	case "updateAnnotation", "withdrawAnnotation", "actOnAnnotation":
		targets = collect[string](q, `SELECT DISTINCT target_ref FROM operation_receipts
 WHERE actor_ref=$1 AND action=$2 AND split_part(target_ref,'/',4)=$3`, q.actor, action, target)
	}
	keys := make([]string, len(targets))
	for i, path := range targets {
		keys[i] = hash(action, path, key)
	}
	rows := collect[object](q, `SELECT jsonb_build_object('operationId',o.operation_id,'receiptId',o.id,
 'target',o.target_ref,'state',o.state)
 FROM operation_receipts o JOIN unnest($3::text[], $4::text[]) AS intent(path, key_digest)
 ON o.target_ref=intent.path AND o.operation_key=intent.key_digest
 WHERE o.actor_ref=$1 AND o.action=$2 LIMIT 2`, q.actor, action, targets, keys)
	require(len(rows) == 1, 404)
	match := rows[0]
	path := match["target"].(string)
	delete(match, "target")
	q.r.SetPathValue("operationId", match["operationId"].(string))
	if _, ok := authorizeDukeReceipt(q, action, path); !ok {
		q.op = "readOperation"
		readAuthorizedOperation(q)
		match["state"] = q.output["state"]
	}
	q.output = match
	q.etag = ""
}

// Both lookup by intent and read by operation ID must fence access against
// current roles and source visibility, without replaying any stored payload.
func authorizeDukeReceipt(q *request, action, path string) (string, bool) {
	switch action {
	case "actOnWorkItemV2", "claimWorkItemV2", "confirmAgentAcceptanceV2":
		q.output = object{"resourceId": path}
		q.itemReceipt(action, path)
	case "voteDecisionV2":
		_, _, _, view := q.loadDecision(path)
		a, _ := view["approval"].(object)
		eligible, _ := a["eligibleIds"].([]string)
		require(slices.Contains(eligible, q.user), 404)
	case "postThreadMessage":
		require(q.team() && (q.editor() || q.humanReviewer()), 404)
		loadThread(q, path)
	case "createAnnotation", "importAnnotations", "replaceReviewProgress", "updateAnnotation", "withdrawAnnotation", "actOnAnnotation":
		path = reviewReceipt(q, action, path)
	case "reportRunEventV2":
		require(q.editor(), 404)
		x := q.loadRun(path, q.dispatchCatalogView())
		require(x.adapter(q), 404)
	default:
		return "", false
	}
	return path, true
}

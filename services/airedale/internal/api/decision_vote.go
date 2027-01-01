package api

import (
	"slices"
	"time"
)

func (q *request) loadDecision(key string) (itemTicket, object, object, object) {
	require(q.kind == "session" && (q.editor() || q.humanReviewer()), 403)
	var item string
	check(q.row("SELECT work_item_id FROM decisions WHERE id=$1", key).Scan(&item))
	t := q.scopedItemTicket(item)
	v := q.projectItem(t, item, false)
	d := q.one(decisionSelect+"id=$1", key)
	view := q.decisionView(t, v, d)
	q.tag(q.actor, view)
	return t, v, d, view
}

func readDecision(q *request) {
	q.authorize("tickets:read")
	_, _, _, q.output = q.loadDecision(q.r.PathValue("id"))
}

func validateRef(ref object) {
	require(len(ref) == 3, 400)
	sdlcID(ref, "decisionId")
	sdlcPositive(ref, "revision")
	sdlcPositive(ref, "round")
}

func validateVote(m object) string {
	require(len(m) == 3, 400)
	deliveryText(m, "reason")
	vote := sdlcString(m, "vote")
	choices([]string{vote}, "approve reject return request_evidence")
	b, _ := m["expected"].(object)
	require(len(b) == 7, 400)
	validateTicketVersion(b)
	validateExpected(object{"expected": b["current"]})
	ref, _ := b["decision"].(object)
	validateRef(ref)
	sdlcID(b, "policyVersionId")
	deliveryText(b, "scope")
	versions, ok := b["results"].([]object)
	require(ok, 400)
	for _, version := range versions {
		deliveryVersion(version)
	}
	bases, ok := b["repositoryBases"].([]object)
	require(ok, 400)
	for _, base := range bases {
		require(len(base) == 2, 400)
		sdlcID(base, "repositoryId")
		deliveryText(base, "baseRevision")
	}
	return vote
}

func voteDecision(q *request) {
	q.authorize("tickets:read")
	key := q.r.PathValue("id")
	t, v, d, view := q.loadDecision(key)
	if q.op == "voteDecisionV2" {
		requireRecentVote(q)
	}
	vote := validateVote(actionInput(q))
	require(q.match != "", 428)
	a, ok := view["approval"].(object)
	require(ok, 409)
	rule := view["policy"].(object)["approval"].(object)
	require(q.user != d["proposer"] || rule["prohibitSelfApproval"] != true, 403)
	require(slices.Contains(a["eligibleIds"].([]string), q.user), 403)
	if q.replay(key) {
		q.output = object{"receipt": q.output["receipt"], "decision": view}
		return
	}
	q.precondition()
	require(hash(q.input["expected"]) == hash(view["binding"]) && view["summary"].(object)["state"] != "invalidated", 412)
	require(slices.Contains(view["allowedActions"].([]string), vote), 409)
	item := v["current"].(object)["workItemId"].(string)
	freezeActionFeedback(q, item)
	q.exec(`INSERT INTO decision_votes(organization_id,workspace_id,decision_id,revision,voter_id,vote,reason,receipt_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, q.org, q.ws, key, d["revision"], q.member, vote, q.input["reason"], q.receipt)
	state := "pending"
	switch vote {
	case "approve":
		tally, valid := q.approvalStatus(item, d)
		require(valid, 412)
		if tally["remaining"] == 0 && tally["independentReviewPending"] == false {
			state = "approved"
		}
	case "reject":
		state = "rejected"
	case "return":
		state = "returned"
	}
	q.changeDecision(d, state, vote, q.input["reason"], nil)
	if state != "pending" {
		detail := q.itemHistory(item)
		recordDecision(detail, v["current"].(object), vote, q.input["reason"].(string))
		decisions := asList(detail["decisions"])
		last := decisions[len(decisions)-1].(object)
		last["decision"] = decisionRef(d)
		last["version"] = asList(d["binding"].(object)["results"])[0]
		if state == "approved" {
			if len(q.activeDecisions(item)) == 0 {
				q.exec("UPDATE work_items SET state='human_running',waiting_reason=NULL WHERE id=$1", item)
			}
		} else {
			q.retireDecision(item)
			node := d["binding"].(object)["scope"].(string)
			q.invalidateReferences(t, item, returnSeeds(detail, node))
			q.fenceDependants(item)
			q.moveStage(t, item, t.flow.Node(node))
		}
		q.saveDetail(item, detail)
	}
	updated := q.one(decisionSelect+"id=$1", key)
	view = q.decisionView(t, v, updated)
	event := id()
	receipt := object{"operationId": q.receipt, "receiptId": q.receipt, "eventId": event, "state": "recorded"}
	payload := object{"schemaVersion": "1.0", "eventId": event, "organizationId": q.org, "workspaceId": q.ws, "occurredAt": time.Now().UTC(), "operationId": q.receipt, "receiptId": q.receipt, "kind": "decision.voted", "ticket": t.version, "current": v["current"], "decision": decisionRef(updated), "vote": vote}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", object{"resourceId": key, "receipt": receipt}, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$5,'decision.voted',$6,now(),0,0)`, event, q.org, q.ws, q.receipt, event, payload)
	q.output = object{"decision": view, "receipt": receipt}
}

// A card history entry is for display only. Recompute the authorization
// from the original binding and immutable ballots for every consumer.
func (q *request) released(t itemTicket, r object) bool {
	if r["valid"] != true {
		return false
	}
	current := r["current"].(object)
	if !requiresApproval(t.flow.Node(current["visit"].(object)["nodeId"].(string))) {
		return false
	}
	item := current["workItemId"].(string)
	var decisions []object
	if q.board != nil {
		for _, d := range q.board.approved[item] {
			refs := asList(d["binding"].(object)["results"])
			if d["visit"] == current["visit"].(object)["visitId"] && len(refs) > 0 && hash(refs[0]) == hash(r["version"]) {
				decisions = append(decisions, d)
			}
		}
	} else {
		decisions = collect[object](q, decisionSelect+`work_item_id=$1 AND visit_id=$2 AND state='approved' AND snapshot#>'{binding,results,0}'=$3::jsonb
`+liveApproval, item, current["visit"].(object)["visitId"], r["version"])
	}
	for _, d := range decisions {
		b := d["binding"].(object)
		stage := t.flow.Node(b["scope"].(string))
		if hash(b["ticket"], d["policy"]) != hash(t.version, stage.Processor.DecisionPolicy) || !q.eligibleStage(stage) {
			continue
		}
		bases, ok := q.bases(item)
		if !ok || hash(bases) != hash(b["repositoryBases"]) {
			continue
		}
		a, live := q.approvalStatus(item, d)
		result, missing := q.decisionResult(t, item, d)
		if live && result != nil && len(missing) == 0 && a["remaining"] == 0 && a["independentReviewPending"] == false && len(q.visibleEvidence(t, result["evidenceIds"])) == len(asList(result["evidenceIds"])) {
			return true
		}
	}
	return false
}

const liveApproval = ` AND EXISTS (SELECT FROM work_items i WHERE i.id=decisions.work_item_id AND NOT i.write_blocked
 AND i.input_revision=snapshot#>>'{binding,current,inputRevision}'
 AND (i.current_visit_id<>decisions.visit_id OR i.state='completed' OR i.control_version::text=snapshot#>>'{binding,current,controlVersion}'))`

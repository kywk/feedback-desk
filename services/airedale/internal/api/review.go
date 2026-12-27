package api

import (
	"slices"
	"strconv"

	"airedale/internal/review"
)

func (q *request) pendingReview(tid string) object {
	if !q.humanReviewer() {
		return nil
	}
	p, approve, err := review.Pending(q.ctx, q.tx, tid)
	check(err)
	if p.ID == "" {
		return nil
	}
	actions := []string{"reject", "request_changes"}
	if approve {
		actions = append(actions, "approve")
	}
	refs := p.Evidence.Refs
	if p.IndependentReview {
		refs = append(refs, p.Evidence.IndependentRef)
	}
	return object{"planId": p.ID, "planRevision": p.Revision, "inputRevision": p.InputRevision,
		"policyRevision": strconv.FormatInt(p.PolicyVersion, 10), "bases": p.Bases, "risk": p.Risk,
		"summary": p.Scope, "evidence": refs, "impact": p.Evidence.Impact, "actions": actions}
}

// controlTicket holds the workspace, binding, report and ticket locks and
// checked the actor-specific ETag covering the full pending review.
func (q *request) reviewControl(tid, action string, current object) {
	require(q.humanReviewer(), 403)
	require(current["control"] == "active", 409)
	planID := q.input["planId"].(string)
	require(uuid7.MatchString(planID), 400)
	bases := []review.Base{}
	for _, b := range q.input["bases"].([]object) {
		fields(b, "repositoryId revision", "")
		bases = append(bases, review.Base{RepositoryID: b["repositoryId"].(string), Revision: b["revision"].(string)})
	}
	require(review.ValidBases(bases), 400)
	detail, ok := current["review"].(object)
	require(ok, 409)
	for _, k := range []string{"planId", "planRevision", "inputRevision", "policyRevision"} {
		require(detail[k] == q.input[k], 409)
	}
	require(slices.Equal(detail["bases"].([]review.Base), bases), 409)
	require(slices.Contains(detail["actions"].([]string), action), 409)
	state := map[string]string{"approve": "approved", "reject": "rejected", "request_changes": "changes_requested"}[action]
	result, err := q.tx.Exec(q.ctx, `UPDATE repair_plans p SET state=$3,reviewer_id=$4,reason=$5,receipt_id=$6,decided_at=clock_timestamp()
 WHERE ticket_id=$1 AND id=$2 AND state='pending' AND `+review.UnclaimedSQL, tid, planID, state, q.member, q.input["reason"], q.receipt)
	check(err)
	require(result.RowsAffected() == 1, 409)
	q.exec("UPDATE tickets SET progress='manual' WHERE id=$1 AND progress='waiting_review'", tid)
	q.ticketRecord(tid, planID)
	q.finish(false)
}

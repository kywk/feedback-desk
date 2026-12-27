package api

import (
	"airedale/internal/sourcesync"
	"airedale/internal/tracker"
)

func (e *externalTicket) canTakeover() bool {
	return !e.issue.Closed && e.row["saved"] == e.issue.Revision &&
		e.row["control"] == "active" && e.row["blocked"] == false
}

// Both operations leave the original issue under source control. Reconcile
// only clears a source pause, never a manual takeover.
func (q *request) reconcileExternalTicket(tid string) {
	action := q.input["action"]
	require(q.op == "controlTicket" && (action == "reconcile" || action == "takeover") && q.editor(), 403)
	fields(q.input, "action", "")
	q.status = 202
	if q.replay(tid) {
		return
	}
	q.precondition()
	e := q.external
	var stopping bool
	if action == "takeover" {
		require(e.canTakeover(), 409)
		stopping = q.confirmationControl(tid, "takeover", "manual")
		// Replay returns above. The receipt identifies this local action even
		// when the source revision has not changed.
		q.exec(`INSERT INTO source_changes(organization_id,workspace_id,binding_id,ticket_id,id,event_key,source_revision,kind,occurred_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,'external.takeover',clock_timestamp())`,
			q.org, q.ws, e.binding.ID, tid, q.receipt, "external.takeover:"+q.receipt, e.issue.Revision)
	} else {
		synced, err := sourcesync.Reconcile(q.ctx, q.tx, q.org, q.ws, e.binding, e.issue)
		check(err)
		require(synced == tid, 409)
	}
	q.record(tid)
	if stopping {
		q.output["state"] = "stopping"
	}
	q.finish(false)
}

// A marker alone is not evidence. Compare the actor and the original
// request digest, including the optional empty attachment list.
func matchingComment(messages []tracker.Message, actor, op, match, proof string) string {
	var ref string
	for _, m := range messages {
		if m.AuthorID != actor || m.Operation != op {
			continue
		}
		input := object{"body": m.Body, "visibility": "public"}
		plain := hash(input, match)
		input["attachmentIds"] = []string{}
		if ref != "" || (proof != plain && proof != hash(input, match)) {
			return ""
		}
		ref = m.ID
	}
	return ref
}

func (q *request) reconcileExternalPost(op string) {
	require(q.external != nil, 404)
	var proof, match, state string
	check(q.row(`SELECT request_digest,expected_revision,state FROM operation_receipts
 WHERE operation_id=$1 AND actor_ref=$2 AND target_ref=$3 AND action='postMessage' FOR UPDATE`, op, q.actor, q.external.tid).Scan(&proof, &match, &state))
	if state != "reconciling" {
		return
	}
	ref := matchingComment(q.external.issue.Messages, q.external.actor, op, match, proof)
	if ref != "" {
		q.exec("UPDATE operation_receipts SET state='recorded',external_ref=$1,checked_at=clock_timestamp() WHERE operation_id=$2 AND actor_ref=$3", ref, op, q.actor)
	}
}

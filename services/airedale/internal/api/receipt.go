package api

import (
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Call only after live authorization and locking the workspace. Replay
// precedes If-Match so a committed write can be retried with its old ETag.
func (q *request) replay(target string) bool {
	if q.beginReceipt(target) {
		return true
	}
	q.auditOperation(target, nil)
	return false
}

// Membership records its audit only after it knows both role sets.
func (q *request) beginReceipt(target string) bool {
	key := hash(q.op, target, q.key)
	fingerprint := hash(q.input, q.match)
	var saved string
	var result object
	err := q.row(`SELECT request_digest,result FROM operation_receipts WHERE actor_ref=$1 AND operation_key=$2`, q.actor, key).Scan(&saved, &result)
	if err == nil {
		if q.op == "createTicket" || q.op == "createPublicTicket" {
			tid, ok := result["ticketId"].(string)
			require(ok, 404)
			q.visible(tid)
		}
		require(saved == fingerprint && result != nil, 409)
		q.etag = ""
		q.output = result
		return true
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	q.exec(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,expected_revision,state)
 VALUES($1,$2,$3,$4,$1,$5,$6,$7,$8,nullif($9,''),'pending')`, q.receipt, q.org, q.ws, q.actor, key, q.op, target, fingerprint, q.match)
	return false
}

func (q *request) auditOperation(target string, change object) {
	q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome,membership_change) VALUES($1,$2,$3,$4,$5,$6,$7,'recorded',$8)`, q.receipt, q.org, q.ws, q.actor, q.op, target, q.trace, change)
}

func (q *request) record(resource string) {
	switch q.op {
	case "createTicket", "createPublicTicket", "postMessage", "acceptTicket", "controlTicket", "supplementTicket":
		tid := q.r.PathValue("ticketId")
		if tid == "" {
			tid = resource
		}
		q.ticketRecord(tid, resource)
		return
	}
	q.output = object{"operationId": q.receipt, "resourceId": resource, "state": "recorded"}
}

func (q *request) ticketRecord(tid, resource string) {
	q.output = q.one(`SELECT jsonb_build_object('ticketId',id,'sourceRevision',source_revision,'inputRevision',input_revision,
 'controlVersion',control_version,'round',round,'control',control,'displayKey',display_key) FROM tickets WHERE id=$1`, tid)
	if q.op == "createTicket" || q.op == "createPublicTicket" {
		delete(q.output, "control")
	} else {
		delete(q.output, "displayKey")
	}
	q.output["operationId"], q.output["receiptId"], q.output["resourceId"], q.output["state"] = q.receipt, q.receipt, resource, "accepted"
}

func (q *request) finish(secret bool) {
	var result any
	if !secret {
		result = q.output
	}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", result, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$5,$6,$7,now(),0,0)`, id(), q.org, q.ws, q.receipt, q.receipt, q.op, object{"operationId": q.receipt})
	q.etag = ""
}

// Do not persist a fast digest of a local user's password.
func (q *request) fingerprint() string {
	if q.op == "createSecret" || q.op == "rotateSecret" {
		require(q.secretProof != "", 503)
		return hash(q.secretProof, q.match)
	}
	if q.op == "createLocalUser" {
		return hash(q.input["login"], q.input["displayName"])
	}
	return hash(q.input, q.match)
}
func (q *request) onceGlobal(target string) bool {
	key := hash(q.user, q.op, target, q.key)
	q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	var proof string
	var result object
	err := q.row("SELECT request_digest,result FROM identity_receipts WHERE actor_ref=$1 AND action=$2 AND target_ref=$3 AND operation_key=$4", q.user, q.op, target, key).Scan(&proof, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	check(err)
	require(proof == q.fingerprint(), 409)
	if q.op == "createLocalUser" {
		require(q.matchesPassword(result["userId"].(string)), 409)
	}
	q.output = result
	q.etag = ""
	return true
}
func (q *request) saveGlobal(target, resource string) {
	q.saveGlobalChange(target, resource, nil)
}
func (q *request) saveGlobalChange(target, resource string, change object) {
	q.exec("INSERT INTO identity_receipts(id,actor_ref,action,target_ref,operation_key,request_digest,result) VALUES($1,$2,$3,$4,$5,$6,$7)", q.receipt, q.user, q.op, target, hash(q.user, q.op, target, q.key), q.fingerprint(), q.output)
	q.systemAuditChange(q.user, resource, change)
	q.etag = ""
}

func readOperation(q *request) {
	// A grant receipt belongs to the organization administrator, independently
	// of any ticket role or native source. Tokens remain ticket-scoped.
	raw := strings.TrimPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	if len(raw) == 64 && !strings.Contains(raw, ".") {
		q.authenticate()
		role := q.enter()
		q.actor = q.member
		if role == "organization_admin" {
			err := q.row(`SELECT jsonb_build_object('operationId',o.operation_id,'receiptId',o.id,
 'resourceId',g.id,'actorRef',o.actor_ref,'action',o.action,'updatedAt',o.updated_at,'state',o.state)
 FROM operation_receipts o JOIN connection_grants g ON g.id::text=o.target_ref AND o.target_ref=o.result->>'resourceId'
 AND g.workspace_id=o.workspace_id AND g.organization_id=o.organization_id
 WHERE o.operation_id=$1 AND o.actor_ref=$2 AND o.action='revokeConnectionGrant' AND g.revoked_at IS NOT NULL`,
				q.r.PathValue("operationId"), q.actor).Scan(&q.output)
			if err == nil {
				return
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				check(err)
			}
		}
	} else {
		q.authorize("tickets:read")
	}
	readAuthorizedOperation(q)
}

// A recorded intent is immutable. Derive the live recovery state from
// attempts fenced by that operation, scoped to its original ticket.
const stoppingOperation = `o.action IN ('cancelTask','controlTicket','acceptTicket') AND EXISTS(
 SELECT FROM task_attempts x JOIN tasks k ON k.id=x.task_id
 WHERE k.ticket_id::text=left(o.target_ref,36) AND k.control_version < (o.result->>'controlVersion')::bigint
 AND (o.action<>'cancelTask' OR k.id::text=o.result->>'resourceId') AND x.phase='stopping')`

const operationStatus = `CASE WHEN ` + stoppingOperation + ` THEN
 jsonb_build_object('state','reconciling','recovery',jsonb_build_object('phase','stopping','retryAllowed',false))
 WHEN o.action='postMessage' AND o.state='reconciling' THEN
 jsonb_build_object('state',o.state,'recovery',jsonb_build_object('phase','sent_unknown','retryAllowed',false))
 ELSE jsonb_build_object('state',o.state) END`

func readAuthorizedOperation(q *request) {
	if q.v2 && q.kind == "session" && q.op == "readOperation" {
		var action, target string
		var receipt object
		check(q.row(`SELECT action,target_ref,jsonb_build_object('operationId',operation_id,'receiptId',id,
 'actorRef',actor_ref,'action',action,'state',state,'updatedAt',updated_at)
 FROM operation_receipts WHERE operation_id=$1 AND actor_ref=$2`, q.r.PathValue("operationId"), q.actor).Scan(&action, &target, &receipt))
		if resource, ok := authorizeDukeReceipt(q, action, target); ok {
			receipt["resourceId"] = resource
			q.output = receipt
			q.etag = ""
			return
		}
	}

	var action, target string
	check(q.row(`SELECT action,target_ref,jsonb_build_object('operationId',operation_id,'receiptId',id,
 'resourceId',CASE WHEN action IN ('createWorkItem','transitionWorkItem','actOnWorkItem') THEN result#>>'{item,current,workItemId}'
 WHEN action='createSkillVersion' THEN result#>>'{skill,skillVersionId}'
 WHEN action IN ('setNotificationPreferences','planDelivery','actOnDelivery','decideDelivery','reportDeliveryEvidence','previewRuleChange','applyRuleChange','reviewMemory','proposeMemory','supplementRunContext','recordRunHandoff','exportMarkdown') THEN coalesce(result->>'versionId',result->>'previewId',result#>>'{target,versionId}')
 WHEN action='previewAgentChange' THEN result->>'previewId'
 WHEN action IN ('trialAgentBinding','controlRun','reportRunEvent','claimWorkItem','confirmAgentAcceptance') THEN target_ref
 WHEN action='publishWorkflowVersion' THEN result->>'workflowVersionId'
 WHEN action IN ('saveWorkflowDraft','validateWorkflowDraft','previewWorkflowTransfer','transferTicketWorkflow') THEN target_ref
 ELSE result->>'resourceId' END,'actorRef',actor_ref,'action',action,'updatedAt',updated_at) || `+operationStatus+`
 FROM operation_receipts o WHERE operation_id=$1 AND actor_ref=$2
 AND (result?'resourceId' OR action IN ('setNotificationPreferences','planDelivery','actOnDelivery','decideDelivery','reportDeliveryEvidence','previewRuleChange','applyRuleChange','reviewMemory','proposeMemory','supplementRunContext','recordRunHandoff','exportMarkdown','createSkillVersion','previewAgentChange','trialAgentBinding','controlRun','reportRunEvent','claimWorkItem','confirmAgentAcceptance','createWorkItem','transitionWorkItem','actOnWorkItem','saveWorkflowDraft','validateWorkflowDraft','publishWorkflowVersion','previewWorkflowTransfer','transferTicketWorkflow'))`, q.r.PathValue("operationId"), q.actor).Scan(&action, &target, &q.output))
	switch action {
	case "setNotificationPreferences":
		require(q.kind == "session" && (target == q.member || target == q.ws && q.admin()), 404)
		return
	case "planDelivery", "actOnDelivery", "decideDelivery", "reportDeliveryEvidence":
		require(q.kind == "session" && (q.editor() || q.humanReviewer()), 404)
		q.visible(target)
		saved := q.output
		p := q.currentEngineering(target)
		require(p.ID != "", 404)
		q.output = saved
		q.output["ticketId"] = target
		q.etag = ""
		return
	case "previewRuleChange", "applyRuleChange", "reviewMemory", "proposeMemory", "supplementRunContext", "recordRunHandoff", "exportMarkdown":
		q.contextReceipt(action, target)
		return
	case "controlRun", "reportRunEvent":
		require(q.editor(), 404)
		x := q.loadRun(target, q.dispatchCatalogView())
		require(action == "reportRunEvent" && x.adapter(q) || action == "controlRun" && x.controller, 404)
		q.output["ticketId"] = x.ticket.id
		q.etag = ""
		return
	case "claimWorkItem", "confirmAgentAcceptance":
		q.itemReceipt(action, target)
		return
	case "previewAgentChange", "applyAgentChange":
		require(q.kind == "session", 404)
		key := target
		if action == "previewAgentChange" {
			key = q.output["resourceId"].(string)
		}
		m := q.one("SELECT change FROM dispatch_previews WHERE actor=$1 AND id=$2", q.actor, key)
		q.authorizeChange(m)
		return
	case "trialAgentBinding", "createSkillVersion":
		require(q.kind == "session" && q.admin(), 404)
		return
	case "voteDecision":
		t, _, _, view := q.loadDecision(target)
		require(slices.Contains(view["approval"].(object)["eligibleIds"].([]string), q.user), 404)
		q.output["ticketId"] = t.id
		q.etag = ""
		return
	case "saveWorkflowDraft", "validateWorkflowDraft", "publishWorkflowVersion":
		require(q.kind == "session" && q.admin(), 404)
		return
	case "previewWorkflowTransfer", "transferTicketWorkflow":
		require(q.kind == "session" && q.admin() && q.editor(), 404)
		q.workflowAccess(target)
		q.output["ticketId"] = target
		return
	case "createWorkItem", "transitionWorkItem", "actOnWorkItem":
		q.itemReceipt(action, target)
		return
	case "setRetention", "setOrganizationRetention", "holdResource", "executeCleanup":
		require(q.kind == "session", 404)
		if action == "setOrganizationRetention" {
			var role string
			check(q.row("SELECT role FROM organization_members WHERE user_id=$1 AND state='active'", q.user).Scan(&role))
			require(role == "organization_admin", 404)
		} else {
			require(q.admin(), 404)
		}
		return
	case "deleteSource", "importSource":
		q.sourceReceipt(action, target)
		return
	case "unbindExternalAccount":
		q.externalAccountReceipt(action, target)
		return
	case "createCase", "changeCaseLink":
		q.caseReceipt(action, target)
		return
	}
	require(q.kind != "session" || canIssue(q.roles, []string{"tickets:read"}), 404)
	switch action {
	case "createTicket", "createPublicTicket":
		target = q.output["resourceId"].(string)
	case "createDraft", "updateDraft", "actOnDraft":
		require(q.team() && (q.editor() || slices.Contains(q.roles, "reviewer")), 404)
	case "controlTicket":
		// Only receipts bound to a plan decision use the original reviewer grant.
		// A later developer or reviewer grant cannot restore that access.
		var allowed bool
		check(q.row(`SELECT coalesce((
 SELECT $1 AND p.ticket_id::text=$2 AND p.id::text=$3 AND p.reviewer_id=$4
 AND p.state IN ('approved','rejected','changes_requested') AND EXISTS (
 SELECT FROM workspace_members w JOIN member_roles m ON m.member_id=w.id
 WHERE w.id=p.reviewer_id AND m.role='reviewer'
 AND w.updated_at<=p.decided_at AND m.created_at<=p.decided_at)
 FROM repair_plans p WHERE p.receipt_id=$5), $6)`,
			q.humanReviewer(), target, q.output["resourceId"], q.member, q.output["receiptId"], q.editor()).Scan(&allowed))
		require(allowed, 404)
	case "verifyDeployment", "inviteAcceptance":
		require(q.kind == "session" && q.editor(), 404)
	case "cancelTask", "reconcileOperation":
		require(q.editor(), 404)
	case "revokeSubscription", "replayNotification":
		q.nativeBinding()
		q.notificationReceipt(action, target)
		return
	case "postMessage", "editMessage", "withdrawMessage", "markRead", "acceptTicket", "updateTicket", "supplementTicket":
	default:
		require(false, 404)
	}
	require(len(target) >= 36, 404)
	tid := target[:36]
	require(q.kind != "ticket" || q.boundTicket == tid, 404)
	q.visible(tid)
	if action == "editMessage" || action == "withdrawMessage" || (action == "postMessage" && q.external == nil) {
		mid, ok := q.output["resourceId"].(string)
		require(ok, 404)
		var visible bool
		check(q.row("SELECT true FROM messages WHERE id=$1 AND (visibility='public' OR $2)", mid, q.team()).Scan(&visible))
	}
	q.output["ticketId"] = tid
}

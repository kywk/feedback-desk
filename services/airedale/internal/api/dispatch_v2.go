package api

import (
	"maps"
	"time"
)

func registerDispatchV2(add routes) {
	add("GET /api/v2/workspaces/{workspaceId}/runs/{id}", "readRunV2", readRun)
	add("GET /api/v2/workspaces/{workspaceId}/runs/{id}/context", "readRunContextV2", runContext)
	add("GET /api/v2/workspaces/{workspaceId}/runs/{id}/handoff", "readRunHandoffV2", runHandoff)
	add("GET /api/v2/workspaces/{workspaceId}/work-items/{id}/claim", "readAgentClaimV2", readAgentClaim)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/claim", "claimWorkItemV2", claimWorkItem)
	add("POST /api/v2/workspaces/{workspaceId}/work-items/{id}/claim/acceptance", "confirmAgentAcceptanceV2", confirmAgentAcceptance)
	add("POST /api/v2/workspaces/{workspaceId}/runs/{id}/events", "reportRunEventV2", writeRun)
}

func dispatchClaimV2(op string) bool {
	return op == "readAgentClaimV2" || op == "claimWorkItemV2" || op == "confirmAgentAcceptanceV2"
}
func dispatchRunV2(op string) bool {
	return op == "readRunV2" || op == "readRunContextV2" || op == "readRunHandoffV2" || op == "reportRunEventV2"
}

// The reservation lease starts before acceptance. Clock remains nil until
// independently attested acceptance starts the execution deadline.
type dispatchBinding struct {
	Input                                 object
	Session, ClaimID, Operation, Feedback string
	Until                                 time.Time
}

func (b *dispatchBinding) current(q *request, item string) bool {
	return b.Operation == dispatchOperationID(q, item) && b.Feedback == dispatchFeedback(q, item)
}

func (x *dispatchClaim) bindDispatch(q *request, m *runMonitor, r, g object) {
	session, _ := g["acceptSession"].(string)
	require(uuid7.MatchString(session), 403)
	b := &dispatchBinding{Session: session, ClaimID: q.receipt, Operation: dispatchOperationID(q, x.item), Feedback: dispatchFeedback(q, x.item)}
	op, feedback := b.Operation, b.Feedback
	if op == "" {
		op = q.receipt
	}
	// An unselected set has its own immutable identity for this attempt.
	if feedback == "" {
		feedback = id()
	}
	b.Input = object{"attemptId": r["attemptId"], "inputRevision": dispatchMap(x.context, "ticket")["inputRevision"], "feedbackSetId": feedback, "operationId": op}
	b.Until = q.runTime().Add(min(m.duration("leaseSeconds"), m.duration("timeoutSeconds")))
	m.Dispatch, m.Lease = b, id()
	x.run["reservation"] = r
}

func (q *request) projectDispatchClaim(item string, run object, c *dispatchCatalog) {
	r := dispatchMap(run, "reservation")
	if r == nil {
		q.tag(q.etag, dispatchOperationID(q, item), dispatchFeedback(q, item))
		return
	}
	var m runMonitor
	check(q.row("SELECT monitor FROM dispatch_runs WHERE id=$1 FOR SHARE", r["runId"]).Scan(&m))
	b := m.Dispatch
	require(b != nil && b.current(q, item), 409)
	src := c.byInstance(r["instanceId"])
	g := dispatchMap(src, "permissions")
	require(g["acceptSession"] == b.Session && g["data"] == true && g["egress"] == true, 403)
	require(m.State == "reserved" || m.State == "sent_unknown" || m.State == "running" || m.State == "warning" || m.State == "probing" || m.State == "verifying", 409)
	if m.State != "reserved" && m.State != "sent_unknown" {
		require(acceptanceProof(q, r, dispatchMap(run, "acceptance"), m.Lease), 409)
	}
	if dispatchMap(q.output, "decision")["state"] != "reserved" {
		return
	}
	q.output["dispatchInput"] = b.Input
	if q.session == b.Session {
		q.output["leaseId"] = m.Lease
	}
}

func (x *dispatchClaim) replayClaimV2(q *request) {
	if dispatchMap(q.output, "decision")["state"] != "reserved" {
		return
	}
	require(hash(dispatchMap(q.output, "decision")["reservation"]) == hash(x.run["reservation"]), 409)
	delete(q.output, "leaseId")
	q.projectDispatchClaim(x.item, x.run, x.catalog)
}

func dispatchInputShape(raw any) object {
	v := workflowObject(raw)
	workflowFields(v, "attemptId inputRevision feedbackSetId operationId", "")
	for _, k := range []string{"attemptId", "operationId", "feedbackSetId"} {
		sdlcID(v, k)
	}
	require(sdlcRevision.MatchString(sdlcString(v, "inputRevision")), 400)
	return v
}

func acceptanceShapeV2(m object) {
	workflowFields(m, "synthetic expected acceptance dispatchInput leaseId", "")
	sdlcID(m, "leaseId")
	input := dispatchInputShape(m["dispatchInput"])
	a := maps.Clone(workflowObject(m["acceptance"]))
	if a["state"] == "accepted" {
		sdlcID(a, "acceptanceReceiptId")
		sdlcID(a, "evidenceId")
		require(hash(dispatchInputShape(a["acceptedInput"])) == hash(input), 409)
		for _, k := range []string{"acceptedInput", "acceptanceReceiptId", "evidenceId"} {
			delete(a, k)
		}
	}
	claimShape(object{"synthetic": m["synthetic"], "expected": m["expected"], "acceptance": a}, true)
}

// The operator, not the app role, deposits the full adapter receipt under
// the original reservation. A session or a heartbeat alone is insufficient.
func acceptanceProof(q *request, r, a object, lease string) bool {
	return a["state"] == "accepted" && q.exists(`SELECT FROM dispatch_evidence WHERE id=$1 AND run_id=$2 AND reservation=$3
 AND acceptance=$4 AND signal=$5 FOR SHARE`, a["evidenceId"], r["runId"], r, a, object{"kind": "acceptance", "leaseId": lease})
}
func (x *dispatchClaim) checkAcceptanceV2(q *request, a, r object) {
	require(r != nil && q.output["leaseId"] != nil, 403)
	require(hash(q.input["dispatchInput"]) == hash(q.output["dispatchInput"]), 409)
	var m runMonitor
	check(q.row("SELECT monitor FROM dispatch_runs WHERE id=$1 FOR UPDATE", r["runId"]).Scan(&m))
	until := m.Dispatch.Until
	if m.Clock != nil {
		until = m.Clock.Lease
	}
	q.leaseLost = q.input["leaseId"] != m.Lease || !q.runTime().Before(until)
	require(!q.leaseLost, 409)
	if a["state"] == "accepted" {
		require(acceptanceProof(q, r, a, m.Lease), 409)
	}
}

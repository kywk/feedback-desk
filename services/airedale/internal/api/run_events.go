package api

import "strings"

func runSignal(m object) string {
	kind := workflowEnum(m, "kind", "heartbeat progress error result probe cleanup")
	keys := ""
	switch kind {
	case "heartbeat":
		workflowFields(m, "kind", "")
	case "progress":
		keys = "evidenceId"
		workflowFields(m, "kind source evidenceId", "")
		workflowEnum(m, "source", "stage tool test artifact checkpoint")
	case "error":
		keys = "errorId evidenceId"
		workflowFields(m, "kind "+keys, "")
	case "result":
		keys = "reasonId evidenceId receiptId"
		workflowFields(m, "kind result "+keys, "")
		workflowEnum(m, "result", "COMPLETED NEEDS_INPUT NEEDS_DECISION NEEDS_APPROVAL BLOCKED VALIDATION_FAILED FAILED CANCELLED")
	case "probe":
		keys = "queryId evidenceId"
		workflowFields(m, "kind status "+keys, "")
		workflowEnum(m, "status", "running completed stopped unknown")
	case "cleanup":
		keys = "queryId stopReceiptId releaseReceiptId reconciliationId"
		workflowFields(m, "kind "+keys, "")
	}
	for _, k := range strings.Fields(keys) {
		sdlcID(m, k)
	}
	return kind
}

func writeRun(q *request) {
	q.runAccess()
	m := q.input
	require(m["synthetic"] == true, 400)
	e := workflowObject(m["expected"])
	workflowFields(e, "ticket current", "")
	validateTicketVersion(e)
	validateExpected(object{"expected": e["current"]})
	x := q.loadRun(q.r.PathValue("id"), q.dispatchCatalogView())
	v2 := q.op == "reportRunEventV2"
	report := q.op == "reportRunEvent" || v2
	var kind string
	if report {
		fields := "synthetic expected reservation leaseId sequence signal"
		if v2 {
			fields += " dispatchInput"
		}
		workflowFields(m, fields, "")
		require(v2 == (x.Dispatch != nil), 409)
		if v2 {
			require(x.Dispatch.Session == q.session && dispatchMap(x.source, "permissions")["acceptSession"] == q.session, 403)
			require(x.Clock != nil && x.acceptance["state"] == "accepted" && hash(dispatchInputShape(m["dispatchInput"])) == hash(x.Dispatch.Input), 409)
		}
		require(x.adapter(q), 403)
		sdlcPositive(m, "sequence")
		require(hash(m["reservation"]) == hash(x.reservation) || hash(m["reservation"]) == hash(x.visibleReservation(q)), 409)
		q.leaseLost = sdlcID(m, "leaseId") != x.Lease
		require(!q.leaseLost, 409)
		kind = x.validateSignal(workflowObject(m["signal"]))
		if kind == "probe" || kind == "cleanup" {
			require(dispatchMap(x.source, "permissions")["verifySession"] == q.session, 403)
		}
	} else {
		workflowFields(m, "synthetic expected attemptId action", "")
		require(x.controller && !x.adapter(q), 403)
		require(sdlcID(m, "attemptId") == x.reservation["attemptId"], 409)
		kind = workflowEnum(m, "action", "pause stop reconcile reassign")
	}
	require(q.match != "", 428)
	before := x.Revision
	// A pending verification may arrive after expiry. Record that exact
	// observation before fencing, without restoring authority or adopting output.
	expiredProbe := v2 && kind == "probe" && x.State == "probing" && !x.now.Before(x.Clock.Lease)
	if !expiredProbe {
		x.advance(q, false)
	}
	checking := kind == "probe" || kind == "cleanup"
	// A successful control or completion may have changed its own context.
	// Only replay when the receipt still belongs to this live control epoch.
	if before == x.Revision && (checking || !report || x.valid) {
		var recorded bool
		check(q.row("SELECT EXISTS(SELECT FROM operation_receipts WHERE actor_ref=$1 AND operation_key=$2)", q.actor, hash(q.op, x.id, q.key)).Scan(&recorded))
		if recorded {
			require(q.replay(x.id), 409)
			require(hash(dispatchMap(q.output, "run")["context"]) == hash(x.context), 412)
			dispatchMap(q.output, "run")["reservation"] = x.visibleReservation(q)
			return
		}
	}
	if report && !checking && (!x.valid || x.Stop != nil || x.State == "probing" || x.State == "verifying" || x.State == "released") {
		q.leaseLost = true
		q.postCommitError = problem(409)
		return
	}
	if before != x.Revision {
		q.postCommitError = problem(412)
		return
	}
	require(hash(e) == hash(x.context), 412)
	x.detail(q)
	require(!q.replay(x.id), 409)
	if report {
		require(amount(m, "sequence") > x.Sequence, 409)
	}
	q.precondition()
	topic := "run.control_recorded"
	if report {
		topic = "run.event_recorded"
		x.report(q, kind, dispatchMap(m, "signal"), amount(m, "sequence"))
	} else {
		x.control(q, kind)
	}
	if x.State != "released" {
		x.save(q)
	}
	q.output = object{"run": x.summary(q)}
	q.recordWorkflow(topic, object{"runId": x.id, "attemptId": x.reservation["attemptId"], "revision": x.Revision, "state": x.State}, "")
}

func (x *runRecord) report(q *request, kind string, s object, seq int64) {
	require(x.State != "released", 409)
	if kind == "probe" || kind == "cleanup" {
		require(x.Purpose == kind && s["queryId"] == x.Query, 409)
	}
	var facts object
	if kind != "heartbeat" && kind != "cleanup" {
		facts = x.proof(q, s)
		if x.Dispatch != nil && kind == "result" {
			require(facts != nil, 409)
		}
		require(facts != nil || kind == "result" && s["result"] == "COMPLETED", 409)
		for _, event := range x.Events {
			if dispatchMap(event, "signal")["evidenceId"] == s["evidenceId"] {
				require(kind == "progress", 409)
				facts = object{"duplicate": true}
				break
			}
		}
	}
	x.Sequence = seq
	progress := false
	if facts != nil && facts["duplicate"] != true {
		progress = x.account(x.now, s, facts)
	}
	x.event(x.now, "report", object{"signal": s, "effectiveProgress": progress, "sequence": seq})
	if code, reason := x.limit(); code != "" && x.Stop == nil {
		x.incident(x.now, code, reason)
		x.fence(q, "help")
		return
	}
	switch kind {
	case "heartbeat":
		require(dispatchMap(x.source, "adapter")["heartbeat"] == true, 403)
		x.Clock.Heartbeat = &x.now
		x.renew(x.now)
	case "probe":
		require(x.State == "probing", 409)
		x.Query, x.Purpose = "", ""
		if x.Dispatch != nil && !x.now.Before(x.Clock.Lease) {
			x.incident(x.now, "CONNECTION_LOST", "lease_expired")
			x.fence(q, "help")
			return
		}
		if s["status"] == "running" && x.valid {
			x.State = "running"
			if x.Warned {
				x.State = "warning"
			}
			x.Incident = nil
			x.Probed = true
			x.Notification = ""
		} else if s["status"] == "completed" && x.valid && facts["result"] != nil {
			result := dispatchMap(facts, "result")
			require(result["kind"] == "result" && result["result"] == "COMPLETED" && x.validateSignal(result) == "result", 409)
			if x.Dispatch != nil {
				require(x.proof(q, result) != nil, 409)
			}
			x.Result = result
			x.State = "verifying"
			x.verifyResult(q)
		} else {
			x.fence(q, "help")
		}
	case "cleanup":
		x.Cleanup = s
		x.State = "pending"
		x.Stop["state"] = "unknown"
		if x.proof(q, s) != nil {
			x.reconcileCleanup(q)
		} else {
			require(x.Dispatch == nil, 409)
		}
	case "result":
		x.Result = s
		if facts == nil {
			x.State = "verifying"
			x.notify(x.now, "reconciliation_required")
			return
		}
		x.Latest = s["evidenceId"].(string)
		if s["result"] == "COMPLETED" && x.canComplete(q, facts) {
			x.fence(q, "complete")
		} else {
			x.fence(q, "help")
		}
	case "error":
		if facts["temporary"] != true {
			x.fence(q, "help")
		}
	}
}

package api

import (
	"slices"
	"strings"
	"unicode/utf8"

	"airedale/internal/flow"
	"time"
)

func (x *runRecord) save(q *request) {
	q.exec("UPDATE dispatch_runs SET monitor=$2 WHERE id=$1 AND released_at IS NULL", x.id, x.runMonitor)
}
func (x *runRecord) beginStop(intent string) {
	m := x.runMonitor
	m.Intent = intent
	m.system(x.now, "fenced")
	m.State = "pending"
	status := "unknown"
	a := dispatchMap(x.source, "adapter")
	if a["cancel"] == true && intent != "complete" {
		m.State, status = "stopping", "stopping"
		m.system(x.now, "stop_requested")
	}
	m.Stop = object{"runId": x.id, "attemptId": x.reservation["attemptId"], "state": status}
	m.query(x.now, "cleanup")
	if intent != "complete" {
		m.notify(x.now, "human_required")
	}
}

// S4 already raised its control version. Do not replace its decision or
// intent. Only an independent check can discharge this hold.
func (q *request) stopDispatch(item string) {
	for _, key := range collect[string](q, "SELECT id FROM dispatch_runs WHERE work_item_id=$1 AND released_at IS NULL AND acceptance->>'state'='accepted'", item) {
		x := q.runRow(key)
		if x.Stop != nil {
			continue
		}
		x.source = q.one(`SELECT coalesce((SELECT jsonb_build_object('adapter',adapter) FROM dispatch_sources WHERE id::text=$1 AND binding_version=$2),'{}'::jsonb)`, dispatchMap(x.reservation, "key")["connectionId"], amount(dispatchMap(x.reservation, "key"), "bindingVersion"))
		x.now = q.runTime()
		x.beginStop("external")
		x.autoHandoff(q)
		x.save(q)
	}
}
func (x *runRecord) fence(q *request, intent string) {
	if x.Stop != nil {
		return
	}
	if x.view != nil && x.view["state"] != "agent_running" {
		intent = "external"
	}
	if intent != "external" {
		q.exec("UPDATE work_items SET control_version=control_version+1,write_blocked=true,state='stopping',waiting_reason='等待停止與回收查證' WHERE id=$1", x.item)
		q.fenceDependants(x.item)
	}
	x.beginStop(intent)
	x.autoHandoff(q)
	x.save(q)
	if x.view == nil {
		return
	}
	x.refresh(q)
	if intent == "help" && x.ticket.writable && len(q.activeDecisions(x.item)) == 0 {
		node := dispatchMap(dispatchMap(x.context, "current"), "visit")["nodeId"].(string)
		reason := "執行中斷，請查核停止、容量與副作用"
		if x.Incident != nil {
			reason += "（" + x.Incident["reason"].(string) + "）"
		}
		x.decision = q.openDecision(x.ticket, x.item, node, "assistance", itemQuestion(x.view, reason), nil, true)
	}
}

func (x *runRecord) advance(q *request, restart bool) {
	if x.State == "released" || x.Clock == nil {
		return
	}
	before := x.Revision
	defer func() {
		if before != x.Revision && x.State != "released" {
			x.save(q)
		}
	}()
	if restart {
		x.system(x.now, "restart_reconcile")
	}
	if x.Stop != nil {
		if q.op == "scanRuns" {
			x.reconcileCleanup(q)
		}
		return
	}
	c := x.Clock
	switch {
	case !x.now.Before(c.Deadline):
		x.incident(x.now, "TIMEOUT", "deadline")
	case !x.now.Before(c.Stall):
		x.incident(x.now, "STALLED", "no_progress")
	case !x.now.Before(c.Lease):
		x.incident(x.now, "CONNECTION_LOST", "lease_expired")
	case !x.valid:
	default:
		if !x.Warned && !x.now.Before(c.Warn) {
			x.Warned = true
			x.system(x.now, "warning")
			x.notify(x.now, "no_progress")
			if x.State == "running" {
				x.State = "warning"
			}
		}
		if x.State == "verifying" {
			x.verifyResult(q)
			return
		}
		if x.State == "probing" {
			return
		}
		if !restart && (x.Probed || x.now.Before(c.Probe)) {
			return
		}
		if !x.now.Before(c.Probe) {
			x.incident(x.now, "CONNECTION_LOST", "missed_heartbeats")
		}
		if dispatchMap(x.source, "adapter")["query"] == true {
			x.State = "probing"
			x.query(x.now, "probe")
			x.notify(x.now, "reconciliation_required")
			return
		}
	}
	x.fence(q, "help")
}

// The synthetic operator stores content and metering facts independently.
// Matching a full signal against the frozen acceptance also checks the
// external work ID and acceptance version, even after control has changed.
func (x *runRecord) proof(q *request, s object) object {
	return q.one(`SELECT (SELECT facts FROM dispatch_evidence WHERE run_id=$1 AND reservation=$2 AND acceptance=$3 AND signal=$4
 AND (signal->>'kind'='cleanup' OR id::text=signal->>'evidenceId') FOR SHARE)`, x.id, x.reservation, x.acceptance, s)
}

// A process can stop after the verifier persisted its findings but before
// the adapter posted cleanup. Resolve only the outstanding query, and do
// not guess between conflicting observations.
func (x *runRecord) reconcileCleanup(q *request) {
	if x.Purpose != "cleanup" {
		return
	}
	candidates := collect[object](q, `SELECT signal FROM dispatch_evidence WHERE run_id=$1 AND reservation=$2 AND acceptance=$3
 AND signal->>'kind'='cleanup' AND signal->>'queryId'=$4 LIMIT 2 FOR SHARE`, x.id, x.reservation, x.acceptance, x.Query)
	if len(candidates) != 1 {
		return
	}
	for _, k := range []string{"stopReceiptId", "releaseReceiptId", "reconciliationId"} {
		value, _ := candidates[0][k].(string)
		if !uuid7.MatchString(value) {
			return
		}
	}
	x.Cleanup = candidates[0]
	x.release(q)
}
func (x *runRecord) release(q *request) {
	s := x.Cleanup
	if x.Purpose != "cleanup" || s["queryId"] != x.Query || x.proof(q, s) == nil {
		return
	}
	x.End = x.now
	x.Usage["elapsedSeconds"] = max(0, int64(x.End.Sub(x.Clock.Start)/time.Second))
	for _, k := range []string{"stopReceiptId", "releaseReceiptId", "reconciliationId"} {
		x.Stop[k] = s[k]
	}
	x.Stop["state"] = "stopped"
	x.State = "released"
	x.Query, x.Purpose = "", ""
	x.system(x.now, "released")
	if x.Intent != "complete" {
		x.Wait = x.now
	}
	var ok bool
	check(q.row(`WITH done AS (UPDATE dispatch_runs SET monitor=$2,released_at=$3 WHERE id=$1 AND released_at IS NULL RETURNING organization_id)
 UPDATE dispatch_budget b SET reserved=reserved-1 FROM done WHERE b.organization_id=done.organization_id AND b.reserved>0 RETURNING true`, x.id, x.runMonitor, x.now).Scan(&ok))
	busy, _, _ := q.itemExecution(x.item)
	if busy || x.Intent == "external" || !x.ticket.writable || !x.sameInput() {
		return
	}
	current := dispatchMap(x.context, "current")
	node := dispatchMap(current, "visit")["nodeId"].(string)
	switch x.Intent {
	case "pause", "stop":
		q.exec("UPDATE work_items SET state='paused',waiting_reason='已核實停止' WHERE id=$1", x.item)
	case "help":
		d := q.findDecision(x.item, "runId", x.id)
		if d == nil || d["runId"] != x.id {
			return
		}
		n := x.ticket.flow.Node(x.ticket.flow.Node(node).Processor.ExceptionNodeID)
		if !n.Human() || !q.eligibleStage(n) {
			return
		}
		q.moveStage(x.ticket, x.item, n)
		q.exec("UPDATE work_items SET state='needs_help',control_version=control_version+1,write_blocked=false,waiting_reason='等待人工處理' WHERE id=$1", x.item)
		x.refresh(q)
		q.changeDecision(d, "pending", "reconcile", "已核實回收", nil)
		q.exec("UPDATE decisions SET confirmed_current=$2 WHERE id=$1", d["id"], x.context["current"])
	case "complete":
		x.complete(q)
	}
	x.refresh(q)
}

// Resolve the workflow from independently verified output. Even a trusted
// report cannot supply the next stage, approval or author.
func (x *runRecord) completion(q *request, f object) (object, flow.Facts, []object, flow.Node) {
	t := x.ticket
	current := dispatchMap(x.original, "current")
	node := dispatchMap(current, "visit")["nodeId"].(string)
	n := t.flow.Node(node)
	detail := q.itemHistory(x.item)
	q.projectHistory(t, x.view, detail)
	facts, refs, ok := q.itemFacts(t, x.view, detail)
	invalid := func() (object, flow.Facts, []object, flow.Node) { return nil, facts, nil, flow.Node{} }
	if !ok || !x.valid || !q.eligibleStage(n) {
		return invalid()
	}
	result := object{}
	for _, k := range []string{"summary", "changes", "tests"} {
		if f[k] == nil && k != "summary" {
			continue
		}
		v, _ := f[k].(string)
		if strings.TrimSpace(v) == "" || utf8.RuneCountInString(v) > 4000 {
			return invalid()
		}
		result[k] = v
	}
	if ids := asList(f["evidenceIds"]); len(ids) > 0 {
		visible := q.visibleEvidence(t, ids)
		if len(visible) != len(ids) {
			return invalid()
		}
		result["evidenceIds"] = visible
	}
	facts.Submitted = true
	facts.Result = result["summary"].(string)
	for _, o := range n.Outputs {
		facts.Artifacts[o.Key] = o.Present(result, false)
	}
	for _, step := range q.steps(t, x.item, x.view, detail, facts) {
		if step["event"] == "complete" {
			return result, facts, refs, t.flow.Resolve(step["targetNodeId"].(string), facts)
		}
	}
	return invalid()
}

// A result notice can precede the authoritative receipt. It neither
// renews the lease nor becomes a work item artifact while verification waits.
func (x *runRecord) verifyResult(q *request) {
	f := x.proof(q, x.Result)
	if f == nil {
		x.notify(x.now, "reconciliation_required")
		return
	}
	x.Latest = x.Result["evidenceId"].(string)
	x.account(x.now, x.Result, f)
	if code, reason := x.limit(); code != "" {
		x.incident(x.now, code, reason)
		x.fence(q, "help")
		return
	}
	if x.canComplete(q, f) {
		x.fence(q, "complete")
	} else {
		x.fence(q, "help")
	}
}
func (x *runRecord) canComplete(q *request, f object) bool {
	result, _, _, _ := x.completion(q, f)
	return result != nil
}
func (x *runRecord) complete(q *request) {
	t := x.ticket
	result, facts, refs, next := x.completion(q, x.proof(q, x.Result))
	if result == nil {
		return
	}
	detail := q.itemHistory(x.item)
	current := dispatchMap(x.original, "current")
	detail["runs"] = append(asList(detail["runs"]), object{"runId": x.id, "processor": "ai", "actor": x.reservation["instanceId"], "visitId": dispatchMap(current, "visit")["visitId"], "startedAt": x.Clock.Start, "endedAt": x.End})
	version := object{"resultId": id(), "revision": 1}
	if x.Dispatch != nil {
		version = dispatchMap(x.Result, "resultVersion")
	}
	detail["results"] = append(asList(detail["results"]), object{"version": version, "ticket": t.version, "current": current, "runId": x.id, "authorId": x.reservation["instanceId"], "submittedAt": x.now, "result": result, "valid": true, "upstreamResults": refs})
	q.saveDetail(x.item, detail)
	q.exec("UPDATE work_items SET control_version=control_version+1,write_blocked=false WHERE id=$1", x.item)
	q.advance(t, x.item, next, facts)
}

func (x *runRecord) control(q *request, action string) {
	require(slices.Contains(x.actions(), action), 409)
	x.event(x.now, "control", object{"action": action})
	switch action {
	case "pause", "stop":
		x.fence(q, action)
	case "reconcile":
		x.reconcileCleanup(q)
	case "reassign":
		require(!q.deliveryHold(x.item), 409)
		// Queue only. S5 must independently authorize and acquire a new hold.
		q.exec("UPDATE work_items SET control_version=control_version+1,state='waiting_agent',write_blocked=false,waiting_reason='等待重新認領' WHERE id=$1", x.item)
		x.refresh(q)
		x.Usage["humanWaitSeconds"] = max(0, int64(x.now.Sub(x.Wait)/time.Second))
		x.Wait = time.Time{}
		q.exec("UPDATE dispatch_runs SET monitor=$2 WHERE id=$1", x.id, x.runMonitor)
	}
}

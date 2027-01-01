package api

import "maps"

func (x *runRecord) validateSignal(s object) string {
	if x.Dispatch == nil || s["kind"] != "result" {
		return runSignal(s)
	}
	require(sdlcID(s, "acceptanceReceiptId") == x.acceptance["acceptanceReceiptId"], 409)
	if raw, ok := s["resultVersion"]; ok || s["result"] == "COMPLETED" {
		v := workflowObject(raw)
		workflowFields(v, "resultId revision", "")
		sdlcID(v, "resultId")
		// Independently recorded probe facts decode JSON numbers as float64.
		if n, ok := v["revision"].(float64); ok {
			require(n == float64(int64(n)), 400)
			v["revision"] = int64(n)
		}
		sdlcPositive(v, "revision")
	}
	base := maps.Clone(s)
	delete(base, "acceptanceReceiptId")
	delete(base, "resultVersion")
	return runSignal(base)
}

// Caller has already authorized the actor's receipt and work item. Never
// associate another operation just because it targeted the same item.
func dispatchFollowUp(q *request, item, operation, input string, out object) {
	rows := collect[object](q, `SELECT jsonb_build_object('runId',id,'updatedAt',dispatch_updated_at,'released',released_at IS NOT NULL)
 FROM dispatch_runs WHERE work_item_id=$1 AND monitor#>>'{Dispatch,Input,inputRevision}'=$2
 AND (monitor#>>'{Dispatch,Input,operationId}'=$3 OR monitor#>>'{Dispatch,ClaimID}'=$3)
 ORDER BY id DESC LIMIT 1 FOR SHARE`, item, input, operation)
	if len(rows) == 0 {
		return
	}
	row := rows[0]
	out["routeState"] = "held"
	delete(out, "resultVersion")
	delete(out, "acceptanceReceiptId")
	out["updatedAt"] = row["updatedAt"]
	if !q.lineage().run(row["runId"]) {
		return
	}
	if row["released"] == true && !q.exists("SELECT FROM dispatch_runs WHERE id=$1 AND acceptance IS NOT NULL", row["runId"]) {
		out["routeState"] = "cancelled"
		return
	}
	x := &runRecord{id: row["runId"].(string), runMonitor: &runMonitor{}}
	check(q.row("SELECT reservation,acceptance,context,monitor FROM dispatch_runs WHERE id=$1 FOR SHARE", x.id).Scan(&x.reservation, &x.acceptance, &x.original, x.runMonitor))
	out["runId"], out["attemptId"], out["feedbackSetId"] = x.id, x.reservation["attemptId"], x.Dispatch.Input["feedbackSetId"]
	t := q.scopedItemTicket(item)
	v := q.projectItem(t, item, false)
	if t.version["inputRevision"] != input {
		return
	}
	now := q.runTime()
	if x.Stop == nil && (!x.Dispatch.current(q, item) || !t.writable || hash(t.version, v["current"]) != hash(x.original["ticket"], x.original["current"])) {
		return
	}
	if x.State == "reserved" && now.Before(x.Dispatch.Until) {
		out["routeState"] = "queued"
		return
	}
	if !acceptanceProof(q, x.reservation, x.acceptance, x.Lease) {
		return
	}
	out["acceptanceReceiptId"] = x.acceptance["acceptanceReceiptId"]
	switch x.State {
	case "running", "warning":
		if x.Clock == nil || !now.Before(x.Clock.Lease) || !now.Before(x.Clock.Stall) || (!x.Probed && !now.Before(x.Clock.Probe)) {
			return
		}
		out["routeState"] = "accepted"
		if x.Clock.Progress != nil {
			out["routeState"] = "running"
		}
	case "released":
		if x.Intent != "complete" || x.Result["result"] != "COMPLETED" || x.proof(q, x.Result) == nil {
			return
		}
		detail := q.itemHistory(item)
		q.projectHistory(t, v, detail)
		for _, raw := range asList(detail["results"]) {
			r := raw.(object)
			if r["runId"] == x.id && r["valid"] == true && hash(r["version"]) == hash(x.Result["resultVersion"]) {
				out["routeState"], out["resultVersion"] = "result_ready", r["version"]
				return
			}
		}
	}
}

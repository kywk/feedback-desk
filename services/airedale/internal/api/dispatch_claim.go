package api

import (
	"slices"

	"airedale/internal/flow"
)

type dispatchClaim struct {
	item                       string
	catalog                    *dispatchCatalog
	stage, context, usage, run object
	candidates                 []object
	state                      string
	plans                      map[string]*inputPlan
}

func (q *request) claimView() *dispatchClaim {
	item := q.r.PathValue("id")
	t := q.itemTicket(item)
	require(q.editor() && t.writable, 403)
	v := q.projectItem(t, item, false)
	if dispatchClaimV2(q.op) {
		deps := dispatchMap(v, "dependencies")
		require(q.kind == "session" && q.dependenciesReady(t.id, deps["mode"].(string), deps["itemIds"].([]string)), 409)
	}
	require(v["assignee"] == nil || v["assignee"] == q.user, 403)
	require(v["processor"] == "ai" && slices.Contains([]any{"waiting_agent", "agent_running", "reconciliation_required", "needs_help"}, v["state"]), 409)
	current := dispatchMap(v, "current")
	node := dispatchMap(current, "visit")["nodeId"].(string)
	n := t.flow.Node(node)
	enabled, err := flow.AIEnabled(q.ctx, q.tx, q.org, q.ws, t.ref)
	check(err)
	require(enabled && n.Processor.Type == "ai", 403)
	detail := q.itemHistory(item)
	q.projectHistory(t, v, detail)
	_, refs, inputs := q.itemFacts(t, v, detail)
	require(inputs, 409)
	stage := q.one(`SELECT dispatch->$2::text FROM workflow_versions WHERE id=$1`, t.version["workflowVersionId"], node)
	require(stage != nil && hash(stage["roles"]) == hash(n.Processor.Roles) && hash(stage["skillVersionIds"]) == hash(n.Processor.SkillVersionIDs), 409)
	ctx := object{"ticket": t.version, "current": current}
	u := q.one(`SELECT jsonb_build_object('blocked',i.write_blocked,'approved',i.dispatch_approved,
 'depth',(WITH RECURSIVE parents(id) AS (SELECT i.dispatch_parent UNION SELECT w.dispatch_parent FROM parents p JOIN work_items w ON w.id=p.id)
 SELECT CASE WHEN bool_or(id IS NULL) THEN count(id) ELSE -1 END FROM parents),
 'limits',(SELECT n->'limits' FROM jsonb_array_elements(w.definition->'nodes') n WHERE n->>'nodeId'=$2),
 'seconds',coalesce(sum(CASE WHEN r.released_at IS NULL THEN r.seconds ELSE (r.monitor#>>'{Usage,elapsedSeconds}')::bigint END),0),
 'usedTokens',coalesce(max((r.monitor#>>'{Usage,tokens}')::bigint) FILTER(WHERE r.released_at IS NOT NULL),0),
 'usedCost',coalesce(max((r.monitor#>>'{Usage,costMicros}')::bigint) FILTER(WHERE r.released_at IS NOT NULL),0),
 'cost',coalesce(sum(r.cost) FILTER(WHERE r.released_at IS NULL OR r.acceptance IS NOT NULL),0),
 'attempts',count(r.id) FILTER(WHERE r.context#>>'{current,visit,visitId}'=i.current_visit_id::text),
 'last',(array_agg(r.instance_id ORDER BY r.id DESC))[1])
 FROM work_items i JOIN workflow_versions w ON w.id=i.workflow_version_id LEFT JOIN dispatch_runs r ON r.work_item_id=i.id
 WHERE i.id=$1 GROUP BY i.organization_id,i.workspace_id,i.id,w.definition`, item, node)
	require(u["blocked"] == false, 409)
	depth := amount(u, "depth")
	u["depthBlocked"] = depth < 0 || depth > amount(stage, "maxDepth") || depth > 0 && stage["delegation"] == "L0"
	u["proposal"] = depth > 0 && stage["delegation"] == "L1" && u["approved"] != true
	run := q.one(`SELECT coalesce((SELECT jsonb_strip_nulls(jsonb_build_object('reservation',reservation,'acceptance',acceptance,'context',context,
 'seconds',seconds,'cost',cost,'tokens',tokens,'dispatch',monitor->'Dispatch')) FROM dispatch_runs WHERE work_item_id=$1 AND released_at IS NULL FOR SHARE),'{}'::jsonb)`, item)
	c := q.dispatchCatalogView()
	c.discover(q, stage)
	q.output = object{"synthetic": true, "context": ctx}
	if run["reservation"] != nil {
		require(hash(run["context"]) == hash(ctx), 409)
		r := dispatchMap(run, "reservation")
		active := c.byInstance(r["instanceId"])
		require(active != nil && active["bound"] == true && hash(active["key"]) == hash(r["key"]), 403)
		q.output["decision"] = object{"state": "reserved", "reservation": run["reservation"]}
		if run["acceptance"] != nil {
			q.output["acceptance"] = run["acceptance"]
		}
		u["reconcile"] = true
	} else {
		prior := q.one(`SELECT coalesce((SELECT o.result->'decision' FROM operation_receipts o JOIN outbox_events e ON e.receipt_id=o.id
 WHERE o.action IN ('claimWorkItem','claimWorkItemV2') AND o.target_ref=$1 AND e.payload->'context'=$2::jsonb AND o.result#>>'{decision,state}' IN ('manual','queued')
 ORDER BY o.created_at DESC LIMIT 1),'{}'::jsonb)`, item, ctx)
		if prior["state"] != nil {
			q.output["decision"] = prior
		}
	}
	candidates := c.candidates(stage, u)
	q.output["candidates"] = candidates
	plans := map[string]*inputPlan{}
	stamps := object{}
	var first *inputPlan
	active := dispatchMap(run, "reservation")
	if active != nil {
		c.usage["tokens"] = amount(c.usage, "tokens") - amount(run, "tokens")
	}
	for _, candidate := range candidates {
		k := candidate["instanceId"].(string)
		if active != nil && active["instanceId"] != k {
			continue
		}
		src := c.byInstance(k)
		plan := q.planInputs(c, t, v, stage, src, u, refs)
		if active != nil {
			frozen := q.recordBody("context", active["contextVersionId"])
			if !q.lineage().snapshot(frozen) || hash(frozen["entries"], frozen["budget"]) != hash(plan.entries, plan.budget) {
				plan.block("stale_input")
			}
		}
		if first == nil {
			first = plan
		}
		plans[k] = plan
		stamps[k] = plan.body()
	}
	if active != nil {
		c.usage["tokens"] = amount(c.usage, "tokens") + amount(run, "tokens")
	}
	if first != nil && len(first.blockers) > 0 {
		q.output["contextBlockers"] = first.blockers
		reason := "business"
		if slices.Contains(first.blockers, "required_overflow") || slices.Contains(first.blockers, "budget_exhausted") {
			reason = "budget"
		}
		q.output["decision"] = object{"state": "manual", "reason": reason}
		delete(q.output, "acceptance")
	}
	require(run["reservation"] == nil || (run["dispatch"] != nil) == dispatchClaimV2(q.op), 409)
	q.tag(q.actor, q.roles, q.output, c.sources, c.settings, c.usage, c.skills, stage, u, stamps)
	if dispatchClaimV2(q.op) {
		q.projectDispatchClaim(item, run, c)
		q.tag(q.etag, q.output)
	}
	if q.r.Method != "GET" {
		require(q.eligibleStage(n), 409)
	}
	return &dispatchClaim{item, c, stage, ctx, u, run, candidates, v["state"].(string), plans}
}
func readAgentClaim(q *request) { q.claimView() }

func claimShape(m object, accept bool) {
	if accept {
		workflowFields(m, "synthetic expected acceptance", "")
		a := workflowObject(m["acceptance"])
		fields := "attemptId instanceId reservationId key state"
		if workflowEnum(a, "state", "accepted sent_unknown") == "accepted" {
			fields += " externalWorkId acceptanceVersion"
			sdlcString(a, "externalWorkId")
			sdlcPositive(a, "acceptanceVersion")
		}
		workflowFields(a, fields, "")
		sdlcID(a, "attemptId")
		sdlcID(a, "instanceId")
		sdlcID(a, "reservationId")
		catalogKey(a["key"])
	} else {
		workflowFields(m, "synthetic expected mode instanceId key", "")
		workflowEnum(m, "mode", "push pull manual")
		sdlcID(m, "instanceId")
		catalogKey(m["key"])
	}
	require(m["synthetic"] == true, 400)
	e := workflowObject(m["expected"])
	workflowFields(e, "ticket current", "")
	validateTicketVersion(e)
	validateExpected(object{"expected": e["current"]})
}

func (x *dispatchClaim) source(q *request, m object, mode string) object {
	key := dispatchMap(m, "key")
	s := x.catalog.sources[key["connectionId"].(string)]
	require(s != nil && s["bound"] == true && s["enabled"] == true, 403)
	require(hash(s["key"]) == hash(key) && dispatchMap(s, "instance")["instanceId"] == m["instanceId"], 412)
	g := dispatchMap(s, "permissions")
	require(dispatchMap(s, "definition")["approval"] == "approved" && g["dispatch"] == true && g["data"] == true && g["egress"] == true && dispatchMap(s, "instance")["status"] != "revoked", 403)
	if mode != "manual" {
		require(g[mode+"Session"] == q.session, 403)
		if mode != "accept" {
			require(dispatchMap(s, "adapter")["handshake"] == mode, 403)
		}
	}
	if mode != "accept" {
		require(x.stage["mode"] == "hybrid" || x.stage["mode"] == mode, 403)
	}
	require(hash(q.input["expected"]) == hash(x.context), 412)
	require(q.match != "", 428)
	return s
}

func claimWorkItem(q *request) {
	x := q.claimView()
	m := q.input
	claimShape(m, false)
	if x.run["reservation"] == nil {
		require(!q.deliveryHold(x.item), 409)
	}
	mode := m["mode"].(string)
	s := x.source(q, m, mode)
	blocked := q.output["contextBlockers"] != nil
	require(!blocked || x.run["reservation"] == nil, 409)
	if q.replay(x.item) {
		if dispatchClaimV2(q.op) {
			x.replayClaimV2(q)
		}
		require(!blocked || dispatchMap(q.output, "decision")["state"] == "manual", 409)
		return
	}
	require(x.run["reservation"] == nil && x.state == "waiting_agent", 409)
	busy, _, _ := q.itemExecution(x.item)
	require(!busy, 409)
	q.precondition()
	if blocked {
		decision := q.output["decision"]
		t := q.scopedItemTicket(x.item)
		reason := "必要輸入無法載入，請核對規範、來源與預算"
		q.exec("UPDATE work_items SET state='needs_help',waiting_reason=$1 WHERE id=$2", reason, x.item)
		v := q.projectItem(t, x.item, false)
		if len(q.activeDecisions(x.item)) == 0 {
			q.openDecision(t, x.item, dispatchMap(dispatchMap(v, "current"), "visit")["nodeId"].(string), "assistance", itemQuestion(v, reason), nil, false)
		}
		q.output = object{"decision": decision}
		q.recordWorkflow("agent.claim_decided", object{"context": x.context, "decision": decision}, "")
		return
	}
	v := x.catalog.evaluate(x.stage, s, x.usage)
	// Do not rank a Pull-only instance as an alternative Push target.
	if mode == "push" {
		for _, candidate := range x.candidates {
			if candidate["eligible"] != true {
				break
			}
			alt := x.catalog.byInstance(candidate["instanceId"])
			if dispatchMap(alt, "permissions")["pushSession"] != q.session || dispatchMap(alt, "adapter")["handshake"] != "push" {
				continue
			}
			if candidate["instanceId"] == m["instanceId"] {
				break
			}
			if v["eligible"] == true {
				require(false, 409)
			}
			if x.stage["autoReassign"] == true && slices.Equal(v["reasons"].([]string), []string{"offline"}) {
				s, v = alt, candidate
			}
			break
		}
	}
	decision := object{}
	if v["eligible"] == true {
		g := dispatchMap(s, "permissions")
		r := object{"runId": id(), "attemptId": id(), "reservationId": id(), "instanceId": v["instanceId"], "key": s["key"], "skillVersionIds": x.stage["skillVersionIds"]}
		plan := x.plans[v["instanceId"].(string)]
		require(plan != nil && len(plan.blockers) == 0, 409)
		r["contextVersionId"], r["ruleVersionIds"] = id(), plan.rules
		q.exec(`INSERT INTO dispatch_budget(organization_id) VALUES($1) ON CONFLICT DO NOTHING`, q.org)
		var ok bool
		check(q.row(`WITH charge AS (UPDATE dispatch_budget SET reserved=reserved+1,spent=spent+$1
 WHERE organization_id=$2 AND reserved<concurrency AND budget-spent>=$1 RETURNING 1) SELECT EXISTS(SELECT FROM charge)`, amount(g, "cost"), q.org).Scan(&ok))
		require(ok, 409)
		monitor := newMonitor(x.catalog.runPolicy(x.stage, x.usage), x.usage, q.user)
		if dispatchClaimV2(q.op) {
			x.bindDispatch(q, monitor, r, g)
		}
		q.exec(`INSERT INTO dispatch_runs(organization_id,workspace_id,id,work_item_id,instance_id,context,reservation,seconds,tokens,cost,monitor)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, q.org, q.ws, r["runId"], x.item, v["instanceId"], x.context, r, amount(monitor.Policy, "timeoutSeconds"), amount(g, "tokens"), amount(g, "cost"), monitor)
		plan.save(q, r, x.context, 1, r["contextVersionId"])
		decision = object{"state": "reserved", "reservation": r}
	} else {
		reason := v["reasons"].([]string)[0]
		state := "manual"
		if reason == "capacity" || reason == "timeout" {
			state = "queued"
		} else if x.candidates[0]["eligible"] != true {
			q.exec("UPDATE work_items SET state='needs_help',waiting_reason=$1 WHERE id=$2", "代理需人工處理 "+reason, x.item)
		}
		decision = object{"state": state, "reason": reason}
	}
	q.output = object{"decision": decision}
	if dispatchClaimV2(q.op) && decision["state"] == "reserved" {
		q.projectDispatchClaim(x.item, x.run, x.catalog)
	}
	// Receipts are actor-scoped. Only the live bound session may see the lease.
	lease := q.output["leaseId"]
	delete(q.output, "leaseId")
	q.recordWorkflow("agent.claim_decided", object{"context": x.context, "decision": decision}, "")
	if lease != nil {
		q.output["leaseId"] = lease
	}
}

func confirmAgentAcceptance(q *request) {
	x := q.claimView()
	if dispatchClaimV2(q.op) {
		acceptanceShapeV2(q.input)
	} else {
		claimShape(q.input, true)
	}
	a := dispatchMap(q.input, "acceptance")
	s := x.source(q, a, "accept")
	r := dispatchMap(x.run, "reservation")
	for _, k := range []string{"instanceId", "attemptId", "reservationId", "key"} {
		require(hash(r[k]) == hash(a[k]), 409)
	}
	require(!slices.Contains(stringList(dispatchMap(s, "permissions")["notSentReservationIds"]), r["reservationId"].(string)), 409)
	require(q.output["contextBlockers"] == nil, 409)
	if dispatchClaimV2(q.op) {
		x.checkAcceptanceV2(q, a, r)
	}
	if dispatchClaimV2(q.op) && x.run["acceptance"] != nil && (dispatchMap(x.run, "acceptance")["state"] == "accepted" || a["state"] == "sent_unknown") {
		require(hash(a) == hash(x.run["acceptance"]) && q.replay(x.item), 409)
		return
	}
	if q.dispatchReplay(x.item) {
		return
	}
	prior := dispatchMap(x.run, "acceptance")
	require(prior == nil || prior["state"] == "sent_unknown" && a["state"] == "accepted" && dispatchMap(s, "adapter")["query"] == true, 409)
	// Re-evaluate with this reservation credited back, never charge twice.
	i, g := dispatchMap(s, "instance"), dispatchMap(s, "permissions")
	require(amount(g, "tokens") == amount(x.run, "tokens") && amount(g, "cost") == amount(x.run, "cost"), 409)
	i["reserved"] = amount(i, "reserved") - 1
	u := x.catalog.usage
	for _, k := range []string{"reserved", "workspace"} {
		u[k] = amount(u, k) - 1
	}
	for _, k := range []string{"cost", "tokens"} {
		u[k] = amount(u, k) - amount(x.run, k)
	}
	u["spent"] = amount(u, "spent") - amount(x.run, "cost")
	x.usage["attempts"] = amount(x.usage, "attempts") - 1
	for _, k := range []string{"cost", "seconds"} {
		x.usage[k] = amount(x.usage, k) - amount(x.run, k)
	}
	x.usage["reconcile"] = false
	require(x.catalog.evaluate(x.stage, s, x.usage)["eligible"] == true, 409)
	var m runMonitor
	check(q.row("SELECT monitor FROM dispatch_runs WHERE id=$1 FOR UPDATE", r["runId"]).Scan(&m))
	m.Revision++
	if a["state"] == "accepted" {
		m.Policy = x.catalog.runPolicy(x.stage, x.usage)
		m.Policy["timeoutSeconds"] = min(amount(m.Policy, "timeoutSeconds"), amount(x.run, "seconds"))
		var prior runMonitor
		check(q.row("SELECT coalesce((SELECT monitor FROM dispatch_runs WHERE work_item_id=$1 AND released_at IS NOT NULL AND acceptance IS NOT NULL ORDER BY released_at DESC LIMIT 1),'{}'::jsonb)", x.item).Scan(&prior))
		if prior.Usage != nil {
			for _, k := range []string{"tokens", "costMicros", "sameErrors", "unchangedFailures", "roundTrips", "toolCalls", "retries"} {
				if prior.Usage[k] != nil {
					m.Usage[k] = prior.Usage[k]
				}
			}
			m.Errors, m.Artifact, m.Failure, m.Stage, m.Previous = prior.Errors, prior.Artifact, prior.Failure, prior.Stage, prior.Previous
		}
		code, _ := m.limit()
		require(code == "", 409)
		m.AdapterUser = q.user
		now := q.runTime()
		lease := m.Lease
		m.accept(now, q.session)
		if m.Dispatch != nil {
			require(now.Before(m.Dispatch.Until), 409)
			m.Lease = lease
		}
		m.Notification = ""
	} else {
		m.State = "sent_unknown"
		m.notify(q.runTime(), "reconciliation_required")
	}
	q.exec("UPDATE dispatch_runs SET acceptance=$1,monitor=$3 WHERE id=$2 AND released_at IS NULL", a, r["runId"], m)
	if a["state"] == "accepted" {
		q.exec("UPDATE work_items SET state='agent_running',waiting_reason=NULL WHERE id=$1", x.item)
	} else {
		reason := "受理結果不明，待人工查核"
		if dispatchMap(s, "adapter")["query"] == true {
			reason = "受理結果不明，待轉接器查詢"
		}
		q.exec("UPDATE work_items SET state='reconciliation_required',waiting_reason=$1 WHERE id=$2", reason, x.item)
	}
	q.output = object{"acceptance": a}
	q.recordWorkflow("agent.acceptance_recorded", object{"context": x.context, "attemptId": a["attemptId"], "state": a["state"]}, "")
}

// Only an explicit proof from the original trusted binding can release an
// unsent hold. The surrounding control operation records the audit and event.
func (q *request) releaseUnsent(item string) {
	q.exec(`WITH released AS (
 UPDATE dispatch_runs r SET released_at=clock_timestamp() FROM dispatch_sources s
 WHERE r.work_item_id=$1 AND r.acceptance IS NULL AND r.released_at IS NULL
 AND s.id::text=r.reservation#>>'{key,connectionId}'
 AND s.binding_version::text=r.reservation#>>'{key,bindingVersion}'
 AND s.instance->>'instanceId'=r.instance_id::text
 AND s.permissions->'notSentReservationIds' ? (r.reservation->>'reservationId')
 RETURNING r.organization_id,r.cost)
 UPDATE dispatch_budget b SET reserved=reserved-1,spent=spent-r.cost
 FROM released r WHERE b.organization_id=r.organization_id`, item)
}

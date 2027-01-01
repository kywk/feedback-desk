package api

import (
	"slices"
	"time"
	"unicode/utf8"

	"airedale/internal/automation"
)

func validateItemAction(m object) string {
	validateTicketVersion(m)
	validateExpected(m)
	size := 4
	if ref, ok := m["decision"].(object); ok {
		validateRef(ref)
		size++
	}
	if m["evidenceIds"] != nil {
		require(m["action"] == "supplement" || m["action"] == "request_evidence", 400)
		sdlcIDs(m, "evidenceIds")
		size++
	}
	require(len(m) == size, 400)
	action := sdlcString(m, "action")
	text := func(o object, k string) { require(utf8.RuneCountInString(sdlcString(o, k)) <= 4000, 400) }
	switch action {
	case "assign", "choose", "supplement", "request_evidence", "return_ai":
		require(m["decision"] != nil || action == "return_ai", 400)
		switch action {
		case "assign":
			target, _ := m["assignee"].(object)
			validateTarget(target)
		case "choose":
			text(m, "option")
		default:
			text(m, "reason")
		}
	case "help":
		require(m["decision"] == nil, 400)
		h, _ := m["help"].(object)
		validateHelp(h)
	case "submit":
		require(m["decision"] == nil, 400)
		r, _ := m["result"].(object)
		text(r, "summary")
		for k := range r {
			switch k {
			case "summary":
			case "changes", "tests":
				text(r, k)
			case "evidenceIds":
				sdlcIDs(r, k)
			default:
				require(false, 400)
			}
		}
	case "answer":
		text(m, "answer")
	case "pause", "takeover", "terminate", "resume", "reconcile":
		text(m, "reason")
	default:
		require(false, 400)
	}
	return action
}

func (q *request) itemExecution(item string) (busy, stopping, unknown bool) {
	if q.board != nil {
		r := q.board.items[item]
		return r.busy, r.stopping, r.unknown
	}
	check(q.row("SELECT x.* FROM (SELECT $1::uuid AS id) w CROSS JOIN LATERAL ("+executionSQL+") x", item).Scan(&busy, &stopping, &unknown))
	return
}

func (q *request) itemActions(t itemTicket, item string, v object, blocked, ready, submitted bool, assignee string) {
	busy, stopping, unknown := q.itemExecution(item)
	steps, actions, warnings := []object{}, []string{}, []string{}
	state := v["state"].(string)
	if stopping || state == "stopping" {
		warnings = append(warnings, "stop_unconfirmed")
	}
	if unknown || state == "reconciliation_required" {
		warnings = append(warnings, "result_unknown")
	}
	pending := len(warnings) > 0
	if state == "needs_help" || t.help {
		warnings = append(warnings, "needs_help")
	}
	current := v["current"].(object)
	n := t.flow.Node(current["visit"].(object)["nodeId"].(string))
	eligible := state == "completed" || q.eligibleStage(n)
	if state != "completed" {
		if t.overdue {
			warnings = append(warnings, "overdue")
		}
		if !eligible || !t.writable || blocked || !ready || state == "paused" || state == "failed" {
			warnings = append(warnings, "blocked")
		}
	}
	v["warnings"], v["summary"] = warnings, v["title"]
	v["nextStep"] = "等待處理"
	if reason, ok := v["waitingReason"].(string); ok {
		v["waitingFor"], v["nextStep"] = reason, reason
	}
	if state == "completed" {
		v["nextStep"] = "查看原單交付進度"
	}
	if pending {
		v["nextStep"] = "查核執行及停止證據"
	}
	authorized := q.kind == "session" && q.editor() && (assignee == "" || assignee == q.user)
	switch {
	case !authorized:
	case pending:
		actions = append(actions, "reconcile")
	case !t.writable || !ready || state == "completed" || blocked && state != "paused":
	case !eligible:
		v["nextStep"] = "階段資格已失效，需重新驗證流程"
		actions = append(actions, "terminate")
		if v["processor"] == "ai" && t.flow.Node(n.Processor.ManualNodeID).Human() {
			actions = append(actions, "takeover")
		}
	case state == "paused":
		if !busy {
			actions = append(actions, "resume")
		}
		actions = append(actions, "terminate")
	default:
		actions = append(actions, "pause", "terminate", "takeover")
		if !busy && v["processor"] == "human" && n.Human() && slices.Contains(q.roles, n.Processor.Role) && (state == "waiting_human" || state == "human_running" || state == "needs_help") {
			detail := q.itemHistory(item)
			q.projectHistory(t, v, detail)
			x, _, inputs := q.itemFacts(t, v, detail)
			x.Submitted = x.Submitted && submitted
			if !inputs {
				v["warnings"] = append(warnings, "blocked")
				v["nextStep"] = "等待有效輸入或階段資格"
			} else {
				actions = append(actions, "submit", "answer")
				v["nextStep"] = "提交人工成果"
				if state != "needs_help" {
					steps = q.steps(t, item, v, detail, x)
					if submitted {
						v["nextStep"] = "核對成果後移轉"
					}
					if len(steps) > 0 {
						actions = append(actions, "transition")
					}
				}
			}
		}
	}
	v["nextSteps"], v["allowedActions"] = steps, actions
}

func recordDecision(detail, current object, action, reason string) {
	detail["decisions"] = append(detail["decisions"].([]any), object{"visitId": current["visit"].(object)["visitId"], "action": action, "reason": reason, "at": time.Now().UTC()})
}

const itemEvidenceSQL = ` FROM attachments a JOIN objects o ON o.id=a.object_id
 WHERE a.draft_id IS NULL AND o.state='available' AND o.deleted_at IS NULL AND o.expires_at IS NULL`

func (q *request) itemHistory(item string) object {
	if q.board != nil {
		return q.board.items[item].history()
	}
	return q.one("SELECT manual_detail FROM work_items WHERE id=$1", item)
}

// Retention and message visibility can change after submission. Redact both
// copies of the reference without rewriting the original record on a read.
func (q *request) projectHistory(t itemTicket, v, detail object) {
	var visible map[string]bool
	filter := func(m object) bool {
		ids, _ := m["evidenceIds"].([]any)
		if len(ids) == 0 {
			return true
		}
		if visible == nil {
			if q.board != nil {
				visible = q.board.evidence[t.id]
			} else {
				visible = map[string]bool{}
				for _, id := range collect[string](q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1", t.id) {
					visible[id] = true
				}
			}
		}
		kept := slices.DeleteFunc(ids, func(raw any) bool { return !visible[raw.(string)] })
		m["evidenceIds"] = kept
		return len(kept) == len(ids)
	}
	for _, raw := range detail["results"].([]any) {
		r := raw.(object)
		parent := r["ticket"].(object)
		if !q.lineage().result(r) || !filter(r["result"].(object)) || parent["inputRevision"] != t.version["inputRevision"] || parent["round"] != t.version["round"] || r["current"].(object)["inputRevision"] != v["current"].(object)["inputRevision"] {
			r["valid"] = false
		}
	}
	for _, raw := range detail["runs"].([]any) {
		filter(raw.(object))
	}
}

func (q *request) saveDetail(item string, detail object) {
	q.exec("UPDATE work_items SET manual_detail=$2 WHERE id=$1", item, detail)
}

func (q *request) submitResult(detail, current, ticket, event object) {
	now, runID := time.Now().UTC(), id()
	visit := current["visit"].(object)["visitId"]
	run := object{"runId": runID, "processor": "human", "actor": q.user, "visitId": visit, "startedAt": now, "endedAt": now}
	result := q.input["result"].(object)
	if ids, ok := result["evidenceIds"].([]string); ok {
		run["evidenceIds"] = ids
	}
	results := detail["results"].([]any)
	version := object{"resultId": id(), "revision": 1}
	for _, raw := range results {
		prior := raw.(object)
		if prior["current"].(object)["visit"].(object)["visitId"] == visit {
			prior["valid"] = false
			old := prior["version"].(object)
			version = object{"resultId": old["resultId"], "revision": old["revision"].(float64) + 1}
		}
	}
	detail["runs"] = append(detail["runs"].([]any), run)
	detail["results"] = append(results, object{"version": version, "ticket": ticket, "current": current, "runId": runID, "authorId": q.user, "submittedAt": now, "result": result, "valid": true})
	event["version"], event["runId"] = version, runID
}

func (q *request) controlItemTasks(item string, reconcile bool) bool {
	if !reconcile {
		q.releaseUnsent(item)
		q.stopDispatch(item)
	}
	if reconcile {
		var expired bool
		check(q.row(`SELECT EXISTS(SELECT FROM task_attempts a JOIN tasks k ON k.id=a.task_id WHERE k.work_item_id=$1 AND a.phase IN ('running','claimed') AND a.lease_until<=clock_timestamp())`, item).Scan(&expired))
		if expired {
			q.exec("UPDATE work_items SET control_version=control_version+1,write_blocked=true WHERE id=$1", item)
			q.controlItemTasks(item, false)
			q.fenceDependants(item)
		}
		for _, attempt := range collect[string](q, `SELECT a.id FROM task_attempts a JOIN tasks k ON k.id=a.task_id WHERE k.work_item_id=$1 AND a.phase IN ('stopping','committed_unacked','sent_unknown') ORDER BY k.id`, item) {
			check(automation.Reconcile(q.ctx, q.tx, q.org, q.ws, attempt))
		}
	} else {
		for _, task := range collect[string](q, "SELECT id FROM tasks WHERE work_item_id=$1 ORDER BY id", item) {
			check(automation.CancelTask(q.ctx, q.tx, q.org, q.ws, task))
		}
	}
	busy, _, _ := q.itemExecution(item)
	if reconcile && !busy {
		// No attempt is not proof that a previously unknown result was resolved.
		var confirmed bool
		check(q.row(`SELECT EXISTS(SELECT FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id WHERE i.id=$1 AND r.released_at IS NOT NULL AND r.monitor#>>'{Stop,state}'='stopped' AND r.context#>>'{current,visit,visitId}'=i.current_visit_id::text) OR EXISTS(SELECT FROM work_items i JOIN tasks k ON k.work_item_id=i.id AND k.visit_id=i.current_visit_id
 JOIN task_attempts a ON a.task_id=k.id WHERE i.id=$1 AND a.phase IN ('completed','not_sent','released'))`, item).Scan(&confirmed))
		return !confirmed
	}
	return busy
}

// Only follow blocked dependency edges. A satisfied alternative in an
// any-join isolates that branch from the intervention.
func (q *request) fenceDependants(item string) {
	ids := collect[string](q, blockedItems, item)
	for _, dep := range ids {
		var state string
		check(q.row("SELECT state FROM work_items WHERE id=$1 FOR UPDATE", dep).Scan(&state))
		q.retireDecision(dep)
		q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", dep)
		if q.controlItemTasks(dep, false) {
			q.exec(`UPDATE work_items SET state='stopping',waiting_reason='等待停止與釋放證據',
 write_blocked=true,control_version=control_version+1 WHERE id=$1`, dep)
		} else if state != "paused" && state != "failed" && state != "stopping" && state != "reconciliation_required" {
			q.exec(`UPDATE work_items SET state='waiting_dependency',waiting_reason='等待前置項目完成' WHERE id=$1`, dep)
		}
	}
}

func actOnWorkItem(q *request) {
	item := q.r.PathValue("id")
	t := q.itemTicket(item)
	v := q.itemView(t, item)
	action := validateItemAction(actionInput(q))
	require(q.match != "", 428)
	if v["assignee"] != nil && v["assignee"] != q.user {
		require(q.input["decision"] != nil && (action == "answer" || action == "choose" || action == "supplement" || action == "request_evidence") && (slices.Contains(v["allowedActions"].([]string), action) || slices.Contains(v["decisionActions"].([]string), action)), 403)
	}
	if action == "submit" {
		ids, _ := q.input["result"].(object)["evidenceIds"].([]string)
		q.evidence(t, ids)
	}
	if action == "help" {
		q.evidence(t, q.input["help"].(object)["evidenceIds"].([]string))
	}
	if ids, ok := q.input["evidenceIds"].([]string); ok {
		q.evidence(t, ids)
	}
	if q.replayItem(t, item) {
		return
	}
	q.precondition()
	current := v["current"].(object)
	require(hash(q.input["ticket"], q.input["expected"]) == hash(t.version, current), 412)
	ds := q.activeDecisions(item)
	var d object
	if ref, ok := q.input["decision"].(object); ok {
		for _, candidate := range ds {
			if candidate["id"] == ref["decisionId"] {
				d = candidate
			}
		}
	} else if len(ds) > 0 {
		require(len(ds) == 1, 412)
		d = ds[0]
	}
	if q.input["decision"] != nil || d != nil && (d["taken"] != true || action == "reconcile" || action == "return_ai") {
		require(d != nil && hash(q.input["decision"]) == hash(decisionRef(d)), 412)
	}
	require(slices.Contains(v["allowedActions"].([]string), action) || slices.Contains(v["decisionActions"].([]string), action), 409)
	if len(ds) > 1 {
		// The card is a union of actions, never permission for another decision.
		view := q.decisionView(t, v, d)
		allowed := view["allowedActions"].([]string)
		if view["summary"].(object)["state"] == "invalidated" && action == "takeover" {
			allowed = []string{"takeover"}
		}
		require(slices.Contains(allowed, action) && !(action == "request_evidence" && d["policy"].(object)["approval"] != nil), 409)
	}
	freezeActionFeedback(q, item)
	event := object{"action": action}
	if q.decisionAction(t, item, action, v, d, event) {
		q.finishItem(t, item, "work_item.acted", event)
		return
	}
	source := current["visit"].(object)["nodeId"].(string)
	stage := t.flow.Node(source)
	var opening, kind string
	var question, result object
	keepTakeover := d != nil && d["taken"] == true && (action == "answer" || action == "submit" && !requiresApproval(stage) || action == "pause" || action == "resume")
	if action != "reconcile" && !keepTakeover {
		q.retireDecision(item)
	}
	detail := q.itemHistory(item)
	state, reason, blocked := "human_running", "", false
	if action == "submit" {
		q.projectHistory(t, v, detail)
		_, refs, ok := q.itemFacts(t, v, detail)
		detail = q.itemHistory(item)
		require(ok, 409)
		var replaced []object
		for _, raw := range detail["results"].([]any) {
			r := raw.(object)
			if r["valid"] == true && r["current"].(object)["visit"].(object)["visitId"] == current["visit"].(object)["visitId"] {
				replaced = append(replaced, r["version"].(object))
			}
		}
		q.invalidateReferences(t, item, replaced)
		q.submitResult(detail, current, t.version, event)
		if stage.Human() && *stage.Processor.ApprovalRequired {
			state, reason = "waiting_approval", "等待人工核准"
			opening, kind = source, "approval"
			results := asList(detail["results"])
			result = results[len(results)-1].(object)
			question = itemQuestion(v, reason)
			if ids := q.input["result"].(object)["evidenceIds"]; ids != nil {
				question["evidenceIds"] = ids
			}
		}
		if len(refs) > 0 {
			results := detail["results"].([]any)
			results[len(results)-1].(object)["upstreamResults"] = refs
		}
	} else if action != "reconcile" {
		key := "reason"
		if action == "answer" {
			key = "answer"
		}
		recordDecision(detail, current, action, q.input[key].(string))
	}
	switch action {
	case "pause", "terminate", "takeover", "reconcile":
		if action != "reconcile" {
			q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", item)
		}
		busy := q.controlItemTasks(item, action == "reconcile")
		if action != "reconcile" {
			q.fenceDependants(item)
		}
		intent := action
		if action == "reconcile" {
			intent = "pause"
			decisions := detail["decisions"].([]any)
			if len(decisions) > 0 {
				intent, _ = decisions[len(decisions)-1].(object)["action"].(string)
			}
		}
		if action == "reconcile" && d != nil {
			if busy {
				q.changeDecision(d, "checking", action, q.input["reason"], nil)
				q.finishItem(t, item, "work_item.acted", event)
				return
			}
			require(t.writable && hash(d["binding"].(object)["ticket"], d["binding"].(object)["current"]) == hash(t.version, current), 412)
			q.changeDecision(d, "pending", action, q.input["reason"], nil)
			intent = "help"
			if d["taken"] == true {
				intent = "takeover"
			}
			opening, kind, question = d["sourceNodeId"].(string), "assistance", d["help"].(object)
		}
		if intent == "takeover" && v["processor"] == "ai" {
			opening, kind = source, "takeover"
			if question == nil {
				question = itemQuestion(v, q.input["reason"].(string))
			}
		}
		switch {
		case busy:
			state, reason, blocked = "stopping", "等待停止與釋放證據", true
		case intent == "help" && t.writable:
			n := q.questionStage(t, item, v, detail, opening)
			if n.NodeID != source {
				q.moveStage(t, item, n)
			}
			state, reason = "needs_help", question["question"].(string)
		case intent == "terminate" || detail["_stopAfterJoin"] == true:
			state, reason, blocked = "failed", "已終止", true
		case intent == "takeover" && t.writable && v["processor"] == "ai":
			n := t.flow.Node(current["visit"].(object)["nodeId"].(string))
			manual := t.flow.Node(n.Processor.ManualNodeID)
			require(manual.Human() && q.eligibleStage(manual) && slices.Contains(q.roles, manual.Processor.Role), 409)
			q.moveStage(t, item, manual)
		case intent == "takeover" && t.writable && v["processor"] == "human":
		default:
			state, reason, blocked = "paused", "已暫停", true
		}
		if action == "terminate" || action == "takeover" {
			node := current["visit"].(object)["nodeId"].(string)
			q.invalidateReferences(t, item, returnSeeds(detail, node))
		}
	case "resume":
		state, reason = "waiting_human", "等待人工處理"
		if v["processor"] == "ai" {
			state, reason = "waiting_agent", "等待代理處理"
		}
	}
	q.saveDetail(item, detail)
	q.exec(`UPDATE work_items SET control_version=control_version+1,state=$2,waiting_reason=nullif($3,''),write_blocked=$4,
 assignee_id=CASE WHEN $5 THEN $6::uuid ELSE assignee_id END WHERE id=$1`, item, state, reason, blocked, action == "takeover", q.member)
	if keepTakeover {
		if action == "answer" || action == "resume" {
			why := q.input["reason"]
			if action == "answer" {
				why = q.input["answer"]
			}
			q.changeDecision(d, "pending", action, why, nil)
		} else {
			q.exec("UPDATE decisions SET revision=revision+1 WHERE id=$1", d["id"])
		}
	}
	if action == "reconcile" && d != nil || keepTakeover {
		fresh := q.one(`SELECT jsonb_build_object('workItemId',i.id,'inputRevision',i.input_revision,'controlVersion',i.control_version,
 'visit',jsonb_build_object('visitId',v.id,'nodeId',v.node_id,'sequence',v.sequence,'enteredAt',v.entered_at))
 FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id WHERE i.id=$1`, item)
		q.exec("UPDATE decisions SET confirmed_current=$2 WHERE id=$1", d["id"], fresh)
		event["decision"] = decisionRef(q.findDecision(item, "id", d["id"]))
	} else if opening != "" {
		if result != nil {
			results := asList(q.itemHistory(item)["results"])
			result = results[len(results)-1].(object)
		}
		event["decision"] = q.openDecision(t, item, opening, kind, question, result, state == "stopping")
	}
	q.finishItem(t, item, "work_item.acted", event)
}

const executionSQL = `SELECT count(*)>0 OR EXISTS(SELECT FROM dispatch_runs WHERE work_item_id=w.id AND released_at IS NULL), count(*) FILTER(WHERE a.phase='stopping')>0,
 EXISTS(SELECT FROM dispatch_runs WHERE work_item_id=w.id AND released_at IS NULL AND acceptance->>'state'='sent_unknown') OR
 count(*) FILTER(WHERE a.phase IN ('sent_unknown','committed_unacked') OR a.phase IN ('claimed','running') AND a.lease_until<=clock_timestamp())>0
 FROM tasks k LEFT JOIN task_attempts a ON a.task_id=k.id
 WHERE k.work_item_id=w.id AND ((a.id IS NULL AND NOT k.write_blocked) OR a.phase NOT IN ('completed','not_sent','released'))`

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
	require(len(m) == 4, 400)
	action := sdlcString(m, "action")
	text := func(o object, k string) { require(utf8.RuneCountInString(sdlcString(o, k)) <= 4000, 400) }
	switch action {
	case "submit":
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
	check(q.row(`SELECT count(*)>0, count(*) FILTER(WHERE a.phase='stopping')>0,
 count(*) FILTER(WHERE a.phase IN ('sent_unknown','committed_unacked'))>0
 FROM tasks k LEFT JOIN task_attempts a ON a.task_id=k.id
 WHERE k.work_item_id=$1 AND ((a.id IS NULL AND NOT k.write_blocked) OR a.phase NOT IN ('completed','not_sent','released'))`, item).Scan(&busy, &stopping, &unknown))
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
			visible = map[string]bool{}
			for _, id := range collect[string](q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1", t.id) {
				visible[id] = true
			}
		}
		kept := slices.DeleteFunc(ids, func(raw any) bool { return !visible[raw.(string)] })
		m["evidenceIds"] = kept
		return len(kept) == len(ids)
	}
	for _, raw := range detail["results"].([]any) {
		r := raw.(object)
		parent := r["ticket"].(object)
		if !filter(r["result"].(object)) || parent["inputRevision"] != t.version["inputRevision"] || parent["round"] != t.version["round"] || r["current"].(object)["inputRevision"] != v["current"].(object)["inputRevision"] {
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
	if reconcile {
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
		check(q.row(`SELECT EXISTS(SELECT FROM work_items i JOIN tasks k ON k.work_item_id=i.id AND k.visit_id=i.current_visit_id
 JOIN task_attempts a ON a.task_id=k.id WHERE i.id=$1 AND a.phase IN ('completed','not_sent','released'))`, item).Scan(&confirmed))
		return !confirmed
	}
	return busy
}

// Only follow blocked dependency edges. A satisfied alternative in an
// any-join isolates that branch from the intervention.
func (q *request) fenceDependants(item string) {
	ids := collect[string](q, `WITH RECURSIVE affected(id) AS (
 SELECT $1::uuid
 UNION
 SELECT i.id FROM affected a JOIN item_dependencies d ON d.depends_on_id=a.id
 JOIN work_items i ON i.id=d.work_item_id
 WHERE i.state<>'completed' AND (i.dependency_mode='all' OR NOT EXISTS (
 SELECT FROM item_dependencies other JOIN work_items p ON p.id=other.depends_on_id
 WHERE other.work_item_id=i.id AND p.state='completed' AND NOT p.write_blocked)))
 SELECT id FROM affected WHERE id<>$1 ORDER BY id`, item)
	for _, dep := range ids {
		var state string
		check(q.row("SELECT state FROM work_items WHERE id=$1 FOR UPDATE", dep).Scan(&state))
		if q.controlItemTasks(dep, false) {
			q.exec(`UPDATE work_items SET state='stopping',waiting_reason='等待停止與釋放證據',
 write_blocked=true,control_version=control_version+1 WHERE id=$1`, dep)
		} else if state == "paused" || state == "failed" || state == "stopping" || state == "reconciliation_required" {
			q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", dep)
		} else {
			q.exec(`UPDATE work_items SET state='waiting_dependency',waiting_reason='等待前置項目完成',
 control_version=control_version+1 WHERE id=$1`, dep)
		}
	}
}

func actOnWorkItem(q *request) {
	item := q.r.PathValue("id")
	t := q.itemTicket(item)
	v := q.itemView(t, item)
	action := validateItemAction(q.input)
	require(q.match != "", 428)
	require(v["assignee"] == nil || v["assignee"] == q.user, 403)
	if action == "submit" {
		ids, _ := q.input["result"].(object)["evidenceIds"].([]string)
		if len(ids) > 0 {
			visible := collect[string](q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1 AND a.id=ANY($2::uuid[]) ORDER BY a.id FOR SHARE OF a,o", t.id, ids)
			require(len(visible) == len(ids), 404)
		}
	}
	if q.replayItem(t, item) {
		return
	}
	q.precondition()
	current := v["current"].(object)
	require(hash(q.input["ticket"], q.input["expected"]) == hash(t.version, current), 412)
	require(slices.Contains(v["allowedActions"].([]string), action), 409)
	event := object{"action": action}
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
		switch {
		case busy:
			state, reason, blocked = "stopping", "等待停止與釋放證據", true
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
	q.finishItem(t, item, "work_item.acted", event)
}

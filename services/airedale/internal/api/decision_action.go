package api

import (
	"slices"
	"time"
	"unicode/utf8"

	"airedale/internal/flow"
)

func validateTarget(target object) {
	switch target["type"] {
	case "person", "group", "repository_maintainer":
		require(len(target) == 2, 400)
		sdlcID(target, "id")
	case "role":
		require(len(target) == 2, 400)
		deliveryText(target, "role")
	case "ticket_owner", "item_owner", "agent_owner", "reporter", "workspace_admin":
		require(len(target) == 1, 400)
	default:
		require(false, 400)
	}
}

func validateHelp(h object) {
	require(len(h) == 7, 400)
	for _, k := range []string{"background", "question", "suggestion", "impact"} {
		deliveryText(h, k)
	}
	sdlcIDs(h, "waitingItemIds")
	sdlcIDs(h, "evidenceIds")
	options, ok := h["options"].([]string)
	require(ok, 400)
	for i, o := range options {
		require(utf8.RuneCountInString(o) <= 4000 && !slices.Contains(options[:i], o), 400)
	}
}

func (q *request) evidence(t itemTicket, ids []string) {
	if len(ids) > 0 {
		visible := collect[string](q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1 AND a.id=ANY($2::uuid[]) ORDER BY a.id FOR SHARE OF a,o", t.id, ids)
		require(len(visible) == len(ids), 404)
	}
}

func (q *request) decisionActions(t itemTicket, item string, v object, full bool) {
	actions := v["allowedActions"].([]string)
	extra := []string{}
	ds := q.activeDecisions(item)
	if len(ds) == 0 {
		if slices.Contains(actions, "pause") && v["state"] != "waiting_approval" {
			extra = append(extra, "help")
		}
	}
	summaries := []object{}
	for i, d := range ds {
		view := q.decisionView(t, v, d)
		summary := view["summary"].(object)
		if summary["overdue"] == true && !slices.Contains(v["warnings"].([]string), "overdue") {
			v["warnings"] = append(v["warnings"].([]string), "overdue")
		}
		if full && v["detail"] != nil {
			summaries = append(summaries, summary)
			v["detail"].(object)["pendingDecisions"] = summaries
		}
		allowed := view["allowedActions"].([]string)
		if len(ds) > 1 || d["taken"] != true || d["state"] == "checking" {
			if i == 0 {
				actions = []string{}
			}
			v["nextSteps"] = []object{}
		} else {
			steps := slices.DeleteFunc(v["nextSteps"].([]object), func(s object) bool {
				target := t.flow.Node(s["targetNodeId"].(string))
				return !target.Human() && target.Kind != "end"
			})
			v["nextSteps"] = steps
			actions = slices.DeleteFunc(actions, func(a string) bool { return a == "takeover" || a == "transition" && len(steps) == 0 })
		}
		if q.board != nil {
			q.board.addDecision(q, v, d, view)
		}
		for _, a := range allowed {
			if slices.Contains(actions, a) || slices.Contains(extra, a) || len(ds) > 1 && a == "return_ai" {
				continue
			}
			switch a {
			case "answer", "takeover", "reconcile":
				actions = append(actions, a)
			case "assign", "choose", "supplement", "return_ai":
				extra = append(extra, a)
			case "request_evidence":
				if view["approval"] == nil {
					extra = append(extra, a)
				}
			}
		}
		if summary["state"] == "invalidated" && t.writable && q.editor() && q.kind == "session" && (v["assignee"] == nil || v["assignee"] == q.user) {
			if !slices.Contains(actions, "takeover") {
				actions = append(actions, "takeover")
			}
		}
	}
	if slices.Contains(v["warnings"].([]string), "stop_unconfirmed") || slices.Contains(v["warnings"].([]string), "result_unknown") {
		actions = slices.DeleteFunc(actions, func(a string) bool { return a != "reconcile" })
		extra = []string{}
		v["nextSteps"] = []object{}
	}
	v["allowedActions"], v["decisionActions"] = actions, extra
}

func (q *request) questionStage(t itemTicket, item string, v, detail object, source string) flow.Node {
	n := t.flow.Node(source)
	x, _, _ := q.itemFacts(t, v, detail)
	if edges := t.flow.Select(source, "help", x); len(edges) == 1 {
		n = t.flow.Resolve(edges[0].To, x)
	} else if n.Processor.Type == "ai" {
		n = t.flow.Node(n.Processor.ExceptionNodeID)
	}
	require(n.Human() && q.eligibleStage(n), 409)
	return n
}

func (q *request) decisionAction(t itemTicket, item, action string, v, d, event object) bool {
	current := v["current"].(object)
	source := current["visit"].(object)["nodeId"].(string)
	reason := q.input["reason"]
	state := "pending"
	var owner any
	switch action {
	case "help":
		h := q.input["help"].(object)
		affected := collect[string](q, blockedItems, item)
		for _, k := range h["waitingItemIds"].([]string) {
			require(slices.Contains(affected, k), 409)
		}
		n := q.questionStage(t, item, v, q.itemHistory(item), source)
		q.retireDecision(item)
		q.exec("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", item)
		q.fenceDependants(item)
		busy := q.controlItemTasks(item, false)
		if busy {
			q.exec("UPDATE work_items SET state='stopping',write_blocked=true,control_version=control_version+1,waiting_reason='等待停止與釋放證據' WHERE id=$1", item)
		} else {
			if n.NodeID != source {
				q.moveStage(t, item, n)
			}
			q.exec("UPDATE work_items SET state='needs_help',waiting_reason=$2 WHERE id=$1", item, h["question"])
		}
		event["decision"] = q.openDecision(t, item, source, "assistance", h, nil, busy)
		return true
	case "assign":
		target := q.input["assignee"].(object)
		if len(q.decisionCandidates(item, target, d["policy"].(object)["approval"] != nil)) == 0 {
			target = object{"type": "group", "id": d["policy"].(object)["fallbackGroupId"]}
		}
		owner, reason = target, "轉派人工決策"
	case "choose", "answer":
		if d == nil || d["taken"] == true {
			return false
		}
		reason = q.input["answer"]
		if action == "choose" {
			reason = q.input["option"]
			require(slices.Contains(stringList(d["help"].(object)["options"]), reason.(string)), 409)
		}
		detail := q.itemHistory(item)
		recordDecision(detail, current, "answer", reason.(string))
		q.saveDetail(item, detail)
		x, _, ready := q.itemFacts(t, v, detail)
		require(ready, 409)
		if len(q.activeDecisions(item)) > 1 {
			q.changeDecision(d, "resolved", action, reason, nil)
			event["decision"] = decisionRef(d)
			return true
		}
		q.exec("UPDATE work_items SET state='human_running',waiting_reason=NULL,control_version=control_version+1 WHERE id=$1", item)
		n := t.flow.Node(source)
		if edges := t.flow.Select(source, "resume", x); len(edges) == 1 && !*n.Processor.ApprovalRequired {
			target := q.destination(t, t.flow.Resolve(edges[0].To, x))
			require(target.Kind == "stage", 409)
			q.moveStage(t, item, target)
		}
		state = "resolved"
	case "supplement", "request_evidence":
		if ids, ok := q.input["evidenceIds"].([]string); ok && len(ids) > 0 {
			detail := q.itemHistory(item)
			now := time.Now().UTC()
			detail["runs"] = append(asList(detail["runs"]), object{"runId": id(), "visitId": current["visit"].(object)["visitId"], "processor": "human", "actor": q.user, "startedAt": now, "endedAt": now, "evidenceIds": ids})
			q.saveDetail(item, detail)
		}
		if action == "supplement" && d["policy"].(object)["approval"] != nil {
			state = "invalidated"
			q.retireDecision(item)
			q.exec("UPDATE work_items SET state='waiting_human',waiting_reason='請重新提交補件成果',control_version=control_version+1 WHERE id=$1", item)
		}
	case "return_ai":
		n := q.destination(t, t.flow.Node(d["sourceNodeId"].(string)))
		busy, _, _ := q.itemExecution(item)
		require(!busy && n.Processor.Type == "ai" && d["taken"] == true, 409)
		q.moveStage(t, item, n)
		state = "resolved"
	default:
		return false
	}
	q.changeDecision(d, state, action, reason, owner)
	event["decision"] = decisionRef(d)
	return true
}

func itemQuestion(v object, question string) object {
	return object{"background": v["title"], "question": question, "options": []string{}, "suggestion": "請核對本輪成果", "impact": "相依項目等待處理", "waitingItemIds": []string{}, "evidenceIds": []string{}}
}

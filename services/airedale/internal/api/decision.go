package api

import (
	"maps"
	"slices"
	"time"
)

const blockedItems = `WITH RECURSIVE affected(id) AS (
 SELECT $1::uuid
 UNION
 SELECT i.id FROM affected a JOIN item_dependencies d ON d.depends_on_id=a.id
 JOIN work_items i ON i.id=d.work_item_id
 WHERE i.state<>'completed' AND (i.dependency_mode='all' OR NOT EXISTS (
 SELECT FROM item_dependencies other JOIN work_items p ON p.id=other.depends_on_id
 WHERE other.work_item_id=i.id AND p.state='completed' AND NOT p.write_blocked)))
 SELECT id FROM affected WHERE id<>$1 ORDER BY id`

// A visible question must not disclose the IDs of downstream cards that
// have lost a repository grant. Keep the full graph for write fencing.
func (q *request) visibleBlocked(item string) []string {
	ids := collect[string](q, blockedItems, item)
	if len(ids) == 0 {
		return ids
	}
	denied := map[string]bool{}
	var id, repo string
	byRepo := map[string][]string{}
	var repos []string
	q.boardRows(`SELECT work_item_id,repository_id FROM item_repositories WHERE work_item_id=ANY($1::uuid[])
 UNION SELECT d.work_item_id,r.repository_id FROM item_dependencies d JOIN item_repositories r ON r.work_item_id=d.depends_on_id
 WHERE d.work_item_id=ANY($1::uuid[]) ORDER BY 2`, []any{ids}, []any{&id, &repo}, func() {
		if byRepo[repo] == nil {
			repos = append(repos, repo)
		}
		byRepo[repo] = append(byRepo[repo], id)
	})
	for _, repo := range repos {
		items := byRepo[repo]
		visible := false
		visibleRun(func() { q.itemRepositories([]string{repo}); visible = true })
		if !visible {
			for _, id := range items {
				denied[id] = true
			}
		}
	}
	return slices.DeleteFunc(ids, func(id string) bool { return denied[id] })
}

func (q *request) stopChecks(item string) []object {
	stops := collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('runId',k.id,'attemptId',a.id,
 'state',CASE a.phase WHEN 'released' THEN 'stopped' WHEN 'stopping' THEN 'stopping' ELSE 'unknown' END,
 'stopReceiptId',a.stop_receipt_id,'releaseReceiptId',a.release_receipt_id,'reconciliationId',a.reconciliation_id))
 FROM tasks k JOIN task_attempts a ON a.task_id=k.id WHERE k.work_item_id=$1
 AND a.phase IN ('released','stopping','sent_unknown','committed_unacked') ORDER BY a.id`, item)
	return append(stops, collect[object](q, `SELECT monitor->'Stop' FROM dispatch_runs WHERE work_item_id=$1 AND monitor->'Stop'->>'state' IS NOT NULL ORDER BY id`, item)...)
}

func decisionRef(d object) object {
	return object{"decisionId": d["id"], "revision": d["revision"], "round": d["round"]}
}

const decisionSelect = `SELECT CASE WHEN confirmed_current IS NULL THEN snapshot ELSE
 jsonb_set(jsonb_set(snapshot,'{binding,current}',confirmed_current),'{binding,scope}',confirmed_current#>'{visit,nodeId}') END || jsonb_build_object('state',state,'revision',revision,'assignee',assignee,
 'since',responsibility_since,'item',work_item_id,'visit',visit_id,'id',id,'boundVisit',coalesce(confirmed_current#>>'{visit,visitId}',visit_id::text),
 'escalatedAt',(SELECT e->'at' FROM jsonb_array_elements(schedule) e WHERE e?'level' AND (e->>'at')::timestamptz<=now() ORDER BY (e->>'level')::int DESC LIMIT 1),
 'openedAt',opened_at,'dueAt',due_at,'overdue',due_at<=now(),'history',history,
 'escalationLevel',coalesce((SELECT max((e->>'level')::int) FROM jsonb_array_elements(schedule) e WHERE (e->>'at')::timestamptz<=now()),0),
 'lastNotificationAt',(SELECT max((e->>'at')::timestamptz) FROM jsonb_array_elements(schedule) e WHERE (e->>'at')::timestamptz<=now()),
 'nextNotificationAt',(SELECT min((e->>'at')::timestamptz) FROM jsonb_array_elements(schedule) e WHERE (e->>'at')::timestamptz>now()))
 FROM decisions WHERE `

func (q *request) activeDecisions(item string) []object {
	if q.board != nil {
		return q.board.active[item]
	}
	return collect[object](q, decisionSelect+"work_item_id=$1 AND state IN ('pending','checking') ORDER BY id", item)
}

func (q *request) findDecision(item, field string, value any) object {
	for _, d := range q.activeDecisions(item) {
		if d[field] == value {
			return d
		}
	}
	return nil
}

func (q *request) retireDecision(item string) {
	q.exec("UPDATE decisions SET state='invalidated',revision=revision+1 WHERE work_item_id=$1 AND state IN ('pending','checking','approved') AND (state<>'approved' OR visit_id=(SELECT current_visit_id FROM work_items WHERE id=$1))", item)
}

func (q *request) openDecision(t itemTicket, item, source, kind string, help, result object, checking bool) object {
	v := q.projectItem(t, item, false)
	current := v["current"].(object)
	visit := current["visit"].(object)
	stage := t.flow.Node(visit["nodeId"].(string))
	policy := stage.Processor.DecisionPolicy
	if checking && stage.Processor.Type == "ai" && kind != "takeover" {
		policy = t.flow.Node(stage.Processor.ExceptionNodeID).Processor.DecisionPolicy
	}
	if policy == nil || kind == "takeover" || result == nil && policy["approval"] != nil {
		policy = object{"kind": kind, "owner": object{"type": "role", "role": "developer"}, "calendarId": q.ws, "fallbackGroupId": q.ws, "dueMinutes": float64(480), "reminderMinutes": []any{float64(240)}, "escalations": []object{}}
	}
	owner := policy["owner"].(object)
	state := "pending"
	if checking {
		state = "checking"
	}
	bases, ok := q.bases(item)
	versions := []object{}
	key := id()
	snap := object{"id": key, "round": t.version["round"], "sourceNodeId": source, "policy": policy, "help": help, "basesValid": ok}
	if result != nil {
		rule, _ := policy["approval"].(object)
		require(rule != nil && stage.Human() && *stage.Processor.ApprovalRequired, 409)
		versions = append(versions, result["version"].(object))
		for _, ref := range asList(result["upstreamResults"]) {
			versions = append(versions, ref.(object))
		}
		snap["proposer"], snap["runId"] = result["authorId"], result["runId"]
		voters := q.electorate(item, policy)
		snap["voters"], snap["voterStamp"] = voters, q.voterStamp(voters)
	}
	if kind == "takeover" {
		snap["taken"] = true
	}
	if result == nil {
		for _, stop := range q.stopChecks(item) {
			if stop["state"] != "stopped" {
				snap["runId"] = stop["runId"]
			}
		}
	}
	snap["binding"] = object{"ticket": t.version, "current": current, "results": versions, "policyVersionId": t.version["workflowVersionId"], "repositoryBases": bases, "scope": stage.NodeID}
	opened := time.Now().UTC()
	due, schedule := q.schedule(policy, opened)
	history := []object{}
	ref := object{"decisionId": key, "revision": 1, "round": t.version["round"]}
	if result == nil {
		action := "help"
		if kind == "takeover" {
			action = "takeover"
		}
		history = append(history, q.historyEntry(ref, action, help["question"]))
		if q.external == nil {
			context := object{"scope": "item", "current": current, "decision": ref}
			if snap["runId"] != nil {
				context["runId"] = snap["runId"]
			}
			q.exec(`INSERT INTO handoff_notes(id,organization_id,workspace_id,report_id,author_id,body,context)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, id(), q.org, q.ws, t.id, q.member, help["question"], context)
		}
	}
	q.exec(`INSERT INTO decisions(organization_id,workspace_id,id,work_item_id,visit_id,opened_at,due_at,schedule,snapshot,state,assignee,history)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, q.org, q.ws, key, item, visit["visitId"], opened, due, schedule, snap, state, owner, history)
	return ref
}

func (q *request) historyEntry(ref object, action string, reason any) object {
	return object{"decision": ref, "action": action, "reason": reason, "at": time.Now().UTC(), "actorId": q.user}
}

func (q *request) changeDecision(d object, state, action string, reason, assignee any) {
	q.exec(`UPDATE decisions SET state=$2,revision=revision+1,assignee=coalesce($3::jsonb,assignee),
 history=history||jsonb_build_array($4::jsonb) WHERE id=$1`, d["id"], state, assignee, q.historyEntry(decisionRef(d), action, reason))
}

func (q *request) decisionResult(t itemTicket, item string, d object) (object, []string) {
	b := d["binding"].(object)
	refs := asList(b["results"])
	missing := []string{}
	if len(refs) == 0 {
		return nil, missing
	}
	var result object
	for _, raw := range asList(q.itemHistory(item)["results"]) {
		r := raw.(object)
		if r["valid"] != true || r["authorId"] != d["proposer"] || r["runId"] != d["runId"] {
			continue
		}
		versions := append([]any{r["version"]}, asList(r["upstreamResults"])...)
		if hash(r["ticket"], versions) == hash(t.version, refs) {
			require(q.lineage().result(r), 404)
			result = r["result"].(object)
		}
	}
	rule := d["policy"].(object)["approval"].(object)
	stage := t.flow.Node(b["scope"].(string))
	for _, out := range stage.Outputs {
		if out.Required && !out.Present(result, true) {
			missing = append(missing, out.Key)
		}
	}
	for _, k := range stringList(rule["requiredEvidence"]) {
		present := false
		switch k {
		case "測試", "tests":
			present = result["tests"] != nil
		case "修改", "changes":
			present = result["changes"] != nil
		case "evidenceIds", "證據":
			present = len(asList(result["evidenceIds"])) > 0
		}
		for _, out := range stage.Outputs {
			if out.Key == k {
				present = out.Present(result, true)
			}
		}
		if !present && !slices.Contains(missing, k) {
			missing = append(missing, k)
		}
	}
	return result, missing
}

func (q *request) visibleEvidence(t itemTicket, raw any) []string {
	ids := stringList(raw)
	if len(ids) == 0 {
		return []string{}
	}
	if q.board != nil {
		return slices.DeleteFunc(ids, func(id string) bool { return !q.board.evidence[t.id][id] })
	}
	return collect[string](q, "SELECT a.id "+itemEvidenceSQL+" AND a.report_id=$1 AND a.id=ANY($2::uuid[]) ORDER BY a.id FOR SHARE OF a,o", t.id, ids)
}

func (q *request) decisionView(t itemTicket, v, d object) object {
	b := maps.Clone(d["binding"].(object))
	ref := decisionRef(d)
	b["decision"] = ref
	current := b["current"].(object)
	item := d["item"].(string)
	require(item == current["workItemId"] && item == v["current"].(object)["workItemId"], 404)
	policy := d["policy"].(object)
	help := maps.Clone(d["help"].(object))
	help["evidenceIds"] = q.visibleEvidence(t, help["evidenceIds"])
	stage := t.flow.Node(b["scope"].(string))
	bases, covered := q.bases(item)
	valid := t.writable && d["boundVisit"] == current["visit"].(object)["visitId"] && d["round"] == t.version["round"] &&
		b["policyVersionId"] == t.version["workflowVersionId"] && b["scope"] == current["visit"].(object)["nodeId"] && hash(t.version, v["current"]) == hash(b["ticket"], current) && hash(bases) == hash(b["repositoryBases"]) && q.eligibleStage(stage)
	state := d["state"].(string)
	stops := []object{}
	if q.board == nil && (state == "checking" || state == "pending") {
		stops = q.stopChecks(item)
		if state == "checking" && !slices.ContainsFunc(stops, func(s object) bool { return s["state"] != "stopped" }) {
			// A worker may have verified release before the human refreshes the card.
			// Keep the business transition fenced until the explicit check.
			for _, stop := range stops {
				if stop["runId"] == d["runId"] {
					stop["state"] = "unknown"
				}
			}
		}
	}
	var blocked []string
	if q.board == nil {
		blocked = q.visibleBlocked(item)
		help["waitingItemIds"] = slices.DeleteFunc(stringList(help["waitingItemIds"]), func(id string) bool { return !slices.Contains(blocked, id) })
	}
	owner := d["assignee"].(object)
	members := q.decisionCandidates(item, owner, policy["approval"] != nil)
	if len(members) == 0 {
		owner = object{"type": "group", "id": policy["fallbackGroupId"]}
		members = q.decisionCandidates(item, owner, policy["approval"] != nil)
	}
	summary := object{"workspaceId": q.ws, "ref": ref, "current": current, "kind": policy["kind"], "urgency": urgency(v["priority"]), "openedAt": d["openedAt"], "dueAt": d["dueAt"], "overdue": d["overdue"], "scope": "item", "blockedItemIds": blocked}
	if d["runId"] != nil {
		summary["runId"] = d["runId"]
	}
	view := object{"summary": summary, "binding": b, "help": help, "policy": policy, "assignee": owner, "sourceNodeId": d["sourceNodeId"], "stops": stops, "escalationLevel": d["escalationLevel"], "history": d["history"]}
	for _, k := range []string{"lastNotificationAt", "nextNotificationAt"} {
		if d[k] != nil {
			view[k] = d[k]
		}
	}
	actions := []string{}
	next := "wait"
	result, missing := q.decisionResult(t, item, d)
	editor := q.kind == "session" && q.editor() && (v["assignee"] == nil || v["assignee"] == q.user)
	responder := q.kind == "session" && q.editor() && (slices.Contains(members, q.user) || escalatedTo(d, q.user))
	if policy["kind"] == "review" && !q.humanReviewer() {
		responder = false
	}
	if rule, ok := policy["approval"].(object); ok {
		a, live := q.approvalStatus(item, d)
		view["approval"] = a
		valid = valid && live && result != nil && hash(stage.Processor.DecisionPolicy) == hash(policy) &&
			len(q.visibleEvidence(t, result["evidenceIds"])) == len(asList(result["evidenceIds"]))
		if valid && state == "pending" {
			history := q.itemHistory(item)
			q.projectHistory(t, v, history)
			_, inputs, ready := q.itemFacts(t, v, history)
			valid = ready && hash(inputs) == hash(asList(b["results"])[1:])
		}
		if (!covered || d["basesValid"] != true) && !slices.Contains(missing, "程式庫基底") {
			missing = append(missing, "程式庫基底")
		}
		if len(missing) > 0 {
			next = "supply_evidence"
		}
		if valid && state == "pending" {
			if editor {
				actions = append(actions, "assign", "takeover", "supplement")
			}
			if q.kind == "session" && (policy["kind"] != "review" || q.humanReviewer()) && slices.Contains(a["eligibleIds"].([]string), q.user) && !slices.Contains(a["approvedBy"].([]string), q.user) &&
				(a["nextVoterId"] == nil || a["nextVoterId"] == q.user) && (rule["prohibitSelfApproval"] != true || q.user != d["proposer"]) {
				actions = append(actions, "return", "request_evidence")
				if len(missing) == 0 {
					actions = append(actions, "approve", "reject")
				}
			}
		}
	} else if state == "pending" && valid && (editor || responder) && v["state"] != "paused" {
		if editor {
			actions = append(actions, "assign")
		}
		if d["taken"] == true {
			if editor && q.destination(t, t.flow.Node(d["sourceNodeId"].(string))).Processor.Type == "ai" {
				actions = append(actions, "return_ai")
			}
		} else {
			if editor {
				actions = append(actions, "takeover")
			}
			if responder {
				actions = append(actions, "answer", "supplement", "request_evidence")
				if len(asList(help["options"])) > 0 {
					actions = append(actions, "choose")
				}
			}
		}
	}
	if state == "approved" && (len(missing) > 0 || view["approval"].(object)["remaining"] != 0 || view["approval"].(object)["independentReviewPending"] != false) {
		valid = false
	}
	if (state == "pending" || state == "approved") && !valid {
		state = "invalidated"
	}
	switch state {
	case "checking":
		next = "check_stop"
		if editor {
			actions = []string{"reconcile"}
		}
	case "approved":
		next = "released"
	case "returned":
		next = "correct"
	case "resolved":
		next = "reevaluate"
	case "invalidated", "rejected":
		next = "closed"
	}
	summary["state"] = state
	view["missingEvidence"], view["allowedActions"], view["nextStep"] = missing, actions, next
	return view
}

func urgency(p any) string {
	switch p {
	case "P0", "critical":
		return "critical"
	case "P1", "high":
		return "high"
	case "P3", "low":
		return "low"
	}
	return "normal"
}

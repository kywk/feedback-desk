package api

import (
	"cmp"
	"slices"
	"strings"

	"airedale/internal/intake"
	"airedale/internal/review"
	"airedale/internal/routing"
)

func registerQueue(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/decisions/{id}", "readDecision", readDecision)
	add("POST /api/v1/workspaces/{workspaceId}/decisions/{id}/votes", "voteDecision", voteDecision)
	add("GET /api/v1/workspaces/{workspaceId}/decisions", "listDecisions", listDecisions)
	add("GET /api/v1/workspaces/{workspaceId}/workbench", "readWorkbench", readWorkbench)
}

func listDecisions(q *request) {
	q.authorize("tickets:read")
	require(q.editor() || q.humanReviewer(), 403)
	kind := q.query.Get("kind")
	if kind != "" {
		choices([]string{kind}, "todo handover review")
	}
	filter, order := q.query.Get("decisionKind"), q.query.Get("sort")
	if filter != "" {
		choices([]string{filter}, "clarification decision approval review assistance takeover acceptance memory exception")
	}
	if order != "" {
		choices([]string{order}, "workspace urgency waiting blocked")
	}
	bind := func(pos string) string { return hash(q.controlBinding(pos), kind, filter, order) }
	var after, decisionAfter string
	if cursor := q.query.Get("cursor"); cursor != "" {
		pos, proof, ok := strings.Cut(cursor, ".")
		require(ok && proof == bind(pos), 400)
		if strings.HasPrefix(pos, "d-") {
			decisionAfter = pos[2:]
			require(uuid7.MatchString(decisionAfter), 400)
		} else {
			after = pos
			require(uuid7.MatchString(after), 400)
		}
	}
	items := []object{}
	if after == "" && q.kind == "session" {
		for _, key := range collect[string](q, "SELECT id FROM decisions WHERE state IN ('pending','checking') AND ($1='' OR snapshot#>>'{policy,kind}'=$1) ORDER BY id", filter) {
			if row := q.queueDecision(key, kind); row != nil {
				items = append(items, row)
			}
		}
		slices.SortStableFunc(items, func(a, b object) int {
			x, y := a["decision"].(object), b["decision"].(object)
			switch order {
			case "blocked":
				return cmp.Compare(len(y["blockedItemIds"].([]string)), len(x["blockedItemIds"].([]string)))
			case "waiting":
				return strings.Compare(x["openedAt"].(string), y["openedAt"].(string))
			case "urgency":
				rank := map[any]int{"low": 0, "normal": 1, "high": 2, "critical": 3}
				return cmp.Compare(rank[y["urgency"]], rank[x["urgency"]])
			}
			return 0
		})
		if decisionAfter != "" {
			index := slices.IndexFunc(items, func(row object) bool { return row["decision"].(object)["ref"].(object)["decisionId"] == decisionAfter })
			require(index >= 0, 400)
			items = items[index+1:]
		}
	}
	if filter == "" && len(items) <= q.limit {
		legacy := collect[object](q, decisionRows, q.member, q.editor(), kind, after, q.limit+1)
		if q.editor() && (kind == "" || kind == "handover") {
			legacy = q.externalDecisions(legacy, after)
		}
		items = append(items, legacy...)
	}
	q.page(items, "ticketId")
	if pos, ok := q.output["nextCursor"].(string); ok {
		if summary, ok := items[q.limit-1]["decision"].(object); ok {
			pos = "d-" + summary["ref"].(object)["decisionId"].(string)
		}
		q.output["nextCursor"] = pos + "." + bind(pos)
	} else {
		delete(q.output, "nextCursor")
	}
}

func (q *request) queueDecision(key, filter string) object {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); !ok || statusOf(f.err) != 404 {
				panic(v)
			}
		}
	}()
	t, v, d, view := q.loadDecision(key)
	q.etag = ""
	summary := view["summary"].(object)
	if summary["state"] == "invalidated" {
		return nil
	}
	kind := "handover"
	if view["approval"] != nil {
		kind = "review"
	}
	if filter == "todo" {
		item := v["current"].(object)["workItemId"].(string)
		mine := slices.Contains(q.decisionCandidates(item, view["assignee"].(object), false), q.user)
		if a, ok := view["approval"].(object); ok {
			mine = mine || slices.Contains(a["eligibleIds"].([]string), q.user)
		}
		for i, raw := range asList(d["policy"].(object)["escalations"]) {
			e := raw.(object)
			if view["escalationLevel"].(float64) > float64(i) && slices.Contains(q.decisionCandidates(item, e["target"].(object), true), q.user) {
				mine = true
			}
		}
		if !mine {
			return nil
		}
	} else if filter != "" && filter != kind {
		return nil
	}
	h := view["help"].(object)
	return object{"ticketId": t.id, "kind": kind, "decision": summary, "background": h["background"], "suggestion": h["suggestion"], "reason": h["question"], "risk": summary["urgency"], "impact": h["impact"]}
}

const pendingDraftSQL = `SELECT m.id,m.body FROM message_drafts m JOIN tasks k ON k.id=m.id AND k.ticket_id=m.report_id
 JOIN analysis_policies ap ON ap.workspace_id=k.workspace_id JOIN workspaces w ON w.id=k.workspace_id
 WHERE m.report_id=t.id AND m.state='draft' AND m.origin IN ('ai_generated','ai_assisted')
 AND t.control='active' AND NOT t.write_blocked AND NOT k.write_blocked AND w.auto_triage AND ` + intake.CurrentTask + `
 AND ap.policy->>'enabled'='true' AND k.stage='pm' AND k.target='pm:'||t.control_version||':'||ap.revision
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)=
 (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 ORDER BY m.created_at DESC,m.id DESC LIMIT 1`

// Resolve the source and the current decision before LIMIT. Assignment is
// independent of control: a claimed request for help still needs takeover.
const decisionRows = taskRows + `, pending AS (
 SELECT t.id,t.input_revision,t.round,r.assignee_id=$1 AS mine,r.title,t.control,t.control_version,
 p.scope,p.risk,p.plan_revision,p.evidence->>'impact' AS impact,d.body,
 CASE WHEN t.control='awaiting_human' THEN 'handover'
 WHEN p.id IS NOT NULL OR d.id IS NOT NULL THEN 'review'
 WHEN t.control='active' AND f.state='failed' THEN 'failed'
 WHEN t.control='paused' THEN 'paused'
 WHEN t.control='active' AND t.progress='manual' THEN 'manual'
 WHEN r.assignee_id=$1 THEN 'todo' END AS reason
 FROM reports r JOIN source_refs s ON s.report_id=r.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.kind='native' AND b.enabled
 JOIN tickets t ON t.source_ref_id=s.id AND t.id=r.id AND t.source_revision=r.revision::text
 LEFT JOIN LATERAL (` + review.PendingSQL + `) p ON true
 LEFT JOIN LATERAL (` + pendingDraftSQL + `) d ON true
 LEFT JOIN LATERAL (SELECT CASE WHEN k.state='stopped' AND o.result->>'status'='failed'
 THEN 'failed' ELSE k.state END AS state FROM work k
 LEFT JOIN operation_receipts o ON o.id=k.reconciliation_id AND o.target_ref=k.attempt_id::text
 AND o.actor_ref='worker' AND o.action='reconcile' AND o.state='recorded' AND o.checked_at IS NOT NULL
 WHERE k.ticket_id=t.id
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)=
 (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 ORDER BY k.dispatched_at DESC,k.id DESC LIMIT 1) f ON true
 WHERE r.deleted_at IS NULL AND r.completed_at IS NULL AND r.status IN ('open','in_progress','reopened','waiting')
 AND ($4='' OR t.id>nullif($4,'')::uuid)
 ), page AS (
 SELECT *,CASE WHEN reason IN ('handover','failed','paused','manual') THEN 'handover' ELSE reason END AS kind
 FROM pending WHERE reason IS NOT NULL AND ($2 OR reason='review')
 )
 SELECT jsonb_build_object('ticketId',v.id,'kind',v.kind,
 'background',coalesce((SELECT payload->>'summary' FROM report_events WHERE report_id=v.id
 AND kind='ticket.updated' AND payload?'summary' ORDER BY sequence DESC LIMIT 1),v.title),
 'suggestion',coalesce(v.scope,v.body,a.result#>>'{pm,summary}','尚無 AI 建議'),
 'risk',coalesce(v.risk,a.result->>'risk','尚未評估'),
 'reason',CASE WHEN v.scope IS NOT NULL THEN '修復方案待審查（'||v.plan_revision||'）'
 WHEN v.reason='review' THEN '回覆草稿待審查'
 WHEN v.reason='handover' AND EXISTS(SELECT FROM report_events e WHERE e.report_id=v.id
 AND e.payload->>'action'='help' AND e.snapshot->>'controlVersion'=v.control_version::text) THEN '報案人要求人工協助'
 WHEN v.reason='handover' AND a.decision='handoff' THEN 'AI 初判需人工查證'
 WHEN v.reason='handover' THEN '等待人工接手'
 WHEN v.reason='failed' THEN 'AI 任務失敗'
 WHEN v.reason='paused' THEN '自動作業已暫停'
 WHEN v.reason='manual' THEN '需要人工處理'
 ELSE '由你負責追蹤' END,
 'impact',CASE WHEN v.scope IS NOT NULL THEN v.impact
 WHEN v.reason='review' THEN '發布後報案人可見回覆'
 WHEN v.reason='handover' THEN '指派不會解除暫停，接手後由人工處理'
 WHEN v.reason='failed' THEN '重試前須確認已停止並完成對帳'
 WHEN v.control IN ('manual_takeover','paused') THEN '交回 AI 前須重新驗證權限及最新輸入'
 WHEN v.reason='todo' THEN '指派只改變追蹤責任，不會停止自動作業'
 ELSE '請確認處理方向或接手' END)
 FROM page v LEFT JOIN LATERAL (` + latestAssessment + `) a ON true
 WHERE ($3='' OR $3=v.kind OR ($3='todo' AND v.mine)) ORDER BY v.id LIMIT $5`

func readWorkbench(q *request) {
	q.authenticate()
	q.enter()
	// A first report provisions a native binding. Disabled or ambiguous
	// bindings cannot be replaced by that path.
	var source bool
	check(q.row(`SELECT count(*)=0 OR count(*)=1 AND bool_and(enabled) FROM source_bindings WHERE kind='native'`).Scan(&source))
	caps, missing := []string{}, []string{}
	ai, analyze := q.queuePM()
	if !source {
		missing = append(missing, "sources")
	} else {
		write := canIssue(q.roles, []string{"tickets:write"})
		if write {
			caps = append(caps, "report")
		}
		if q.humanReviewer() || write && (!q.team() || q.editor()) {
			caps = append(caps, "comment")
		}
		if q.editor() {
			caps = append(caps, "assign", "takeover")
			if analyze && q.queueBudgetAvailable() {
				caps = append(caps, "analyze")
			}
		}
	}
	if !ai {
		missing = append(missing, "ai")
	}
	q.output = object{"workspaceId": q.ws, "capabilities": caps, "missing": missing, "aiConfigured": ai}
}

// Resolve live grants using the dispatcher's checks. Consultation can
// supply drafts but cannot satisfy an explicit analyze command.
func (q *request) queuePM() (configured, analyze bool) {
	candidates := collect[routing.Candidate](q, `SELECT c FROM workspaces w
 JOIN analysis_policies ap ON ap.workspace_id=w.id
 JOIN agent_rules ar ON ar.workspace_id=w.id AND ar.role='pm' AND ar.phase='pm' AND ar.active_version>0
 JOIN agent_budgets b ON b.workspace_id=w.id
 CROSS JOIN LATERAL jsonb_array_elements(ar.active) c
 WHERE w.id=$1 AND w.auto_triage AND ap.policy->>'enabled'='true'
 AND EXISTS(SELECT FROM jsonb_array_elements(ap.policy->'routes') r WHERE r->>'role'='pm'
 AND r->>'enabled'='true' AND r->>'definitionId'=c->>'definitionId')
 AND c->>'currency'=b.currency AND b.max_tokens>0 AND b.max_cost>0
 AND (ap.policy->>'tokenBudget')::numeric>0 AND (ap.policy->>'costLimit')::numeric>0`, q.ws)
	for _, c := range candidates {
		if s, err := c.Resolve(q.ctx, q.tx, "pm"); err == nil {
			configured = true
			if s.Mode == "execution" {
				return true, true
			}
		}
	}
	return configured, false
}

// Availability is a snapshot. Dispatch still checks the ticket budget and
// reserves capacity under lock.
func (q *request) queueBudgetAvailable() bool {
	var available bool
	check(q.row(`SELECT b.max_tokens>coalesce(sum(coalesce(c.tokens,c.token_limit)),0)
 AND b.max_cost>coalesce(sum(coalesce(c.cost,c.cost_limit)),0)
 AND (ap.policy->>'maxParallel')::bigint>count(*) FILTER(WHERE c.state='reserved')
 FROM agent_budgets b JOIN analysis_policies ap ON ap.workspace_id=b.workspace_id
 LEFT JOIN agent_charges c ON c.workspace_id=b.workspace_id AND c.state<>'released'
 WHERE b.workspace_id=$1 GROUP BY b.max_tokens,b.max_cost,ap.policy`, q.ws).Scan(&available))
	return available
}

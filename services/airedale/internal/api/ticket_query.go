package api

import (
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"time"

	"airedale/internal/review"
)

// Scope first. Internal messages, unpublished drafts and withdrawn files
// must not affect a reporter's counts or unread status. Scalar subqueries keep
// the assignee and latest edit lazy: a page computes them only for its own rows
// unless a filter needs them, so prefer that shape over joins here.
const projection = taskRows + `, visible AS (
 SELECT r.*,(SELECT o.user_id FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE w.id=r.assignee_id) AS assigned_user,t.input_revision,t.source_revision,t.control,t.control_version,
 CASE WHEN t.progress IN ('received','analysis') THEN CASE
 WHEN EXISTS(SELECT FROM work WHERE ticket_id=t.id AND state='running') THEN 'analysis'
 WHEN EXISTS(SELECT FROM work WHERE ticket_id=t.id AND attempt_id IS NOT NULL AND state IN ('stopping','reconciling')) THEN 'manual'
 ELSE 'received' END ELSE t.progress END AS progress,t.progress AS stored_progress,t.round,
 t.workflow_version_id,t.row_version AS ticket_version, b.id AS binding,
 CASE WHEN r.status IN ('resolved','closed','expired') THEN 'closed' WHEN r.status='reopened' THEN 'reopened' ELSE 'open' END AS source_state,
 CASE WHEN r.status='reopened' THEN 'open' WHEN r.status='expired' THEN 'closed' ELSE r.status END AS normalized,
 greatest(r.latest_activity_at, t.updated_at, last_message.created_at) AS activity,
 t.due_at IS NOT NULL AND t.due_at<statement_timestamp() AND r.status NOT IN ('resolved','closed','expired') AS overdue,
 coalesce(t.severity='S1',false) AS critical,
 r.status NOT IN ('resolved','closed','expired') AND t.source_revision=r.revision::text
 AND (t.control='awaiting_human' OR $2 AND (EXISTS (` + review.PendingSQL + `) OR EXISTS (` + pendingDraftSQL + `))) AS awaiting,
 coalesce(last_message.author_ref<>$1,r.reporter_ref<>$1) AND NOT EXISTS
 (SELECT FROM read_positions p WHERE p.report_id=r.id AND p.viewer_ref=$1 AND p.last_read_at>=coalesce(last_message.created_at,r.created_at)) AS unread,
 CASE WHEN $2 THEN r.status IN ('open','reopened','in_progress') AND coalesce(
 (SELECT m.author_kind='reporter' FROM messages m WHERE m.report_id=r.id AND m.visibility='public' AND m.deleted_at IS NULL ORDER BY m.created_at DESC,m.id DESC LIMIT 1),true)
 ELSE r.status='waiting' END AS reply,
 original.payload AS original, coalesce((SELECT payload FROM report_events e WHERE e.report_id=r.id AND e.kind='ticket.updated'
 AND e.payload?'summary' ORDER BY sequence DESC LIMIT 1),original.payload) AS latest
 FROM reports r JOIN source_refs s ON s.report_id=r.id JOIN tickets t ON t.source_ref_id=s.id AND t.id=r.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 JOIN report_events original ON original.report_id=r.id AND original.kind='ticket.created'
 LEFT JOIN LATERAL (SELECT author_ref,created_at FROM messages m WHERE m.report_id=r.id AND m.deleted_at IS NULL
 AND ($2 OR m.visibility='public') ORDER BY created_at DESC,id DESC LIMIT 1) last_message ON true
 WHERE ($3 OR r.reporter_ref=$1) AND r.deleted_at IS NULL
 ) SELECT jsonb_strip_nulls(jsonb_build_object('ticketId',id,'displayKey',display_key,'summary',latest->>'summary',
 'sourceKind','builtin','sourceState',source_state,'sourceRevision',source_revision,'inputRevision',input_revision,
 'controlVersion',control_version,'round',round,'control',control,'progress',progress,'productId',product_id,
 'reporterRef',reporter_ref,'status',status,'assigneeId',assigned_user,'preventAutoClose',auto_close_blocked,'completedAt',completed_at,'createdAt',created_at,
 'updatedAt',activity,'latestActivityAt',activity,'shared',shared,'unread',unread,'original',original,'latest',latest,
 'version',CASE WHEN $2 THEN row_version::text ELSE source_revision END||'.'||ticket_version::text,
 'messageCount',(SELECT count(*) FROM messages m WHERE m.report_id=v.id AND m.deleted_at IS NULL AND ($2 OR m.visibility='public')),
 'attachmentCount',(SELECT count(*) FROM attachments a JOIN objects o ON o.id=a.object_id
 WHERE a.report_id=v.id AND a.draft_id IS NULL AND o.state='available' AND o.deleted_at IS NULL AND o.expires_at IS NULL
 AND ($2 OR a.visibility='public') AND (a.message_id IS NULL OR EXISTS
 (SELECT FROM messages m WHERE m.id=a.message_id AND m.deleted_at IS NULL AND ($2 OR m.visibility='public'))))))
`

// One snapshot for progress and execution evidence, including lease expiry.
// A prior control version's fenced queue entry never claimed by a worker
// has no stop to reconcile. Keep every actual attempt and its evidence.
const ticketDetail = projection + ` || jsonb_build_object('tasks',coalesce((
 SELECT jsonb_agg(jsonb_build_object('taskId',id) || CASE WHEN state='running' THEN
 jsonb_build_object('state',state,'executionConfirmed',true,'startedAt',started_at)
 ELSE ` + taskStatus + ` END ORDER BY id) FROM work WHERE ticket_id=v.id AND NOT (write_blocked AND attempt_id IS NULL AND control_version<>v.control_version)),'[]'::jsonb))
 || CASE WHEN $2 THEN jsonb_strip_nulls(jsonb_build_object('workflowVersionId',v.workflow_version_id,'classification',CASE WHEN manual.override IS NULL
 THEN a.result->'classification' ELSE (a.result->'classification') || jsonb_build_object('severity',manual.override->>'severity',
 'priority',manual.override->>'priority','rationale',manual.override->>'reason','origin','ai_assisted') END,
 'appliedClassification',` + appliedClassification + `,
 'automationMode',coalesce(ap.policy->>'mode','collaborative'))) ELSE '{}'::jsonb END
 FROM visible v LEFT JOIN LATERAL (SELECT policy FROM analysis_policies WHERE workspace_id=v.workspace_id) ap ON $2
 ` + classificationJoin + ` WHERE v.id=$4`

func (q *request) visibility() []any {
	return []any{q.actor, q.team() && q.rpcID == nil, q.team()}
}

func (q *request) readTicket(tid string) object {
	if q.external != nil {
		return q.externalDetail(tid)
	}
	if q.r.Method != "GET" && q.op != "readTicket" && q.op != "listMessages" {
		// Lock before computing the ETag so a concurrent control or expiry
		// cannot commit between validation and the report update.
		var locked bool
		check(q.row(`SELECT true FROM reports r JOIN tickets t ON t.id=r.id WHERE r.id=$1 AND r.deleted_at IS NULL FOR UPDATE OF r,t`, tid).Scan(&locked))
	}
	m := q.one(ticketDetail, append(q.visibility(), tid)...)
	if q.humanReviewer() && m["sourceState"] != "closed" {
		if review := q.pendingReview(tid); review != nil {
			m["review"] = review
		}
	}
	q.tag(m, q.actor, q.kind, q.deliveryStamp(tid))
	return m
}

func (q *request) presentReporter(m object) {
	if q.kind == "session" && m["reporterRef"] == q.member {
		m["reporterRef"] = q.user
	}
}

// ticketWaiting tells who acts next. A completed ticket also gets its reason.
func ticketWaiting(m object) (waiting, next string) {
	waiting, next = "team", "等待團隊處理"
	switch m["progress"] {
	case "received":
		if items, ok := m["tasks"].([]any); ok {
			for _, item := range items {
				if item.(object)["state"] == "queued" {
					waiting, next = "worker", "AI 排隊中"
					break
				}
			}
		}
	case "analysis":
		waiting, next = "worker", "分析中"
	case "completed":
		waiting, next = "none", "案件已結案"
		switch m["status"] {
		case "expired":
			m["closureReason"] = "expired"
		case "closed":
			m["closureReason"] = "manual"
		default:
			m["closureReason"] = "confirmed"
		}
	case "waiting_input":
		waiting, next = "reporter", "請補充資料"
	case "waiting_review":
		waiting, next = "reviewer", "等待人工審查"
	case "waiting_confirmation":
		waiting, next = "reporter", "請確認處理結果"
	case "manual":
		next = "人工處理中"
		if m["control"] == "paused" {
			next = "自動作業已暫停"
		} else if m["control"] == "awaiting_human" {
			next = "等待人工接手"
		}
	}
	return waiting, next
}

// allowedActions lists what this caller may do now. Every write checks again.
func (q *request) allowedActions(m object, detail bool) []string {
	actions := []string{}
	canWrite := q.kind == "ticket" || (q.kind == "session" || slices.Contains(q.scopes, "tickets:write")) && canIssue(q.roles, []string{"tickets:write"})
	reporter := m["reporterRef"] == q.actor
	if m["sourceState"] == "closed" {
		if canWrite && q.editor() {
			actions = append(actions, "reopen")
		}
		if canWrite && q.canObjectToExpiry(m) {
			actions = append(actions, "unresolved")
		}
	} else if q.kind != "service" || m["control"] == "active" {
		if review, ok := m["review"].(object); ok {
			actions = append(actions, review["actions"].([]string)...)
		}
		if canWrite || q.kind == "session" && slices.Contains(q.roles, "reviewer") {
			actions = append(actions, "reply")
		}
		if canWrite && q.editor() {
			actions = append(actions, "assign", "handoff", "takeover", "close", "share", "request_confirmation", "classify", "reconcile")
			if detail && q.kind == "session" {
				tid := m["ticketId"].(string)
				switch m["control"] {
				case "active", "awaiting_human":
					if m["control"] == "active" {
						actions = append(actions, "pause")
					}
					if q.offerDispatch(tid) {
						actions = append(actions, "guide")
					}
				case "manual_takeover", "paused":
					if q.offerDispatch(tid) {
						actions = append(actions, "return_ai")
					}
				}
			}
			if detail && m["control"] == "active" {
				items, _ := m["tasks"].([]any)
				busy, canRetry := false, false
				for _, item := range items {
					switch item.(object)["state"] {
					case "running", "queued", "stopping", "reconciling":
						busy = true
					case "failed", "stopped":
						canRetry = true
					}
				}
				if busy {
					actions = append(actions, "cancel")
				} else if canRetry {
					actions = append(actions, "retry")
				} else if m["progress"] == "received" || m["progress"] == "manual" {
					actions = append(actions, "analyze")
				}
			}
			if m["assigneeId"] == nil {
				actions = append(actions, "claim")
			}
		}
		if canWrite && (reporter || q.editor()) {
			actions = append(actions, "supplement")
		}
		if canWrite && reporter {
			actions = append(actions, "help")
			if m["status"] == "waiting" {
				actions = append(actions, "resolved", "unresolved")
			}
		}
	}
	return actions
}

func (q *request) present(m object, detail bool) object {
	if !q.team() || q.rpcID != nil {
		return q.publicTicket(m)
	}
	if detail && q.kind != "session" {
		delete(m, "workflowVersionId")
	}
	if m["sourceKind"] != "builtin" {
		if detail && q.kind == "session" {
			q.projectDelivery(m)
		}
		return m
	}
	waiting, next := ticketWaiting(m)
	m["allowedActions"] = q.allowedActions(m, detail)
	if detail && q.kind == "session" {
		q.projectDelivery(m)
	}
	if detail {
		if m["latest"] != nil && hash(m["latest"]) != hash(m["original"]) {
			m["currentReport"] = m["latest"]
		}
		m["waitingFor"], m["nextStep"] = waiting, next
		m["timeline"] = q.timeline(m["ticketId"].(string))
		delete(m, "status")
	} else {
		if m["status"] == "reopened" {
			m["status"] = "open"
		}
		if m["status"] == "expired" {
			m["status"] = "closed"
		}
		delete(m, "preventAutoClose")
		delete(m, "original")
		delete(m, "closureReason")
	}
	for _, k := range []string{"latest", "reporterRef", "createdAt", "latestActivityAt", "shared", "completedAt"} {
		delete(m, k)
	}
	return m
}

// Only received and analysis are derived from execution evidence, and they
// resolve to received, analysis or manual, so other values skip that lookup.
// The never-true null checks tie that condition to every join. Checked during
// a scan, its cost hides bad join orders from the planner (1 s, not 40 ms).
const listFilter = `($4::jsonb->>'status' IS NULL OR normalized=$4->>'status')
 AND (NOT $4?'sourceKind' OR $4->>'sourceKind'='builtin')
 AND (NOT $4?'connectionId' OR binding::text=lower($4->>'connectionId'))
 AND NOT ($4 ?| array['projectRef','component'])
 AND (NOT $4?'sourceState' OR source_state=$4->>'sourceState')
 AND (NOT $4?'control' OR control=$4->>'control')
 AND (NOT $4?'progress' OR CASE WHEN binding IS NULL OR original IS NULL OR activity IS NULL
 OR stored_progress IN ('received','analysis') AND $4->>'progress' NOT IN ('received','analysis','manual') THEN false ELSE progress=$4->>'progress' END)
 AND (NOT $4?'keyword' OR (SELECT strpos(lower((l->>'summary')||' '||(l->>'description')||' '||display_key),lower($4->>'keyword'))>0 FROM (SELECT latest AS l OFFSET 0) once))
 AND (NOT $4?'assigneeId' OR assigned_user::text=lower($4->>'assigneeId'))
 AND (NOT $4?'issueType' OR issue_type=$4->>'issueType')
 AND (NOT $4?'priority' OR coalesce(CASE WHEN $2 THEN
 (SELECT payload->>'priority' FROM report_events e WHERE e.report_id=v.id AND e.kind='ticket.updated'
 AND e.payload->>'action'='classify' ORDER BY e.sequence DESC LIMIT 1) END,priority)=$4->>'priority')
 AND (NOT $4?'label' OR ($4->>'label')=ANY(labels))
 AND (NOT $4?'unread' OR unread::text=$4->>'unread')
 AND (NOT $4?'replyNeeded' OR reply::text=$4->>'replyNeeded')
 AND (NOT $4?'reportedByMe' OR (reporter_ref=$1)::text=$4->>'reportedByMe')
 AND (NOT $4?'overdue' OR overdue::text=$4->>'overdue')
 AND (NOT $4?'criticalOrOverdue' OR (critical OR overdue)::text=$4->>'criticalOrOverdue')
 AND (NOT $4?'awaitingHuman' OR awaiting::text=$4->>'awaitingHuman')
 AND ($5::timestamptz IS NULL OR activity<$5 OR (activity=$5 AND id::text>$6))
 ORDER BY activity DESC,id LIMIT $7`

func ticketFilters(v url.Values) map[string]string {
	filters := map[string]string{}
	for k := range v {
		value := v.Get(k)
		switch k {
		case "limit", "cursor":
			continue
		case "status":
			choices([]string{value}, "new open in_progress waiting resolved closed cancelled")
		case "control":
			choices([]string{value}, "active paused awaiting_human blocked manual_takeover cancelled reconciling")
		case "sourceKind":
			choices([]string{value}, "builtin gitlab jira")
		case "assigneeId", "connectionId":
			require(uuid7.MatchString(value), 400)
		case "reportedByMe", "overdue", "criticalOrOverdue", "awaitingHuman", "replyNeeded", "unread":
			choices([]string{value}, "true false")
		}
		filters[k] = value
	}
	return filters
}

func tickets(q *request) {
	q.authorize("tickets:read")
	filters := ticketFilters(q.query)
	bind := func(position string) string { return hash(q.ws, q.actor, q.kind, filters, position) }
	var after any
	var last string
	if c := q.query.Get("cursor"); c != "" {
		raw, e := base64.RawURLEncoding.DecodeString(c)
		require(e == nil, 400)
		parts := strings.Split(string(raw), "|")
		require(len(parts) == 3 && uuid7.MatchString(parts[1]) && parts[2] == bind(parts[0]+"|"+parts[1]), 400)
		at, err := time.Parse(time.RFC3339Nano, parts[0])
		require(err == nil, 400)
		after, last = at, parts[1]
	}
	items := collect[object](q, projection+" FROM visible v WHERE "+listFilter, append(q.visibility(), filters, after, last, q.limit+1)...)
	items = q.mergeExternal(items, filters, after, last)
	q.output = object{}
	if len(items) > q.limit {
		items = items[:q.limit]
		row := items[q.limit-1]
		position := row["updatedAt"].(string) + "|" + row["ticketId"].(string)
		q.output["nextCursor"] = base64.RawURLEncoding.EncodeToString([]byte(position + "|" + bind(position)))
	}
	for i, item := range items {
		items[i] = q.present(item, false)
	}
	if items == nil {
		items = []object{}
	}
	q.output["items"] = items
}

// Never project event payloads verbatim. Only public milestones enter the
// reporter timeline, including a separate entry for each reopened round.
func (q *request) timeline(tid string) []object {
	return collect[object](q, `SELECT jsonb_build_object('at',occurred_at,'origin',CASE WHEN actor_ref='agent:pm' THEN 'ai_generated' ELSE coalesce(
 (SELECT m.origin FROM messages m WHERE m.report_id=e.report_id AND m.id=e.message_id),'human') END,
 'progress',coalesce(payload->>'progress',snapshot->>'progress',CASE kind WHEN 'ticket.closed' THEN 'completed'
 WHEN 'ticket.reminded' THEN 'waiting_confirmation' ELSE 'received' END),
 'text',CASE kind WHEN 'ticket.created' THEN '已收到報案'
 WHEN 'comment.created' THEN CASE WHEN actor_ref='agent:pm' THEN 'AI 已提出補件問題' ELSE '已發布回覆' END
 WHEN 'ticket.reopened' THEN '已重新開啟'
 WHEN 'ticket.reminded' THEN '提醒確認處理結果'
 WHEN 'ticket.closed' THEN CASE WHEN payload->>'closureReason'='expired' THEN '逾期結案'
 WHEN payload->>'action'='resolved' THEN '已確認解決' ELSE '人工結案' END
 ELSE CASE payload->>'action' WHEN 'request_confirmation' THEN '已提出解答，等待確認'
 WHEN 'takeover' THEN '已由工程師接手' WHEN 'help' THEN '已要求人工協助'
 WHEN 'classify' THEN '已由工程師調整分級' WHEN 'supplement' THEN '已收到補件' WHEN 'claim' THEN '已接單'
 WHEN 'assign' THEN '已指派' WHEN 'handoff' THEN '已交接' ELSE '已更新報案' END END)
 FROM report_events e WHERE report_id=$1 AND (kind IN ('ticket.created','ticket.updated','ticket.reminded','ticket.closed','ticket.reopened')
 OR kind='comment.created' AND (actor_ref='agent:pm' AND snapshot->>'progress'='waiting_input'
 OR EXISTS (SELECT FROM messages m WHERE m.id=e.message_id AND m.report_id=e.report_id AND m.visibility='public' AND m.origin IN ('ai_confirmed','ai_assisted'))))
 ORDER BY sequence`, tid)
}

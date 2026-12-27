package api

import (
	"encoding/base64"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Scope first. Internal messages, unpublished drafts and withdrawn files
// must not affect a reporter's counts or unread status.
const projection = `WITH visible AS (
 SELECT r.*,t.input_revision,t.source_revision,t.control,t.control_version,t.progress,t.round,
 t.row_version AS ticket_version, b.id AS binding,
 CASE WHEN r.status IN ('resolved','closed') THEN 'closed' WHEN r.status='reopened' THEN 'reopened' ELSE 'open' END AS source_state,
 CASE WHEN r.status='reopened' THEN 'open' ELSE r.status END AS normalized,
 greatest(r.latest_activity_at, t.updated_at, last_message.created_at) AS activity,
 t.due_at IS NOT NULL AND t.due_at<statement_timestamp() AND r.status NOT IN ('resolved','closed') AS overdue,
 coalesce(t.severity='S1',false) AS critical,
 t.control='awaiting_human' AND r.status NOT IN ('resolved','closed') AS awaiting,
 coalesce(last_message.author_ref<>$1,r.reporter_ref<>$1) AND NOT EXISTS
 (SELECT FROM read_positions p WHERE p.report_id=r.id AND p.viewer_ref=$1 AND p.last_read_at>=coalesce(last_message.created_at,r.created_at)) AS unread,
 CASE WHEN $2 THEN r.status IN ('open','reopened','in_progress') AND coalesce(
 (SELECT m.author_kind='reporter' FROM messages m WHERE m.report_id=r.id AND m.visibility='public' AND m.deleted_at IS NULL ORDER BY m.created_at DESC,m.id DESC LIMIT 1),true)
 ELSE r.status='waiting' END AS reply,
 original.payload AS original, coalesce(edit.payload, original.payload) AS latest
 FROM reports r JOIN source_refs s ON s.report_id=r.id JOIN tickets t ON t.source_ref_id=s.id AND t.id=r.id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind='native'
 JOIN report_events original ON original.report_id=r.id AND original.kind='ticket.created'
 LEFT JOIN LATERAL (SELECT payload FROM report_events e WHERE e.report_id=r.id AND e.kind='ticket.updated'
 AND e.payload?'summary' ORDER BY sequence DESC LIMIT 1) edit ON true
 LEFT JOIN LATERAL (SELECT author_ref,created_at FROM messages m WHERE m.report_id=r.id AND m.deleted_at IS NULL
 AND ($2 OR m.visibility='public') ORDER BY created_at DESC,id DESC LIMIT 1) last_message ON true
 WHERE ($3 OR r.reporter_ref=$1) AND r.deleted_at IS NULL
 ) SELECT jsonb_strip_nulls(jsonb_build_object('ticketId',id,'displayKey',display_key,'summary',latest->>'summary',
 'sourceKind','builtin','sourceState',source_state,'sourceRevision',source_revision,'inputRevision',input_revision,
 'controlVersion',control_version,'round',round,'control',control,'progress',progress,'productId',product_id,
 'reporterRef',reporter_ref,'status',status,'assigneeId',assignee_id,'completedAt',completed_at,'createdAt',created_at,
 'updatedAt',activity,'latestActivityAt',activity,'shared',shared,'unread',unread,'original',original,'latest',latest,
 'version',CASE WHEN $2 THEN row_version::text ELSE source_revision END||'.'||ticket_version::text,
 'messageCount',(SELECT count(*) FROM messages m WHERE m.report_id=v.id AND m.deleted_at IS NULL AND ($2 OR m.visibility='public')),
 'attachmentCount',(SELECT count(*) FROM attachments a JOIN objects o ON o.id=a.object_id
 WHERE a.report_id=v.id AND a.draft_id IS NULL AND o.state='available' AND o.deleted_at IS NULL AND o.expires_at IS NULL
 AND ($2 OR a.visibility='public') AND (a.message_id IS NULL OR EXISTS
 (SELECT FROM messages m WHERE m.id=a.message_id AND m.deleted_at IS NULL AND ($2 OR m.visibility='public'))))))
 FROM visible v WHERE `

func (q *request) visibility() []any {
	return []any{q.actor, q.team() && q.rpcID == nil, q.team()}
}

func (q *request) readTicket(tid string) object {
	m := q.one(projection+"id=$4", append(q.visibility(), tid)...)
	q.tag(m, q.actor, q.kind)
	return m
}

func (q *request) presentReporter(m object) {
	if q.kind == "session" && m["reporterRef"] == q.member {
		m["reporterRef"] = q.user
	}
}

func (q *request) present(m object, detail bool) object {
	actions := []string{}
	waiting, next := "team", "等待團隊處理"
	switch m["progress"] {
	case "completed":
		waiting, next = "none", "案件已結案"
		m["closureReason"] = "confirmed"
	case "waiting_confirmation":
		waiting, next = "reporter", "請確認處理結果"
	}
	if m["sourceState"] != "closed" && (q.kind == "session" || q.kind == "ticket" || slices.Contains(q.scopes, "tickets:write")) {
		if (q.editor() || !q.team() || slices.Contains(q.roles, "reviewer")) && (q.kind != "service" || m["control"] == "active") {
			actions = append(actions, "reply")
		}
		if q.editor() {
			actions = append(actions, "request_confirmation")
		}
		if m["reporterRef"] == q.actor && (q.kind == "ticket" || canIssue(q.roles, []string{"tickets:write"})) {
			actions = append(actions, "resolved")
			if m["status"] == "waiting" {
				actions = append(actions, "unresolved", "help")
			}
		}
	}
	m["allowedActions"] = actions
	if detail {
		if m["latest"] != nil && hash(m["latest"]) != hash(m["original"]) {
			m["currentReport"] = m["latest"]
		}
		m["waitingFor"], m["nextStep"], m["tasks"] = waiting, next, []object{}
		timeline := []object{{"at": m["createdAt"], "progress": "received", "origin": "human", "text": "已收到報案"}}
		if m["progress"] != "received" {
			timeline = append(timeline, object{"at": m["updatedAt"], "progress": m["progress"], "origin": "human", "text": next})
		}
		m["timeline"] = timeline
		delete(m, "status")
	} else {
		if m["status"] == "reopened" {
			m["status"] = "open"
		}
		delete(m, "original")
		delete(m, "closureReason")
	}
	for _, k := range []string{"latest", "reporterRef", "createdAt", "latestActivityAt", "shared", "completedAt"} {
		delete(m, k)
	}
	return m
}

const listFilter = `($4::jsonb->>'status' IS NULL OR normalized=$4->>'status')
 AND (NOT $4?'sourceKind' OR $4->>'sourceKind'='builtin')
 AND (NOT $4?'connectionId' OR binding::text=lower($4->>'connectionId'))
 AND NOT ($4 ?| array['projectRef','component'])
 AND (NOT $4?'sourceState' OR source_state=$4->>'sourceState')
 AND (NOT $4?'control' OR control=$4->>'control')
 AND (NOT $4?'progress' OR progress=$4->>'progress')
 AND (NOT $4?'keyword' OR strpos(lower((latest->>'summary')||' '||(latest->>'description')||' '||display_key),lower($4->>'keyword'))>0)
 AND (NOT $4?'assigneeId' OR assignee_id::text=lower($4->>'assigneeId'))
 AND (NOT $4?'issueType' OR issue_type=$4->>'issueType')
 AND (NOT $4?'priority' OR priority=$4->>'priority')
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
	items := collect[object](q, projection+listFilter, append(q.visibility(), filters, after, last, q.limit+1)...)
	q.output = object{}
	if len(items) > q.limit {
		items = items[:q.limit]
		row := items[q.limit-1]
		position := row["updatedAt"].(string) + "|" + row["ticketId"].(string)
		q.output["nextCursor"] = base64.RawURLEncoding.EncodeToString([]byte(position + "|" + bind(position)))
	}
	for _, item := range items {
		q.present(item, false)
	}
	if items == nil {
		items = []object{}
	}
	q.output["items"] = items
}

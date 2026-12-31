package api

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Filter local identifiers before making any remote calls. A denied source
// contributes neither a row nor a cursor, count, or page boundary.
const externalRows = `SELECT jsonb_build_object('ticketId',t.id,'displayKey',t.display_key,'workflowVersionId',t.workflow_version_id,'saved',t.source_revision,
 'inputRevision',t.input_revision,'controlVersion',t.control_version,'round',t.round,'control',t.control,
 'blocked',t.write_blocked,'progress',t.progress,'version',t.row_version::text,'updatedAt',t.updated_at,
 'critical',coalesce(t.severity='S1',false),'overdue',coalesce(t.due_at<statement_timestamp(),false),
 'through',(SELECT max(o.external_ref::timestamptz) FROM operation_receipts o WHERE o.action='markRead'
 AND o.state='recorded' AND o.actor_ref=$1 AND o.target_ref=t.id::text),
 'binding',s.binding_id,'ref',s.external_id)
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled
 WHERE s.kind<>'native' AND NOT s.external_deleted `

func (e *externalTicket) project(q *request, detail bool) object {
	r, i, b := e.row, e.issue, e.binding
	state, progress := "open", r["progress"]
	if progress == "pending" || progress == "analysis" {
		progress = "received"
	}
	if i.Closed {
		state, progress = "closed", "completed"
	} else if progress == "completed" {
		progress = "manual"
	}
	at := activity(r)
	if i.UpdatedAt.After(at) {
		at = i.UpdatedAt
	}
	through, _ := r["through"].(string)
	read, _ := time.Parse(time.RFC3339Nano, through)
	actions := []string{}
	if e.commentAllowed(q) {
		actions = append(actions, "reply")
	}
	if q.editor() && (q.kind == "session" || slices.Contains(q.scopes, "tickets:write")) {
		actions = append(actions, "reconcile")
		if e.canTakeover() {
			actions = append(actions, "takeover")
		}
	}
	m := object{"ticketId": e.tid, "displayKey": r["displayKey"], "summary": i.Title,
		"source":     object{"connectionId": b.ID, "externalId": i.ID, "sourceRevision": i.Revision},
		"sourceKind": b.Kind, "sourceState": state, "sourceRevision": i.Revision, "inputRevision": r["inputRevision"],
		"control": r["control"], "controlVersion": r["controlVersion"], "round": r["round"], "progress": progress,
		"updatedAt": at.UTC().Format(time.RFC3339Nano), "allowedActions": actions, "unread": read.Before(at),
		"attachmentCount": len(i.Attachments), "messageCount": len(i.Messages),
		"version": hash(r["version"], b.Version, b.Grant.Version, b.Grant.GrantVersion, i.Revision, e.actor)}
	if !detail {
		m["status"] = state
		return m
	}
	desc := i.Description
	if strings.TrimSpace(desc) == "" {
		desc = "來源未提供說明"
	}
	m["original"] = object{"summary": i.Title, "description": desc}
	m["tasks"], m["timeline"] = []object{}, []object{}
	m["waitingFor"], m["nextStep"] = "team", "請至來源系統追蹤處理進度"
	if i.Closed {
		m["waitingFor"], m["nextStep"], m["closureReason"] = "none", "來源已結案", "source"
	}
	return m
}

func (q *request) externalDetail(tid string) object {
	e := q.external
	require(e.tid == tid, 404)
	sql := externalRows + " AND t.id=$2"
	if q.r.Method != "GET" {
		sql += " FOR UPDATE OF t"
	}
	e.row = q.one(sql, q.actor, tid)
	m := e.project(q, true)
	if q.team() && q.rpcID == nil {
		m["workflowVersionId"] = e.row["workflowVersionId"]
	}
	if q.team() && q.rpcID == nil && !e.issue.Closed && m["progress"] == "manual" {
		if m["control"] == "manual_takeover" {
			m["nextStep"] = "已由人工接手，請至來源系統處理"
		} else {
			e.presentAssessment(m, e.analysis(q))
		}
	}
	q.tag(m, q.actor, q.kind, e.issue, q.deliveryStamp(tid))
	return m
}

func (e *externalTicket) matches(m object, f map[string]string) bool {
	i := e.issue
	overdue := !i.Closed && e.row["overdue"] == true
	latestAuthor, latestAt := i.ReporterID, time.Time{}
	for _, message := range i.Messages {
		if !message.CreatedAt.Before(latestAt) {
			latestAuthor, latestAt = message.AuthorID, message.CreatedAt
		}
	}
	flags := map[string]bool{
		"unread": m["unread"] == true, "replyNeeded": !i.Closed && latestAuthor == i.ReporterID,
		"reportedByMe": e.actor == i.ReporterID, "overdue": overdue,
		"criticalOrOverdue": overdue || e.row["critical"] == true,
		"awaitingHuman":     !i.Closed && m["control"] == "awaiting_human",
	}
	for k, v := range f {
		switch k {
		case "sourceKind", "sourceState", "status", "progress", "control":
			if m[k] != v {
				return false
			}
		case "connectionId":
			if !strings.EqualFold(v, e.binding.ID) {
				return false
			}
		case "projectRef":
			if v != e.binding.ProjectRef {
				return false
			}
		case "label":
			if !slices.Contains(i.Labels, v) {
				return false
			}
		case "component":
			if !slices.Contains(i.Components, v) {
				return false
			}
		case "issueType":
			if i.IssueType != v {
				return false
			}
		case "priority":
			if i.Priority != v {
				return false
			}
		case "keyword":
			if !strings.Contains(strings.ToLower(i.Title+" "+i.Description+" "+m["displayKey"].(string)), strings.ToLower(v)) {
				return false
			}
		default:
			flag, ok := flags[k]
			if !ok || strconv.FormatBool(flag) != v {
				return false
			}
		}
	}
	return true
}

func activity(m object) time.Time {
	t, err := time.Parse(time.RFC3339Nano, m["updatedAt"].(string))
	check(err)
	return t
}

func (q *request) mergeExternal(items []object, f map[string]string, after any, last string) []object {
	if f["sourceKind"] == "builtin" || f["assigneeId"] != "" || q.member == "" || q.kind == "service" {
		return items
	}
	rows := collect[object](q, externalRows+` AND ($2='' OR b.kind=$2) AND ($3='' OR b.id::text=lower($3)) AND ($4='' OR b.project_ref=$4) ORDER BY t.id`, q.actor, f["sourceKind"], f["connectionId"], f["projectRef"])
	for _, e := range q.lookupExternals(rows) {
		m := e.project(q, false)
		if t, ok := after.(time.Time); ok && (activity(m).After(t) || activity(m).Equal(t) && e.tid <= last) {
			continue
		}
		if e.matches(m, f) {
			items = append(items, m)
		}
	}
	if len(rows) > 0 {
		slices.SortFunc(items, func(a, b object) int {
			if d := activity(b).Compare(activity(a)); d != 0 {
				return d
			}
			return strings.Compare(a["ticketId"].(string), b["ticketId"].(string))
		})
	}
	return items
}

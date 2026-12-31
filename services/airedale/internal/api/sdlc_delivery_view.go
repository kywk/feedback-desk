package api

import "slices"

const deliveryStampSQL = `SELECT coalesce(jsonb_object_agg(id,row_version),'{}'::jsonb) FROM work_items WHERE ticket_id=$1`

func (q *request) deliveryStamp(tid string) object {
	return q.one(deliveryStampSQL, tid)
}

func (q *request) projectDelivery(m object) {
	tid := m["ticketId"].(string)
	cards := q.ticketCards(tid)
	s := q.deliveryState(tid)
	m["workItems"] = cards
	actions, _ := m["allowedActions"].([]string)
	native := m["sourceKind"] == "builtin"
	entry := s.flow.Node(s.flow.EntryNodeID)
	if entry.Processor.Type == "ai" && s.manual() {
		entry = s.flow.Node(entry.Processor.ManualNodeID)
	}
	if q.editor() && !s.blocked && m["sourceState"] != "closed" && m["status"] != "waiting" && entry.Human() && slices.Contains(q.roles, entry.Processor.Role) && q.eligibleStage(entry) && (native || q.external.canTakeover()) {
		actions = append(actions, "create_work_item")
	}
	ready := s.ready()
	manual := s.manual()
	if s.engineering || s.blocked || manual && (!ready || len(cards) != len(s.cards)) || !manual && len(s.cards) != 1 {
		actions = slices.DeleteFunc(actions, func(a string) bool { return a == "request_confirmation" })
	}
	if manual {
		actions = slices.DeleteFunc(actions, func(a string) bool { return a == "analyze" || a == "guide" || a == "retry" || a == "return_ai" })
	}
	m["allowedActions"] = actions
	d := object{"development": "pending", "delivery": "pending", "verification": "pending", "acceptance": "not_requested"}
	m["delivery"] = d
	if ready {
		d["development"] = "completed"
	}
	if s.saved["returned"] == m["round"] {
		d["acceptance"] = "returned"
	}
	if !native {
		return
	}
	accepted := m["status"] == "resolved"
	if accepted || m["status"] == "waiting" && (s.current(m) && ready || s.saved["stamp"] == nil && q.verifiedInvitation(tid)) {
		d["development"], d["delivery"], d["verification"], d["acceptance"] = "completed", "delivered", "passed", "requested"
		if accepted {
			d["acceptance"] = "accepted"
		}
	}
}

// Build a new object so a new field in the team projection cannot escape.
// All text comes from an explicitly public message or an approved summary.
func (q *request) publicTicket(m object) object {
	tid := m["ticketId"].(string)
	stage := "processing"
	actions := []string{}
	results := []object{}
	questions := []object{}
	p := object{}
	if m["sourceKind"] == "builtin" {
		actions = q.allowedActions(m, false)
		actions = slices.DeleteFunc(actions, func(a string) bool {
			return !slices.Contains([]string{"reply", "supplement", "help", "resolved", "unresolved"}, a)
		})
	} else if a, ok := m["allowedActions"].([]string); ok && slices.Contains(a, "reply") {
		actions = append(actions, "reply")
	}
	switch {
	case m["status"] == "resolved":
		stage = "accepted"
	case m["sourceState"] == "closed":
		stage = "closed"
	case m["status"] == "waiting":
		stage = "waiting_confirmation"
	case m["progress"] == "received":
		stage = "received"
	case m["sourceKind"] == "builtin" && m["progress"] == "waiting_input":
		stage = "waiting_input"
	}
	if m["sourceKind"] == "builtin" && (stage == "waiting_input" || stage == "waiting_confirmation" || stage == "accepted" || m["status"] == "expired") {
		info := q.one(`SELECT jsonb_strip_nulls(jsonb_build_object(
 'message',(SELECT jsonb_build_object('text',left(msg.body,4000),'origin',msg.origin)
 FROM messages msg JOIN report_events e ON e.message_id=msg.id AND e.report_id=msg.report_id AND e.kind='comment.created'
 WHERE msg.report_id=t.id AND msg.visibility='public' AND msg.deleted_at IS NULL AND msg.author_kind<>'reporter'
 AND e.snapshot->'round'=to_jsonb(t.round) AND e.snapshot->>'inputRevision'=t.input_revision
 AND (CASE WHEN t.progress='waiting_input' THEN e.snapshot->>'progress'='waiting_input' AND e.actor_ref='agent:pm'
 ELSE e.revision=(SELECT max(revision) FROM report_events WHERE report_id=t.id AND payload->>'action'='request_confirmation') END)
 ORDER BY e.revision DESC LIMIT 1),
 'manual',t.manual_delivery?'stamp',
 'results',CASE WHEN t.manual_delivery->'round'=to_jsonb(t.round) AND t.manual_delivery->>'input'=t.input_revision
 AND t.manual_delivery->'stamp'=(`+deliveryStampSQL+`)
 AND (t.manual_delivery->'control'=to_jsonb(t.control_version) OR $2)
 THEN t.manual_delivery->'publicResults' END)) FROM tickets t WHERE t.id=$1`, tid, stage == "accepted" || m["status"] == "expired")
		if msg, ok := info["message"].(object); ok {
			if stage == "waiting_input" {
				questions = append(questions, msg)
			} else {
				p["approvedSummary"] = msg
			}
		}
		if stage == "waiting_input" && len(questions) == 0 {
			stage = "processing"
		}
		if published, ok := info["results"].([]any); ok {
			for _, v := range published {
				result := v.(object)
				results = append(results, object{"publicId": result["publicId"], "summary": object{"text": result["summary"], "origin": "human"}})
			}
		} else if stage == "waiting_confirmation" && (info["manual"] == true || !q.verifiedInvitation(tid)) {
			actions = slices.DeleteFunc(actions, func(a string) bool { return a == "resolved" })
		}
	}
	p["stage"], p["questions"], p["results"], p["allowedActions"] = stage, questions, results, actions
	return object{"ticketId": tid, "displayKey": m["displayKey"], "updatedAt": m["updatedAt"], "publicProgress": p}
}

// Inspection has its own actions and ETag. Incremental changes retain only
// event metadata and the current public progress for the authorized source.
func (q *request) publicProgress(tid string, ext *externalTicket) object {
	var m object
	if ext != nil {
		ext.row = q.one(externalRows+" AND t.id=$2", q.actor, tid)
		m = ext.project(q, false)
	} else {
		m = q.one(`SELECT jsonb_build_object('ticketId',t.id,'sourceKind','builtin','reporterRef',r.reporter_ref,
  'progress',t.progress,'control',t.control,'status',r.status,'sourceState',
  CASE WHEN r.status IN ('resolved','closed','expired') THEN 'closed' ELSE 'open' END)
  FROM tickets t JOIN reports r ON r.id=t.id WHERE t.id=$1 AND r.deleted_at IS NULL`, tid)
	}
	p := q.publicTicket(m)["publicProgress"].(object)
	if q.kind == "inspection" {
		p["allowedActions"] = []string{}
	}
	return p
}

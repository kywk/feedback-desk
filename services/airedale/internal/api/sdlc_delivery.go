package api

import (
	"maps"
	"slices"
	"unicode/utf8"
)

func deliveryVersion(v object) string {
	require(len(v) == 2, 400)
	sdlcPositive(v, "revision")
	return sdlcID(v, "resultId")
}

func deliveryText(m object, k string) {
	require(utf8.RuneCountInString(sdlcString(m, k)) <= 4000, 400)
}

func confirmationInput(m object) {
	base := maps.Clone(m)
	delete(base, "delivery")
	fields(base, "action body", "preventAutoClose")
	if m["delivery"] == nil {
		return
	}
	d, _ := m["delivery"].(object)
	deliveryText(d, "target")
	deliveryText(d, "verification")
	results, _ := d["results"].([]object)
	require(len(results) > 0 && d["confirmed"] == true, 400)
	seen := map[string]any{}
	for _, v := range results {
		k := deliveryVersion(v)
		require(seen[k] == nil, 400)
		seen[k] = v["revision"]
	}
	if d["publicResults"] == nil {
		require(len(d) == 4, 400)
		return
	}
	public, ok := d["publicResults"].([]object)
	require(ok && len(d) == 5, 400)
	for _, p := range public {
		v, _ := p["version"].(object)
		require(len(p) == 2 && seen[deliveryVersion(v)] == v["revision"], 400)
		deliveryText(p, "summary")
		delete(seen, v["resultId"].(string))
	}
}

func acceptanceInput(m object) string {
	base := maps.Clone(m)
	delete(base, "publicResultIds")
	fields(base, "outcome", "comment")
	action := m["outcome"].(string)
	choices([]string{action}, "resolved unresolved help")
	if m["publicResultIds"] != nil {
		require(action == "unresolved" && m["comment"] != nil && len(sdlcIDs(m, "publicResultIds")) > 0, 400)
	}
	return action
}

// The ticket lock serializes item mutations. A completion opens an end visit,
// so the submitted result belongs to the preceding human visit.
type deliveryState struct {
	workflowVersionID    string
	flow                 manualFlow
	saved                object
	cards                []object
	engineering, blocked bool
}

func (q *request) deliveryState(tid string) deliveryState {
	var s deliveryState
	check(q.row(`SELECT v.id,v.definition,t.manual_delivery,
 EXISTS(SELECT FROM repair_plans WHERE ticket_id=t.id)
 OR EXISTS(SELECT FROM item_repositories r JOIN work_items i ON i.id=r.work_item_id WHERE i.ticket_id=t.id),
 t.write_blocked OR t.control<>'active' OR EXISTS(
 SELECT FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id WHERE i.ticket_id=t.id AND r.released_at IS NULL)
 OR EXISTS(
 SELECT FROM tasks k LEFT JOIN task_attempts a ON a.task_id=k.id WHERE k.ticket_id=t.id
 AND (a.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked') OR a.id IS NULL AND NOT k.write_blocked))
 FROM tickets t JOIN workflow_versions v ON v.id=t.workflow_version_id WHERE t.id=$1`, tid).Scan(&s.workflowVersionID, &s.flow, &s.saved, &s.engineering, &s.blocked))
	s.cards = collect[object](q, `SELECT jsonb_build_object('id',i.id,'stamp',i.row_version,'state',i.state,
 'optional',i.manual_detail->'_optional','processor',i.processor,
 'blocked',i.write_blocked,'version',r.value->'version','node',v.node_id,
 'record',r.value,'ticket',jsonb_build_object('ticketId',t.id,'workflowVersionId',t.workflow_version_id,
 'sourceRevision',CASE WHEN t.progress='waiting_confirmation' AND t.manual_delivery->'stamp'->i.id::text=to_jsonb(i.row_version)
 THEN t.manual_delivery->>'approvalSource' ELSE t.source_revision END,'inputRevision',t.input_revision,'controlVersion',t.control_version,'round',t.round))
 FROM work_items i JOIN tickets t ON t.id=i.ticket_id
 LEFT JOIN LATERAL (SELECT value FROM jsonb_array_elements(i.manual_detail->'results') WITH ORDINALITY a(value,n)
 WHERE value->'valid'='true' AND value#>>'{current,workItemId}'=i.id::text
 AND value#>>'{current,inputRevision}'=i.input_revision
 AND NOT EXISTS(SELECT FROM jsonb_array_elements_text(value#>'{result,evidenceIds}') e(id)
 WHERE NOT EXISTS(SELECT 1 `+itemEvidenceSQL+` AND a.report_id=i.ticket_id AND a.id=e.id::uuid))
 AND value#>>'{ticket,ticketId}'=t.id::text AND value#>>'{ticket,workflowVersionId}'=t.workflow_version_id::text
 AND ((value#>>'{ticket,inputRevision}'=t.input_revision AND value#>'{ticket,round}'=to_jsonb(t.round)
 AND value#>'{ticket,controlVersion}'=to_jsonb(t.control_version))
 OR (t.manual_delivery->'carry'->i.id::text=value->'version'
 AND t.manual_delivery->>'input'=t.input_revision AND t.manual_delivery->'control'=to_jsonb(t.control_version)))
 ORDER BY n DESC LIMIT 1) r ON true
 LEFT JOIN stage_visits v ON v.work_item_id=i.id AND v.id::text=r.value#>>'{current,visit,visitId}'
 WHERE i.ticket_id=$1 ORDER BY i.id`, tid)
	for _, c := range s.cards {
		if r, ok := c["record"].(object); ok {
			if !q.lineage().result(r) {
				s.blocked = true
				delete(c, "version")
				delete(c, "record")
				delete(c, "ticket")
				continue
			}
			c["approved"] = q.released(itemTicket{id: tid, flow: s.flow, version: c["ticket"].(object)}, r)
		}
		delete(c, "record")
		delete(c, "ticket")
		if node, ok := c["node"].(string); ok && !q.eligibleStage(s.flow.Node(node)) {
			s.blocked = true
		}
	}
	return s
}

func (s deliveryState) manual() bool {
	return s.flow.Node(s.flow.EntryNodeID).Human() || slices.ContainsFunc(s.cards, func(c object) bool { return c["processor"] == "human" })
}

func (s deliveryState) ready() bool {
	required := false
	for _, c := range s.cards {
		if c["optional"] == true {
			if c["state"] == "stopping" || c["state"] == "reconciliation_required" {
				return false
			}
			continue
		}
		required = true
		node, _ := c["node"].(string)
		n := s.flow.Node(node)
		if c["state"] != "completed" || c["blocked"] != false || c["version"] == nil || !n.Human() || requiresApproval(n) && c["approved"] != true {
			return false
		}
	}
	return required
}

func (s deliveryState) stamp() object {
	stamps := map[string]any{}
	for _, c := range s.cards {
		stamps[c["id"].(string)] = c["stamp"]
	}
	return stamps
}

func (s deliveryState) current(m object) bool {
	return hash(s.saved["stamp"]) == hash(s.stamp()) && s.saved["round"] == m["round"] && s.saved["input"] == m["inputRevision"] && s.saved["control"] == m["controlVersion"]
}

func (q *request) requestDelivery(tid string, m object) {
	s := q.deliveryState(tid)
	require(!s.engineering && !s.blocked, 409)
	d, _ := q.input["delivery"].(object)
	if d == nil {
		require(!s.manual() && s.flow.Node(s.flow.EntryNodeID).Processor.Type == "ai" && len(s.cards) == 1, 409)
		return
	}
	require(q.kind == "session" && q.editor(), 403)
	require(s.ready() && len(q.ticketCards(tid)) == len(s.cards), 409)
	versions := d["results"].([]object)

	expected := map[string]bool{}
	for _, c := range s.cards {
		if c["optional"] != true {
			expected[hash(c["version"])] = true
		}
	}
	require(len(versions) == len(expected), 409)
	for _, v := range versions {
		require(expected[hash(v)], 409)
	}
	saved := maps.Clone(d)
	saved["stamp"], saved["round"], saved["input"], saved["control"] = s.stamp(), m["round"], m["inputRevision"], m["controlVersion"]
	// The invitation itself advances the native report revision. Keep
	// its exact pre-invitation source for rechecking the frozen ballots.
	saved["approvalSource"] = m["sourceRevision"]
	saved["receiptId"] = q.receipt
	saved["carry"] = s.saved["carry"]
	public := []object{}
	entries, _ := d["publicResults"].([]object)
	for _, p := range entries {
		entry := maps.Clone(p)
		entry["publicId"] = id()
		public = append(public, entry)
	}
	saved["publicResults"] = public
	q.exec("UPDATE tickets SET manual_delivery=$2 WHERE id=$1", tid, saved)
}

// Only the receipt that actually opened this confirmation can attest a
// non-manual delivery. A bare waiting status is never proof of verification.
func (q *request) verifiedInvitation(tid string) bool {
	var ok bool
	check(q.row(`SELECT EXISTS(SELECT FROM (
 SELECT payload->>'receiptId' rid,snapshot FROM report_events
 WHERE report_id=$1 AND payload->>'action'='request_confirmation' ORDER BY revision DESC LIMIT 1) e
 JOIN tickets t ON t.id=$1 WHERE e.snapshot->>'inputRevision'=t.input_revision
 AND e.snapshot->'round'=to_jsonb(t.round) AND e.snapshot->'controlVersion'=to_jsonb(t.control_version)
 AND (EXISTS(SELECT FROM repair_invitations a JOIN LATERAL
 (SELECT * FROM repair_verifications WHERE ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1) v
 ON (v.plan_id,v.environment_id,v.evidence_digest)=(a.plan_id,a.environment_id,a.evidence_digest)
 WHERE a.ticket_id=t.id AND a.receipt_id::text=e.rid AND v.state='passed'
 AND a.plan_id=(SELECT id FROM repair_plans WHERE ticket_id=t.id ORDER BY created_at DESC,id DESC LIMIT 1)
 AND NOT EXISTS(SELECT FROM repair_stops WHERE ticket_id=t.id AND plan_id=a.plan_id))
 OR EXISTS(SELECT FROM pm_publications p WHERE p.ticket_id=t.id AND p.receipt_id::text=e.rid AND kind='reply')
 AND NOT EXISTS(SELECT FROM repair_plans WHERE ticket_id=t.id)))`, tid).Scan(&ok))
	return ok
}

func (q *request) acceptDelivery(tid string, m object, action string) {
	require(action != "resolved" || m["status"] == "waiting", 409)
	s := q.deliveryState(tid)
	p := q.engineeringPlan(tid)
	if p.ID != "" && action == "resolved" {
		require(p.Acceptance == "invited", 409)
	}
	if p.ID != "" && p.Acceptance == "invited" {
		var latest string
		check(q.row(`SELECT coalesce((SELECT payload->>'receiptId' FROM report_events WHERE report_id=$1
 AND payload->>'action'='request_confirmation' ORDER BY revision DESC LIMIT 1),'')`, tid).Scan(&latest))
		require(latest == p.Invitation, 409)
		require(!s.blocked && p.Ticket["inputRevision"] == m["inputRevision"] && p.Ticket["round"] == m["round"] && p.Ticket["controlVersion"] == m["controlVersion"] && q.input["publicResultIds"] == nil, 409)
		p.ticket.id = tid
		p.Acceptance = "rejected"
		if action == "resolved" {
			p.Acceptance = "accepted"
		}
		p.Proof = q.receipt
		p.save(q)
		return
	}
	if action == "resolved" {
		require(!s.blocked, 409)
		if s.saved["stamp"] == nil {
			require(q.verifiedInvitation(tid), 409)
			return
		}
		require(!s.engineering && s.current(m) && s.ready(), 409)
		return
	}
	ids, _ := q.input["publicResultIds"].([]string)
	if len(ids) > 0 {
		require(!s.engineering && s.current(m) && s.ready(), 409)
	}
	if s.saved["stamp"] == nil {
		return
	}
	selected := map[string]bool{}
	public, _ := s.saved["publicResults"].([]any)
	for _, raw := range public {
		p := raw.(object)
		if slices.Contains(ids, p["publicId"].(string)) {
			selected[hash(p["version"])] = true
		}
	}
	require(len(selected) == len(ids), 409)
	carry := q.returnCards(tid, s, selected, "驗收退回")
	q.exec(`UPDATE tickets SET manual_delivery=jsonb_build_object('carry',$2::jsonb,'control',control_version,
 'input','i'||(substring(input_revision FROM 2)::bigint+1),'returned',round+1) WHERE id=$1`, tid, carry)
}

// A new input invalidates completed work too. Give it a fresh visit so
// the next result can be submitted without reusing the old end visit.
func (q *request) invalidateDelivery(tid string) {
	var completed bool
	check(q.row("SELECT EXISTS(SELECT FROM work_items WHERE ticket_id=$1 AND state='completed' AND processor='human')", tid).Scan(&completed))
	if !completed {
		return
	}
	s := q.deliveryState(tid)
	if !s.manual() && s.saved["stamp"] == nil && s.saved["carry"] == nil {
		return
	}
	q.returnCards(tid, s, nil, "需求已更新")
	q.exec("UPDATE tickets SET manual_delivery=NULL WHERE id=$1", tid)
}

func (q *request) returnCards(tid string, s deliveryState, selected map[string]bool, reason string) object {
	carry := object{}
	// A partial rejection follows result versions across cards and stages.
	if len(selected) > 0 {
		roots := []object{}
		for _, c := range s.cards {
			if selected[hash(c["version"])] {
				roots = append(roots, c["version"].(object))
			}
		}
		for _, version := range collect[object](q, invalidVersions+" SELECT version FROM invalid", tid, roots) {
			selected[hash(version)] = true
		}
	}
	for _, c := range s.cards {
		if c["optional"] == true || c["state"] != "completed" || c["blocked"] == true {
			continue
		}
		item := c["id"].(string)
		if len(selected) > 0 && !selected[hash(c["version"])] {
			carry[item] = c["version"]
			continue
		}
		node, _ := c["node"].(string)
		if node == "" {
			node = s.flow.EntryNodeID
		}
		require(s.flow.Node(node).Human(), 409)
		visit := id()
		q.exec(`UPDATE work_items SET state='waiting_human',waiting_reason=$3,current_visit_id=$2,
  input_revision='i'||(substring(input_revision FROM 2)::bigint+1),control_version=control_version+1,
  manual_detail=jsonb_set(manual_detail || jsonb_build_object('_roundStart',clock_timestamp()),'{results}',coalesce((SELECT jsonb_agg(value||'{"valid":false}'::jsonb ORDER BY n)
  FROM jsonb_array_elements(manual_detail->'results') WITH ORDINALITY a(value,n)),'[]')) WHERE id=$1`, item, visit, reason)
		q.enterItem(itemTicket{id: tid, version: object{"workflowVersionId": s.workflowVersionID}}, item, visit, node)
	}
	return carry
}

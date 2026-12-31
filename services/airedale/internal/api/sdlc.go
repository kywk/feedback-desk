package api

import (
	"errors"
	"slices"
	"time"

	"airedale/internal/repository"
	"github.com/jackc/pgx/v5"
)

func registerSDLC(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/board", "readBoard", readBoard)
	add("POST /api/v1/workspaces/{workspaceId}/work-items/{id}/actions", "actOnWorkItem", actOnWorkItem)
	add("GET /api/v1/workspaces/{workspaceId}/work-items/{id}", "readWorkItem", readWorkItem)
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/work-items", "createWorkItem", createWorkItem)
	add("POST /api/v1/workspaces/{workspaceId}/work-items/{id}/transitions", "transitionWorkItem", transitionWorkItem)
}

type itemTicket struct {
	id, key, priority, ref  string
	version                 object
	flow                    manualFlow
	writable, overdue, help bool
}

func (q *request) itemTicket(item string) itemTicket {
	q.authenticate()
	q.enter()
	q.actor = q.member
	require(q.team() && (q.op == "readWorkItem" || q.editor()), 403)
	return q.scopedItemTicket(item)
}

// Resolve the parent under RLS after authenticating the workspace member.
// Lock the ticket before the item for both direct access and receipt lookup.
func (q *request) scopedItemTicket(item string) itemTicket {
	t := itemTicket{id: q.r.PathValue("ticketId")}
	if item != "" {
		check(q.row("SELECT ticket_id FROM work_items WHERE id=$1", item).Scan(&t.id))
	}
	var ok bool
	q.external, ok = q.ticketAccess(t.id)
	require(ok, 404)
	if q.external == nil {
		q.nativeBinding()
	} else {
		q.binding = q.external.binding.ID
	}
	// Preserve readTicket's ETag for create. Other cards do not depend on
	// ticket activity, counts, or the ticket's presentation version.
	if item == "" {
		q.readTicket(t.id)
	}
	return q.loadItemTicket(t.id)
}

// Caller holds live source authorization. This path must never read the parent projection.
func (q *request) loadItemTicket(tid string) itemTicket {
	t := itemTicket{id: tid}
	lock := " FOR UPDATE OF t"
	if q.r.Method == "GET" {
		lock = " FOR SHARE OF t"
	}
	check(q.row("SELECT "+ticketProjection+` WHERE t.id=$1 AND s.binding_id=$2 AND (s.kind='native')=$3 AND ((s.kind='native' AND r.id=t.id AND r.deleted_at IS NULL)
 OR (s.kind<>'native' AND NOT s.external_deleted))`+lock, t.id, q.binding, q.external == nil).Scan(&t.version, &t.flow, &t.ref, &t.key, &t.priority, &t.overdue, &t.help, &t.writable))
	if q.external != nil {
		t.writable = t.writable && !q.external.issue.Closed && q.external.issue.Revision == t.version["sourceRevision"]
	}
	return t
}

func (q *request) itemRepositories(ids []string) {
	for _, rid := range ids {
		var config object
		if q.board != nil {
			config = q.board.repoConfigs[rid]
			require(config != nil, 404)
		} else {
			check(q.row("SELECT config FROM repositories WHERE id=$1 FOR SHARE", rid).Scan(&config))
		}
		c, ok := repository.Decode(config)
		require(ok, 404)
		allowed := false
		for _, r := range c.Rules {
			if r.Action != "read" || len(r.Sources) > 0 && !slices.Contains(r.Sources, q.binding) || len(r.Modules) > 0 || len(r.Keywords) > 0 {
				continue
			}
			require(r.Effect == "allow" || r.Pattern != "**", 404)
			allowed = allowed || r.Effect == "allow"
		}
		require(allowed, 404)
		_, err := repository.LockSource(q.ctx, q.tx, q.org, q.ws, c, "")
		if q.op == "readOverview" && err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, repository.ErrDenied) {
			require(false, 503)
		}
		require(err == nil, 404)
	}
}

func (q *request) dependenciesReady(tid, mode string, ids []string) bool {
	if q.board != nil && len(ids) > 0 {
		done := 0
		for _, id := range ids {
			r := q.board.items[id]
			require(r != nil && r.tid == tid, 404)
			q.board.requireRepositories(q, id)
			if r.view["state"] == "completed" && !r.blocked {
				done++
			}
		}
		return done == len(ids) || mode == "any" && done > 0
	}
	if len(ids) == 0 {
		return mode == "all"
	}
	var total, done int
	check(q.row(`SELECT count(*),count(*) FILTER(WHERE state='completed' AND NOT write_blocked)
 FROM (SELECT state,write_blocked FROM work_items WHERE ticket_id=$1 AND id=ANY($2::uuid[]) ORDER BY id FOR SHARE) d`, tid, ids).Scan(&total, &done))
	require(total == len(ids), 404)
	q.itemRepositories(collect[string](q, `SELECT DISTINCT repository_id FROM item_repositories WHERE work_item_id=ANY($1::uuid[]) ORDER BY repository_id`, ids))
	return done == total || mode == "any" && done > 0
}

func (q *request) itemView(t itemTicket, item string) object {
	view := q.projectItem(t, item, true)
	q.tag(q.actor, view)
	return view
}

func (q *request) projectItem(t itemTicket, item string, full bool) object {
	lock := " FOR UPDATE OF i"
	if q.r.Method == "GET" {
		lock = " FOR SHARE OF i"
	}
	var view object
	var blocked, submitted bool
	var mode, assignee string
	var deps []string
	if q.board != nil {
		row := q.board.items[item]
		view, blocked, submitted, mode, assignee, deps = row.view, row.blocked, row.submitted, row.mode, row.assignee, row.deps
		q.board.requireRepositories(q, item)
	} else {
		check(q.row(`SELECT p.* FROM (SELECT $4::jsonb AS version) parent CROSS JOIN LATERAL (`+itemProjection+` WHERE i.ticket_id=$1 AND i.id=$2 AND i.workflow_version_id=$3`+lock+") p", t.id, item, t.version["workflowVersionId"], t.version).Scan(&view, &blocked, &submitted, &mode, &assignee, &deps))
		q.itemRepositories(collect[string](q, "SELECT repository_id FROM item_repositories WHERE work_item_id=$1 ORDER BY repository_id", item))
	}
	ready := q.dependenciesReady(t.id, mode, deps)
	if q.board != nil {
		r := q.board.items[item]
		q.board.ready[item] = !slices.ContainsFunc(q.board.active[item], func(d object) bool { return d["state"] == "checking" }) && t.writable && ready && !blocked && !r.busy && !r.stopping && !r.unknown && !slices.Contains([]any{"completed", "paused", "failed", "stopping", "reconciliation_required", "agent_running"}, view["state"])
	}
	if q.op == "readAgentClaim" || q.op == "claimWorkItem" || q.op == "confirmAgentAcceptance" {
		require(ready, 409)
	}
	view["ticket"] = t.version
	view["dependencies"] = object{"mode": mode, "itemIds": deps}
	if q.editor() && assignee != "" {
		view["assignee"] = assignee
	}
	if view["state"] == "waiting_dependency" && ready {
		if view["processor"] == "ai" {
			view["state"], view["waitingReason"] = "waiting_agent", "等待代理處理"
		} else {
			view["state"], view["waitingReason"] = "waiting_human", "等待人工處理"
		}
	}
	q.itemActions(t, item, view, blocked, ready, submitted, assignee)
	if full && (q.editor() || q.humanReviewer()) {
		detail := q.itemHistory(item)
		q.projectHistory(t, view, detail)
		l := q.lineage()
		detail["results"] = slices.DeleteFunc(asList(detail["results"]), func(v any) bool { return !l.result(v.(object)) })
		detail["runs"] = slices.DeleteFunc(asList(detail["runs"]), func(v any) bool { return !l.result(v.(object)) })
		// Membership can outlive repository grants or a workflow transfer.
		for _, raw := range asList(detail["joins"]) {
			ids := stringList(raw.(object)["memberIds"])
			q.itemRepositories(collect[string](q, "SELECT DISTINCT repository_id FROM item_repositories WHERE work_item_id=ANY($1::uuid[]) ORDER BY repository_id", ids))
		}
		for k := range detail {
			if len(k) > 0 && k[0] == '_' {
				delete(detail, k)
			}
		}
		detail["requirements"] = view["title"]
		detail["acceptanceCriteria"] = "核對本輪成果與驗證紀錄，交由原單驗收"
		detail["stops"] = q.stopChecks(item)
		view["detail"] = detail
	}
	q.decisionActions(t, item, view, full)
	return view
}

func readWorkItem(q *request) {
	item := q.r.PathValue("id")
	q.output = q.itemView(q.itemTicket(item), item)
}

// Authorize against the live card and its repositories, never the projection
// saved at write time. Only the receipt is returned and tagged.
func (q *request) itemReceipt(action, target string) {
	item, _ := q.output["resourceId"].(string)
	require(q.kind == "session" && q.editor() && uuid7.MatchString(item), 404)
	t := q.scopedItemTicket(item)
	view := q.itemView(t, item)
	if action != "createWorkItem" {
		require(target == item && (view["assignee"] == nil || view["assignee"] == q.user), 404)
	} else {
		require(target == t.id, 404)
	}
	q.output["ticketId"] = t.id
	q.etag = ""
}

func (q *request) enterItem(t itemTicket, item, visit, node string) time.Time {
	var entered time.Time
	check(q.row(`INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT $1,$2,$3,$4,$5,$6,coalesce(max(sequence),0)+1 FROM stage_visits WHERE work_item_id=$4 AND node_id=$6 RETURNING entered_at`, q.org, q.ws, visit, item, t.version["workflowVersionId"], node).Scan(&entered))
	return entered
}

func createWorkItem(q *request) {
	t := q.itemTicket("")
	m := q.input
	validateItemInput(m, true)
	require(q.match != "", 428)
	d := m["dependencies"].(object)
	deps := d["itemIds"].([]string)
	ready := q.dependenciesReady(t.id, d["mode"].(string), deps)
	repos, _ := m["repositoryIds"].([]string)
	q.itemRepositories(repos)
	var assignee string
	if m["assigneeId"] != nil {
		assignee = q.assignee("assign", nil).(string)
	}
	q.status = 201
	if q.replayItem(t, t.id) {
		return
	}
	q.precondition()
	require(hash(m["ticket"]) == hash(t.version), 412)
	entry := q.destination(t, t.flow.Node(t.flow.EntryNodeID))
	node := entry.NodeID
	require(t.writable && entry.Human() && slices.Contains(q.roles, entry.Processor.Role), 409)
	item, visit := id(), id()
	state, reason := "waiting_human", "等待人工處理"
	if !ready {
		state, reason = "waiting_dependency", "等待前置項目完成"
	}
	q.exec(`INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,
 display_key,title,priority,processor,assignee_id,state,waiting_reason,dependency_mode)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'human',nullif($10,'')::uuid,$11,$12,$13)`,
		q.org, q.ws, item, t.id, t.version["workflowVersionId"], visit, t.key+"-"+item, m["title"], t.priority, assignee, state, reason, d["mode"])
	q.enterItem(t, item, visit, node)
	for _, dep := range deps {
		q.exec("INSERT INTO item_dependencies(organization_id,workspace_id,ticket_id,work_item_id,depends_on_id) VALUES($1,$2,$3,$4,$5)", q.org, q.ws, t.id, item, dep)
	}
	for _, rid := range repos {
		q.exec("INSERT INTO item_repositories(organization_id,workspace_id,work_item_id,repository_id) VALUES($1,$2,$3,$4)", q.org, q.ws, item, rid)
	}
	// Invalidate any earlier delivery snapshot, including after a partial return.
	q.exec("UPDATE tickets SET manual_delivery=NULL WHERE id=$1", t.id)
	q.finishItem(t, item, "work_item.created", nil)
}

func transitionWorkItem(q *request) {
	item := q.r.PathValue("id")
	t := q.itemTicket(item)
	view := q.itemView(t, item)
	validateItemInput(q.input, false)
	require(q.match != "", 428)
	require(view["assignee"] == nil || view["assignee"] == q.user, 403)
	if q.replayItem(t, item) {
		return
	}
	q.precondition()
	require(hash(q.input["ticket"], q.input["expected"]) == hash(t.version, view["current"]), 412)
	step := q.input["transition"].(object)
	require(slices.ContainsFunc(view["nextSteps"].([]object), func(s object) bool { return s["event"] == step["event"] && s["targetNodeId"] == step["targetNodeId"] }), 409)
	detail := q.itemHistory(item)
	q.projectHistory(t, view, detail)
	x, _, ready := q.itemFacts(t, view, detail)
	detail = q.itemHistory(item)
	require(ready, 409)
	event := step["event"].(string)
	key := step["targetNodeId"].(string)
	current := view["current"].(object)
	if event == "return" || event == "skip" {
		if event == "return" {
			from := current["visit"].(object)["nodeId"].(string)
			edge := t.flow.Select(from, event, x)[0]
			require(q.returnTarget(t, item, edge, detail, x, true) == key, 409)
			q.invalidateReferences(t, item, returnSeeds(detail, edge.To))
			q.fenceDependants(item)
		}
		recordDecision(detail, current, event, q.input["reason"].(string))
		q.saveDetail(item, detail)
	}
	for _, d := range q.activeDecisions(item) {
		require(d["taken"] == true, 409)
		target := q.destination(t, t.flow.Resolve(key, x))
		require(target.Kind == "end" || target.Human(), 409)
		q.exec("UPDATE decisions SET state='resolved',revision=revision+1 WHERE id=$1", d["id"])
	}
	q.advance(t, item, t.flow.Resolve(key, x), x)
	q.finishItem(t, item, "work_item.transitioned", nil)
}

// A receipt is immutable. Its embedded projection may no longer be visible.
func (q *request) replayItem(t itemTicket, target string) bool {
	if !q.replay(target) {
		return false
	}
	old, _ := q.output["item"].(object)
	current, _ := old["current"].(object)
	item, _ := current["workItemId"].(string)
	require(uuid7.MatchString(item) && (q.op == "createWorkItem" || item == target), 409)
	q.output["item"] = q.itemView(t, item)
	q.etag = ""
	return true
}

func (q *request) finishItem(t itemTicket, item, kind string, extra object) {
	view := q.itemView(t, item)
	event := id()
	receipt := object{"operationId": q.receipt, "receiptId": q.receipt, "eventId": event, "state": "recorded"}
	q.output = object{"item": view, "receipt": receipt}
	payload := object{"schemaVersion": "1.0", "eventId": event, "organizationId": q.org, "workspaceId": q.ws,
		"occurredAt": time.Now().UTC(), "operationId": q.receipt, "receiptId": q.receipt, "kind": kind, "ticket": t.version, "current": view["current"]}
	for k, v := range extra {
		payload[k] = v
	}
	// Rebuild the live projection on replay. Do not duplicate private evidence in receipts.
	saved := object{"item": object{"current": view["current"]}, "receipt": receipt}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", saved, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$5,$6,$7,now(),0,0)`, event, q.org, q.ws, q.receipt, event, kind, payload)
	q.etag = ""
}

const ticketProjection = `jsonb_build_object('ticketId',t.id,'workflowVersionId',v.id,
 'sourceRevision',t.source_revision,'inputRevision',t.input_revision,'controlVersion',t.control_version,'round',t.round),
 v.definition,t.source_ref_id,t.display_key,coalesce(nullif(r.priority,''),'normal'),
 coalesce(t.due_at<now(),false),t.control='awaiting_human',
 NOT t.write_blocked AND t.control='active' AND t.progress<>'waiting_confirmation' AND
 CASE WHEN s.kind='native' THEN r.completed_at IS NULL AND r.confirmation_started_at IS NULL AND r.status IN ('open','in_progress','reopened','waiting') AND r.revision::text=t.source_revision
 ELSE NOT s.external_closed END
 FROM tickets t JOIN workflow_versions v ON v.id=t.workflow_version_id
 JOIN source_refs s ON s.id=t.source_ref_id JOIN source_bindings b ON b.id=s.binding_id AND b.enabled LEFT JOIN reports r ON r.id=s.report_id
`

const itemProjection = `SELECT jsonb_strip_nulls(jsonb_build_object('workspaceId',i.workspace_id,
 'current',jsonb_build_object('workItemId',i.id,'inputRevision',i.input_revision,'controlVersion',i.control_version,
 'visit',jsonb_build_object('visitId',v.id,'nodeId',v.node_id,'sequence',v.sequence,'enteredAt',v.entered_at)),
 'displayKey',i.display_key,'title',i.title,'priority',i.priority,'processor',i.processor,'state',i.state,
 'waitingReason',i.waiting_reason,'updatedAt',i.updated_at)),
 i.write_blocked, EXISTS(SELECT FROM jsonb_array_elements(i.manual_detail->'results') result
 WHERE result->'valid'='true'::jsonb AND result->'ticket'=parent.version
 AND result#>>'{current,visit,visitId}'=v.id::text AND result#>>'{current,inputRevision}'=i.input_revision
 AND NOT EXISTS(SELECT FROM jsonb_array_elements_text(result#>'{result,evidenceIds}') e(id)
 WHERE NOT EXISTS(SELECT 1 ` + itemEvidenceSQL + ` AND a.report_id=i.ticket_id AND a.id=e.id::uuid))),
 i.dependency_mode,coalesce((SELECT o.user_id::text FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE w.id=i.assignee_id),''),
 ARRAY(SELECT depends_on_id::text FROM item_dependencies WHERE work_item_id=i.id ORDER BY depends_on_id)
 FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id AND v.work_item_id=i.id AND v.workflow_version_id=i.workflow_version_id
`

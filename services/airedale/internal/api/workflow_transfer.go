package api

import (
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

func (q *request) workflowAccess(tid string) {
	var ok bool
	q.external, ok = q.ticketAccess(tid)
	require(ok, 404)
	if q.external == nil {
		q.nativeBinding()
	} else {
		q.binding = q.external.binding.ID
	}
	q.itemRepositories(collect[string](q, `SELECT DISTINCT r.repository_id FROM item_repositories r JOIN work_items i
 ON i.id=r.work_item_id WHERE i.ticket_id=$1 ORDER BY r.repository_id`, tid))
}

type workflowTransfer struct {
	ticket      object
	tid, target string
	stages      map[string]object
	mapping     map[string]string
	targets     map[string]string
}

func (q *request) beginTransfer(apply bool) *workflowTransfer {
	q.routingAdmin()
	require(q.editor(), 403)
	t := &workflowTransfer{tid: q.r.PathValue("ticketId"), mapping: map[string]string{}}
	q.workflowAccess(t.tid)
	q.readTicket(t.tid)
	m := q.input
	validateTicketVersion(m)
	t.target = sdlcID(m, "targetVersionId")
	if apply {
		workflowFields(m, "ticket targetVersionId previewId previewRevision reason", "")
		sdlcID(m, "previewId")
		sdlcPositive(m, "previewRevision")
		sdlcString(m, "reason")
	} else {
		workflowFields(m, "ticket targetVersionId", "mappings")
		if m["mappings"] != nil {
			for _, raw := range workflowList(m["mappings"]) {
				pair := workflowObject(raw)
				from, to := workflowKey(pair, "from"), workflowKey(pair, "to")
				require(len(pair) == 2 && t.mapping[from] == "", 400)
				t.mapping[from] = to
			}
		}
	}
	require(q.match != "", 428)
	if q.replay(t.tid) {
		return nil
	}
	q.precondition()
	var old, next object
	var writable bool
	check(q.row(`SELECT jsonb_build_object('ticketId',t.id,'workflowVersionId',t.workflow_version_id,
 'sourceRevision',t.source_revision,'inputRevision',t.input_revision,'controlVersion',t.control_version,'round',t.round),
 v.definition,n.definition,NOT t.write_blocked AND t.control='active' AND t.progress<>'waiting_confirmation'
 AND CASE WHEN s.kind='native' THEN r.completed_at IS NULL AND r.confirmation_started_at IS NULL
 AND r.status IN ('open','in_progress','reopened','waiting') AND r.revision::text=t.source_revision ELSE NOT s.external_closed END
 FROM tickets t JOIN workflow_versions v ON v.id=t.workflow_version_id
 JOIN workflow_versions n ON n.workflow_id=v.workflow_id AND n.id=$2
 JOIN source_refs s ON s.id=t.source_ref_id LEFT JOIN reports r ON r.id=s.report_id
 WHERE t.id=$1 AND s.binding_id=$3 FOR UPDATE OF t`, t.tid, t.target, q.binding).Scan(&t.ticket, &old, &next, &writable))
	require(hash(m["ticket"]) == hash(t.ticket), 412)
	require(writable && (q.external == nil || q.external.canTakeover()) && t.target != t.ticket["workflowVersionId"], 409)
	t.stages = workflowStages(next)
	previous := workflowStages(old)
	for from, to := range t.mapping {
		require(previous[from] != nil && t.stages[to] != nil, 400)
	}
	require(len(q.workflowDiagnostics(next)) == 0, 409)
	return t
}

const workflowCurrent = `jsonb_build_object('workItemId',i.id,'inputRevision',i.input_revision,'controlVersion',i.control_version,
 'visit',jsonb_build_object('visitId',v.id,'nodeId',v.node_id,'sequence',v.sequence,'enteredAt',v.entered_at))`

// Capture the complete ticket under the same locks used by work-item writes.
// Include hidden stamps (dependencies and execution evidence) in the receipt
// fingerprint; the client can never supply a replacement mapping on apply.
func (q *request) transferImpacts(t *workflowTransfer) ([]object, string) {
	cards := collect[object](q, `SELECT jsonb_build_object('current',`+workflowCurrent+`,
 'stamp',i.row_version,'state',i.state,'blocked',i.write_blocked,
 'dependencies',ARRAY(SELECT depends_on_id FROM item_dependencies WHERE work_item_id=i.id ORDER BY depends_on_id),
 'detail',i.manual_detail,'stage',coalesce((SELECT x.node_id FROM stage_visits x JOIN workflow_versions w ON w.id=x.workflow_version_id
 WHERE x.work_item_id=i.id AND x.workflow_version_id=i.workflow_version_id
 AND w.definition->'nodes' @> jsonb_build_array(jsonb_build_object('kind','stage','nodeId',x.node_id))
 ORDER BY x.entered_at DESC,x.id DESC LIMIT 1),v.node_id))
 FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id
 WHERE i.ticket_id=$1 ORDER BY i.id FOR UPDATE OF i`, t.tid)
	require(len(cards) > 0, 409)
	plans := collect[string](q, `SELECT p.receipt_id FROM repair_plans p JOIN tickets t ON t.id=p.ticket_id
 WHERE t.id=$1 AND p.state='approved' AND p.round=t.round AND p.input_revision=t.input_revision
 AND p.control_version=t.control_version ORDER BY p.id FOR SHARE OF p`, t.tid)
	impacts := []object{}
	for _, card := range cards {
		current := card["current"].(object)
		item := current["workItemId"].(string)
		from := card["stage"].(string)
		to := t.mapping[from]
		if t.targets != nil {
			to = t.targets[item]
		}
		if to == "" {
			to = from
		}
		var target any
		if t.stages[to] != nil {
			target = to
		}
		tasks := collect[object](q, `SELECT jsonb_build_object('id',id,'blocked',write_blocked) FROM tasks WHERE work_item_id=$1 ORDER BY id FOR UPDATE`, item)
		attempts := collect[object](q, `SELECT jsonb_build_object('id',a.id,'task',a.task_id,'stamp',a.row_version,'phase',a.phase)
 FROM task_attempts a JOIN tasks k ON k.id=a.task_id WHERE k.work_item_id=$1 ORDER BY a.id FOR UPDATE OF a`, item)
		card["tasks"], card["attempts"] = tasks, attempts
		pending := collect[string](q, "SELECT id FROM dispatch_runs WHERE work_item_id=$1 AND released_at IS NULL", item)
		active := map[any]bool{}
		for _, a := range attempts {
			key := a["task"]
			active[key] = active[key] || !slices.Contains([]string{"completed", "not_sent", "released"}, a["phase"].(string))
		}
		for _, task := range tasks {
			if busy, ok := active[task["id"]]; busy || !ok && task["blocked"] == false {
				pending = append(pending, task["id"].(string))
			}
		}
		reconcile := len(pending) > 0 || card["blocked"] == true || card["state"] == "stopping" || card["state"] == "reconciliation_required" || card["state"] == "agent_running"
		detail := card["detail"].(object)
		results := []object{}
		approvals := append([]string{}, plans...)
		for _, raw := range detail["results"].([]any) {
			r := raw.(object)
			if r["valid"] != true {
				continue
			}
			results = append(results, r["version"].(object))
			decisions := detail["decisions"].([]any)
			for j := len(decisions) - 1; j >= 0; j-- {
				raw := decisions[j]
				decision := raw.(object)
				if hash(decision["version"]) != hash(r["version"]) {
					continue
				}
				if decision["action"] == "reject" {
					break
				}
				if decision["action"] == "approve" {
					// V1 decisions are scoped by visit and result version.
					key := decision["visitId"].(string)
					if !slices.Contains(approvals, key) {
						approvals = append(approvals, key)
					}
					break
				}
			}
		}
		impacts = append(impacts, object{"current": current, "targetNodeId": target, "pendingTaskIds": pending, "invalidatedApprovalIds": approvals, "invalidatedResults": results, "reconciliationRequired": reconcile})
	}
	return impacts, hash(cards, plans)
}

func previewWorkflowTransfer(q *request) {
	t := q.beginTransfer(false)
	if t == nil {
		return
	}
	impacts, stamp := q.transferImpacts(t)
	q.output = object{"previewId": q.receipt, "previewRevision": t.ticket["controlVersion"], "expiresAt": time.Now().UTC().Add(15 * time.Minute),
		"ticket": t.ticket, "targetVersionId": t.target, "impacts": impacts}
	q.recordWorkflow("workflow.transfer_previewed", object{"ticket": t.ticket, "previewId": q.receipt, "targetVersionId": t.target}, stamp)
}

func transferTicketWorkflow(q *request) {
	t := q.beginTransfer(true)
	if t == nil {
		return
	}
	m := q.input
	var saved object
	var stamp string
	err := q.row(`SELECT result,external_ref FROM operation_receipts WHERE id=$1 AND actor_ref=$2 AND target_ref=$3
 AND action='previewWorkflowTransfer' AND state='recorded' AND expected_revision=$4
 AND (result->>'expiresAt')::timestamptz>clock_timestamp()`, m["previewId"], q.actor, t.tid, q.match).Scan(&saved, &stamp)
	require(!errors.Is(err, pgx.ErrNoRows), 412)
	check(err)
	require(saved["targetVersionId"] == t.target && hash(saved["ticket"], saved["previewRevision"]) == hash(t.ticket, m["previewRevision"]), 412)
	t.targets = map[string]string{}
	for _, raw := range saved["impacts"].([]any) {
		impact := raw.(object)
		require(impact["targetNodeId"] != nil && impact["reconciliationRequired"] == false, 409)
		item := impact["current"].(object)["workItemId"].(string)
		t.targets[item] = impact["targetNodeId"].(string)
	}
	impacts, now := q.transferImpacts(t)
	for _, impact := range impacts {
		require(impact["reconciliationRequired"] == false, 409)
	}
	require(stamp == now && hash(impacts) == hash(saved["impacts"]), 412)
	t.ticket = q.one(`UPDATE tickets SET workflow_version_id=$2,control_version=control_version+1,manual_delivery=NULL
 WHERE id=$1 RETURNING jsonb_build_object('ticketId',id,'workflowVersionId',workflow_version_id,
 'sourceRevision',source_revision,'inputRevision',input_revision,'controlVersion',control_version,'round',round)`, t.tid, t.target)
	items := []object{}
	for _, impact := range impacts {
		current := impact["current"].(object)
		item := current["workItemId"].(string)
		node := impact["targetNodeId"].(string)
		processor := workflowProcessor(t.stages[node])["type"]
		state, reason := "waiting_human", "等待人工處理"
		if processor == "ai" {
			state, reason = "waiting_agent", "等待代理處理"
		}
		visit := id()
		detail := q.itemHistory(item)
		// Transfer covers every visit on every card, regardless of result dependencies.
		returnSeeds(detail, "")
		delete(detail, "joins")
		q.exec(`UPDATE work_items SET workflow_version_id=$2,current_visit_id=$3,control_version=control_version+1,
 processor=$4,assignee_id=NULL,manual_detail=$5,
 state=CASE WHEN EXISTS(SELECT FROM item_dependencies WHERE work_item_id=$1) THEN 'waiting_dependency' ELSE $6 END,
 waiting_reason=CASE WHEN EXISTS(SELECT FROM item_dependencies WHERE work_item_id=$1) THEN '等待前置項目完成' ELSE $7 END
 WHERE id=$1`, item, t.target, visit, processor, detail, state, reason)
		q.exec(`INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT $1,$2,$3,$4,$5,$6,coalesce(max(sequence),0)+1 FROM stage_visits WHERE work_item_id=$4 AND node_id=$6`, q.org, q.ws, visit, item, t.target, node)
		items = append(items, q.one("SELECT "+workflowCurrent+" FROM work_items i JOIN stage_visits v ON v.id=i.current_visit_id WHERE i.id=$1", item))
	}
	q.output = object{"previewId": m["previewId"], "ticket": t.ticket, "items": items}
	q.recordWorkflow("workflow.transferred", object{"previewId": m["previewId"], "ticket": t.ticket}, "")
}

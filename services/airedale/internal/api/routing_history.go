package api

import "strings"

// Usage has two measures per attempt. Bind the composite position to both
// the principal and the resource, including the task for event streams.
func (q *request) routePosition() string {
	raw := q.query.Get("cursor")
	if raw == "" {
		return ""
	}
	pos, proof, ok := strings.Cut(raw, ".")
	require(ok && proof == hash(q.controlBinding(pos), q.r.PathValue("taskId")), 400)
	return pos
}

func (q *request) routePage(rows []object) {
	q.page(rows, "position")
	for _, r := range rows {
		delete(r, "position")
	}
	if pos, ok := q.output["nextCursor"].(string); ok {
		q.output["nextCursor"] = pos + "." + hash(q.controlBinding(pos), q.r.PathValue("taskId"))
	}
}

func agentEvents(q *request) {
	q.engineer()
	taskID := q.r.PathValue("taskId")
	var tid string
	check(q.row("SELECT ticket_id FROM tasks WHERE id=$1", taskID).Scan(&tid))
	q.visible(tid)
	q.routePage(collect[object](q, `SELECT jsonb_build_object('position',id,'attemptId',id,'eventKey',phase,
 'summary',CASE phase WHEN 'claimed' THEN '已領件' WHEN 'running' THEN '處理中'
 WHEN 'sent_unknown' THEN '待確認送件結果' WHEN 'stopping' THEN '等待停止與回收'
 WHEN 'released' THEN '已停止並回收' WHEN 'not_sent' THEN '未送件'
 WHEN 'committed_unacked' THEN '已記錄結果，等待確認' ELSE '已完成' END,
 'nextAction',CASE WHEN phase IN ('stopping','sent_unknown','committed_unacked') THEN '核對收據'
 WHEN phase IN ('claimed','running') THEN '等待處理' ELSE '檢視結果' END,
 'occurredAt',updated_at,'stopVerified',stop_receipt_id IS NOT NULL,'releaseVerified',release_receipt_id IS NOT NULL)
 FROM task_attempts WHERE task_id=$1 AND id::text>$2 ORDER BY id LIMIT $3`, taskID, q.routePosition(), q.limit+1))
}

// The current workspace role model gives audit access to administrators.
// Never expose prompts, raw responses, endpoints or the provider credential.
func agentUsage(q *request) {
	q.routingAdmin()
	q.routePage(collect[object](q, `WITH usage_rows AS (
 SELECT c.attempt_id,false AS trial,p.kind AS source,c.tokens,c.cost,c.currency
 FROM agent_charges c JOIN agent_definitions d ON d.id=c.definition_id JOIN providers p ON p.id=d.provider_id
 JOIN task_attempts a ON a.id=c.attempt_id JOIN tasks k ON k.id=a.task_id
 JOIN tickets t ON t.id=k.ticket_id JOIN source_refs sr ON sr.id=t.source_ref_id
 JOIN source_bindings sb ON sb.id=sr.binding_id AND sb.enabled AND sb.kind='native'
 JOIN reports r ON r.id=sr.report_id AND r.id=t.id AND r.deleted_at IS NULL WHERE c.state<>'released'
 UNION ALL SELECT a.attempt_id,true,p.kind,a.tokens,NULL,NULL FROM agent_trials a
 JOIN agent_definitions d ON d.id=a.definition_id JOIN providers p ON p.id=d.provider_id
 ), measures AS (
 SELECT u.*,m.unit,m.amount,u.attempt_id::text||':'||m.unit AS pos FROM usage_rows u
 CROSS JOIN LATERAL (VALUES ('tokens',u.tokens),('cost',u.cost)) AS m(unit,amount))
 SELECT jsonb_build_object('position',pos,'attemptId',attempt_id,'trial',trial,'source',source,
 'quality',CASE WHEN amount IS NULL THEN 'unknown' ELSE 'measured' END,'amount',amount,'unit',unit)
 || CASE WHEN unit='cost' AND currency IS NOT NULL THEN jsonb_build_object('currency',currency) ELSE '{}'::jsonb END
 FROM measures WHERE pos>$1 ORDER BY pos LIMIT $2`, q.routePosition(), q.limit+1))
}

func agentAudit(q *request) {
	q.routingAdmin()
	q.routePage(collect[object](q, `SELECT jsonb_build_object('position',id,'requestId',trace_id,
 'actorRef',actor_ref,'action',action,'outcome',outcome,'occurredAt',created_at)
 FROM audit_logs WHERE workspace_id=$1 AND id::text>$2 AND action IN
 ('registerAgentProvider','setAgentBinding','syncAgentCatalog','startAgentTrial','defineAgent','issueAgentPairing',
 'revokeAgentInstance','saveAgentRules','activateAgentRules','selectTicketAgent','replaceBudget','replaceAnalysisPolicy')
 ORDER BY id LIMIT $3`, q.ws, q.routePosition(), q.limit+1))
}

package api

import (
	"regexp"

	"airedale/internal/automation"
	"airedale/internal/intake"
)

func registerAnalysis(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/analysis", "readAnalysis", readAnalysis)
	add("GET /api/v1/workspaces/{workspaceId}/analysis-policy", "readAnalysisPolicy", analysisPolicy)
	add("PUT /api/v1/workspaces/{workspaceId}/analysis-policy", "replaceAnalysisPolicy", analysisPolicy)
}

func (q *request) enqueuePM(tid string) {
	check(automation.EnqueuePM(q.ctx, q.tx, q.org, q.ws, tid))
}

const defaultAnalysisPolicy = `{"routes":[],"enabled":true,"mode":"collaborative","maxRounds":2,"questionsPerRound":3,"autoScore":8,"maxRisk":0,"maxAttempts":3,"minutes":30,"maxParallel":1,"tokenBudget":0,"costLimit":"0"}`

var analysisCost = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,8})?$`)

func validateAnalysisPolicy(m object) []object {
	require(len(m) == 12, 400)
	mode, _ := m["mode"].(string)
	choices([]string{mode}, "observe collaborative controlled_repair autonomous_repair")
	_, enabled := m["enabled"].(bool)
	cost, _ := m["costLimit"].(string)
	routes, ok := m["routes"].([]object)
	require(enabled && ok && analysisCost.MatchString(cost), 400)
	for name, min := range map[string]int64{"maxRounds": 0, "questionsPerRound": 1, "autoScore": 8, "maxRisk": 0, "maxAttempts": 1, "minutes": 1, "maxParallel": 1, "tokenBudget": 0} {
		n, ok := m[name].(int64)
		require(ok && n >= min, 400)
	}
	require(m["maxRounds"].(int64) <= 2 && m["questionsPerRound"].(int64) <= 3 && m["autoScore"].(int64) <= 10 && m["maxRisk"].(int64) <= 4, 400)
	seen := map[string]bool{}
	for _, r := range routes {
		role, _ := r["role"].(string)
		choices([]string{role}, "pm rd reviewer qa")
		def := registryID(r["definitionId"])
		n, ok := r["priority"].(int64)
		_, flag := r["enabled"].(bool)
		require(len(r) == 4 && flag && ok && n >= 0 && !seen[def], 400)
		seen[def] = true
	}
	return routes
}

func (q *request) policyView() object {
	return q.one(`SELECT jsonb_build_object('policyRevision',coalesce(p.revision,0)::text,
 'policy',coalesce(p.policy,$2::jsonb)) FROM workspaces w LEFT JOIN analysis_policies p ON p.workspace_id=w.id WHERE w.id=$1`, q.ws, defaultAnalysisPolicy)
}

func analysisPolicy(q *request) {
	q.authenticate()
	q.enter()
	require(q.admin(), 403)
	q.actor = q.member
	if q.op == "replaceAnalysisPolicy" && q.replay(q.ws) {
		q.tag(q.session, q.ws, q.output)
		return
	}
	q.output = q.policyView()
	q.tag(q.session, q.ws, q.output)
	if q.op == "readAnalysisPolicy" {
		return
	}
	q.precondition()
	for _, r := range validateAnalysisPolicy(q.input) {
		var allowed bool
		check(q.row(`SELECT role=$2 AND (role='pm' OR capabilities @> ARRAY['text','structured','read'])
 FROM agent_definitions WHERE id=$1 FOR SHARE`, r["definitionId"], r["role"]).Scan(&allowed))
		require(allowed, 422)
	}
	q.exec(`INSERT INTO analysis_policies(organization_id,workspace_id,revision,policy)
 VALUES($1,$2,1,$3) ON CONFLICT(organization_id,workspace_id)
 DO UPDATE SET revision=analysis_policies.revision+1,policy=excluded.policy`, q.org, q.ws, q.input)
	q.output = q.policyView()
	q.finish(false)
	q.tag(q.session, q.ws, q.output)
}

// Only expose the latest assessment for this input. A public reply advances
// the source revision without changing the report input.
const latestAssessment = `SELECT p.task_id,p.attempt_id,p.result,p.decision,split_part(k.target,':',3) AS policy_revision
 FROM pm_results p JOIN tasks k ON k.id=p.task_id
 WHERE p.ticket_id=v.id AND k.input_revision=v.input_revision AND k.round=v.round AND ` + intake.CurrentTask + `
 ORDER BY p.created_at DESC,p.task_id DESC LIMIT 1`

// Manual severity and priority persist across new input and reassessment.
// Never turn missing model evidence into a fabricated classification.
const classificationJoin = ` LEFT JOIN LATERAL (` + latestAssessment + `) a ON true
 LEFT JOIN LATERAL (SELECT jsonb_build_object('severity',payload->>'severity','priority',payload->>'priority',
 'reason',payload->>'reason','origin','human') AS override FROM report_events
 WHERE report_id=v.id AND kind='ticket.updated' AND payload->>'action'='classify'
 ORDER BY sequence DESC LIMIT 1) manual ON true `

const appliedClassification = `coalesce(manual.override,CASE WHEN a.result->'classification' IS NOT NULL THEN
 jsonb_build_object('severity',a.result#>>'{classification,severity}','priority',a.result#>>'{classification,priority}',
 'reason',a.result#>>'{classification,rationale}','origin','ai_generated') END)`

func readAnalysis(q *request) {
	q.engineer()
	if q.external != nil {
		q.output = q.external.analysis(q)
		return
	}
	var steps []analysisStep
	check(q.row(`SELECT jsonb_strip_nulls(jsonb_build_object('ticketId',v.id,'inputRevision',v.input_revision,
 'sourceRevision',v.source_revision,'mode',coalesce(ap.policy->>'mode','collaborative'),
 'policyRevision',coalesce(nullif(a.policy_revision,''),ap.revision::text,'0'),
 'deliveredRounds',(SELECT count(*) FROM pm_publications WHERE ticket_id=v.id AND kind='ask'),
 'history',`+analysisHistory+`,
 'pm',(a.result->'pm') || jsonb_build_object('risk',a.result->'risk'),
 'suggestedClassification',a.result->'classification',
 'appliedClassification',`+appliedClassification+`,
 'capabilities',CASE WHEN a.result IS NOT NULL THEN '["pm"]'::jsonb ELSE '[]'::jsonb END,
 'gaps',CASE WHEN NOT w.auto_triage OR ap.policy->>'enabled'='false' THEN '["初判已停用，請人工處理"]'::jsonb
 WHEN a.result IS NOT NULL THEN coalesce(a.result->'missingTools','[]'::jsonb)
 WHEN EXISTS(SELECT FROM tasks k WHERE k.ticket_id=v.id AND k.stage='pm' AND k.input_revision=v.input_revision AND NOT k.write_blocked AND `+intake.CurrentTask+`)
 THEN '[]'::jsonb ELSE '["尚無初判，可由人工處理"]'::jsonb END)),`+analysisSteps+`
 FROM tickets v JOIN workspaces w ON w.id=v.workspace_id LEFT JOIN analysis_policies ap ON ap.workspace_id=w.id
 `+classificationJoin+` WHERE v.id=$1`, q.r.PathValue("ticketId")).Scan(&q.output, &steps))
	projectAnalysis(q.output, steps)
}

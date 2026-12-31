package api

import (
	"slices"
	"strings"

	"airedale/internal/intake"
	"airedale/internal/routing"
	"airedale/internal/sourcesync"
)

// External tickets can only suggest a classification. A handoff neither
// applies it to the original issue nor authorizes publication or repair.
const externalAssessment = `SELECT jsonb_build_object('ticketId',t.id,'inputRevision',t.input_revision,
 'sourceRevision',$4::text,'mode',coalesce(ap.policy->>'mode','collaborative'),
 'policyRevision',coalesce(ap.revision,0)::text,'deliveredRounds',0,'history','[]'::jsonb),
 a.result,coalesce(a.candidate,'{}'::jsonb),coalesce(s.external_snapshot->>'Input','')
 FROM tickets t JOIN source_refs s ON s.id=t.source_ref_id
 JOIN source_bindings b ON b.id=s.binding_id AND b.enabled AND b.kind<>'native'
 JOIN workspaces w ON w.id=t.workspace_id LEFT JOIN analysis_policies ap ON ap.workspace_id=w.id
 LEFT JOIN LATERAL (
 SELECT p.result,candidate FROM tasks k JOIN pm_results p ON p.task_id=k.id AND p.ticket_id=k.ticket_id
 JOIN task_attempts x ON x.task_id=k.id AND x.id=p.attempt_id AND x.holder_ref='external-pm-worker' AND x.phase IN ('committed_unacked','completed')
 JOIN agent_charges c ON c.attempt_id=x.id AND c.state='settled' AND c.analysis_version=ap.revision
 JOIN agent_budgets budget ON budget.workspace_id=t.workspace_id AND budget.revision=c.budget_version
 JOIN agent_definitions d ON d.id=c.definition_id AND d.role='pm' AND d.target=c.alias
 JOIN providers pr ON pr.id=d.provider_id AND pr.connection_version=c.provider_version AND pr.row_version=c.provider_revision
 JOIN agent_rules ar ON ar.role='pm' AND ar.phase='pm' AND ar.active_version=c.policy_version
 CROSS JOIN LATERAL jsonb_array_elements(ar.active) candidate
 WHERE k.ticket_id=t.id AND k.stage='pm' AND NOT k.write_blocked AND ` + intake.CurrentTask + ` AND p.decision='handoff'
 AND t.source_revision=$4 AND NOT $5::boolean AND NOT s.external_closed
 AND t.control='active' AND NOT t.write_blocked AND t.progress='manual'
 AND (k.round,k.input_revision,k.source_revision,k.control_version,k.binding_version)=
 (t.round,t.input_revision,t.source_revision,t.control_version,b.row_version)
 AND (x.source_revision,x.control_version,x.binding_version)=(t.source_revision,t.control_version,b.row_version)
 AND k.target='external:'||t.control_version||':'||ap.revision||':'||$6::bigint||':'||$7::bigint
 AND w.auto_triage AND ap.policy->>'enabled'='true' AND b.config#>>'{trigger,kind}' IN ('automatic','label','command')
 AND EXISTS (SELECT FROM source_changes ev WHERE ev.id=k.id AND ev.ticket_id=t.id AND ev.binding_id=b.id
 AND ev.kind='analysis.requested' AND ev.source_revision=t.source_revision)
 AND b.config @> '{"autoTriage":true}' AND candidate->>'definitionId'=d.id::text
 AND EXISTS (SELECT FROM jsonb_array_elements(ap.policy->'routes') r WHERE r->>'role'='pm'
 AND r->>'enabled'='true' AND r->>'definitionId'=d.id::text)
 ORDER BY p.created_at DESC,p.task_id DESC LIMIT 1
 ) a ON true WHERE t.id=$1 AND b.id=$2 AND s.external_id=$3 AND NOT s.external_deleted`

func (e *externalTicket) analysis(q *request) object {
	var view, result object
	var candidate routing.Candidate
	var saved string
	g := e.binding.Grant
	check(q.row(externalAssessment, e.tid, e.binding.ID, e.issue.ID, e.issue.Revision, e.issue.Closed,
		g.Version, g.GrantVersion).Scan(&view, &result, &candidate, &saved))
	if result != nil {
		current, err := sourcesync.MatchesInput(q.ctx, q.tx, e.tid, e.issue, saved)
		check(err)
		if !current {
			result = nil
		} else if route, err := candidate.Resolve(q.ctx, q.tx, "pm"); err != nil || route.Mode != "execution" {
			result = nil
		}
	}
	externalSuggestion(view, result)
	return view
}

func externalSuggestion(view, result object) {
	view["capabilities"], view["gaps"] = []string{}, []string{"請至來源系統人工處理"}
	class, ok := result["classification"].(object)
	pm, valid := result["pm"].(object)
	if !ok || !valid || pm["nextAction"] != "handoff" {
		return
	}
	summary := object{"classification": pm["classification"], "summary": pm["summary"], "nextAction": "handoff",
		"evidenceRefs": pm["evidenceRefs"], "questions": []string{}}
	if risk, ok := result["risk"].(string); ok && risk != "" {
		summary["risk"] = risk
	}
	view["suggestedClassification"], view["pm"] = class, summary
	view["capabilities"], view["gaps"] = []string{"pm"}, []string{}
	if missing, ok := result["missingTools"].([]any); ok {
		view["gaps"] = missing
	}
}

func (e *externalTicket) presentAssessment(m, view object) {
	m["nextStep"] = "請至來源系統人工處理"
	if class := view["suggestedClassification"]; class != nil && m["inputRevision"] == view["inputRevision"] && e.row["saved"] == e.issue.Revision {
		m["classification"] = class
		m["nextStep"] = "請人工確認初判，至來源系統處理"
	}
}

func (q *request) externalDecisions(items []object, after string) []object {
	rows := collect[object](q, externalRows+` AND t.progress='manual' AND t.control='active' AND NOT s.external_closed
 AND ($2='' OR t.id>nullif($2,'')::uuid) ORDER BY t.id`, q.actor, after)
	// Denied issues never consume a page slot. Stop when later IDs cannot
	// change the page or its lookahead.
	native := len(items)
	for batch := range slices.Chunk(rows, q.limit+1) {
		if len(items)-native > q.limit || native > q.limit && batch[0]["ticketId"].(string) > items[native-1]["ticketId"].(string) {
			break
		}
		for _, e := range q.lookupExternals(batch) {
			if !e.issue.Closed {
				items = append(items, e.decision(e.analysis(q)))
			}
		}
	}
	slices.SortFunc(items, func(a, b object) int { return strings.Compare(a["ticketId"].(string), b["ticketId"].(string)) })
	return items
}

func (e *externalTicket) decision(view object) object {
	m := object{"ticketId": e.tid, "kind": "handover", "background": e.issue.Title,
		"suggestion": "尚無 AI 建議", "risk": "尚未評估", "reason": "需要人工處理", "impact": "請至來源系統處理與結案"}
	if pm, ok := view["pm"].(object); ok {
		m["suggestion"], m["reason"] = pm["summary"], "AI 初判需人工查證"
		if pm["risk"] != nil {
			m["risk"] = pm["risk"]
		}
	}
	return m
}

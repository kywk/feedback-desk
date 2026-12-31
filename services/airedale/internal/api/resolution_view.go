package api

// Project only public evidence fields, never the proof payload, grant or Git
// configuration. Keep historical checks readable after a confirmation advances
// the source revision. Only current, directly linked deliveries can be shared.
// Checks, proofs and invitations always belong to the requested ticket.
func (q *request) resolutionView(tid string) object {
	// The keys are authorized peers. Values fence external snapshots against
	// the live revision without copying any issue content into the projection.
	peers := map[string]string{}
	groups := q.visibleCases(tid, "", 0, func(peer string) bool {
		if peer == tid { // authorized by the route
			return true
		}
		e, ok := q.ticketAccess(peer)
		if ok {
			if e == nil {
				peers[peer] = ""
			} else if !e.issue.Closed {
				peers[peer] = e.issue.Revision
			}
		}
		return ok
	})
	var externalRevision string
	if q.external != nil {
		externalRevision = q.external.issue.Revision
		if q.external.issue.Closed {
			clear(peers)
		}
	}
	var view object
	var fence []any
	check(q.row(`WITH shared AS (
 SELECT p.id FROM jsonb_each_text($2::jsonb) peer JOIN tickets x ON x.id=peer.key::uuid
 JOIN source_refs sr ON sr.id=x.source_ref_id
 JOIN source_bindings b ON b.id=sr.binding_id AND b.enabled
 LEFT JOIN reports r ON r.id=sr.report_id
 JOIN LATERAL (SELECT * FROM repair_plans WHERE ticket_id=x.id ORDER BY created_at DESC,id DESC LIMIT 1) p ON true
 WHERE NOT x.write_blocked AND x.control='active'
 AND p.state='approved' AND (p.input_revision,p.source_revision,p.control_version,p.round,p.binding_version)
 = (x.input_revision,x.source_revision,x.control_version,x.round,b.row_version)
 AND ((sr.kind='native' AND r.id=x.id AND r.revision::text=x.source_revision AND NOT r.takeover
 AND r.completed_at IS NULL AND r.deleted_at IS NULL AND r.status IN ('open','in_progress','reopened','waiting'))
 OR (sr.kind<>'native' AND NOT sr.external_closed AND NOT sr.external_deleted AND peer.value=x.source_revision))
 ), recent AS (
 SELECT DISTINCT ON (plan_id,environment_id) * FROM repair_verifications
 WHERE ticket_id=$1 ORDER BY plan_id,environment_id,created_at DESC,id DESC
 ), current_plan AS (
 SELECT id,state FROM repair_plans WHERE ticket_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1
 )
 SELECT jsonb_build_object('ticketId',t.id,'inputRevision',t.input_revision,
 'deliveries',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'planId',d.plan_id,'repositoryId',d.repository_id,'deployOrder',d.deploy_order,
 'branch',d.branch,'baseCommit',d.base_commit,'headCommit',d.head_commit,'mrRef',d.mr_ref,
 'state',CASE WHEN s.plan_id IS NULL THEN d.state ELSE 'stopped' END))
 ORDER BY p.created_at DESC,p.id DESC,d.deploy_order)
 FROM repair_deliveries d JOIN repair_plans p ON p.id=d.plan_id AND p.ticket_id=d.ticket_id
 LEFT JOIN repair_stops s ON s.plan_id=d.plan_id AND s.ticket_id=d.ticket_id
 WHERE d.ticket_id=t.id OR (s.plan_id IS NULL AND d.plan_id IN (SELECT id FROM shared)
 AND t.control='active' AND NOT t.write_blocked
 AND ((sr.kind='native' AND NOT r.takeover AND r.completed_at IS NULL AND r.revision::text=t.source_revision
 AND r.status IN ('open','in_progress','reopened','waiting'))
 OR (sr.kind<>'native' AND NOT sr.external_closed AND t.source_revision=$3)))),'[]'::jsonb),
 'checks',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'planId',v.plan_id,'environmentId',v.environment_id,'state',v.state,'mode',v.mode,
 'createdAt',v.created_at,'deploymentDigest',v.deployment_digest,'proofId',v.proof_id,
 'evidenceDigest',CASE WHEN v.state='passed' THEN v.evidence_digest END,
 'invited',EXISTS(SELECT FROM repair_invitations i WHERE i.ticket_id=v.ticket_id AND i.plan_id=v.plan_id
 AND i.environment_id=v.environment_id AND i.evidence_digest=v.evidence_digest),
 'targets',(SELECT jsonb_agg(jsonb_build_object('repositoryId',x->>'repositoryId','headCommit',x->>'headCommit',
 'mergedCommit',x->>'mergedCommit','deployedCommit',x->>'deployedCommit','deployedAt',x->>'deployedAt') ORDER BY n)
 FROM jsonb_array_elements(v.snapshot->'targets') WITH ORDINALITY AS targets(x,n))))
 ORDER BY v.created_at DESC,v.id DESC) FROM recent v),'[]'::jsonb)),
 jsonb_build_array(t.row_version,r.revision,b.row_version,p.id,p.state,a.revision,t.source_revision,
 (SELECT sum(row_version) FROM case_links WHERE ticket_id=t.id))
 FROM tickets t JOIN source_refs sr ON sr.id=t.source_ref_id
 JOIN source_bindings b ON b.id=sr.binding_id AND b.enabled
 LEFT JOIN reports r ON r.id=sr.report_id
 LEFT JOIN current_plan p ON true LEFT JOIN analysis_policies a ON a.workspace_id=t.workspace_id
 WHERE t.id=$1 AND ((sr.kind='native' AND r.id=t.id AND r.deleted_at IS NULL)
 OR (sr.kind<>'native' AND NOT sr.external_deleted))`, tid, peers, externalRevision).Scan(&view, &fence))
	view["cases"] = groups
	if p := q.engineeringPlan(tid); p.ID != "" {
		require(q.kind == "session", 403)
		p = q.currentEngineering(tid)
		view["deliveryRevision"] = p.revision
		checks := []any{}
		for _, c := range p.Checks {
			checks = append(checks, publicCheck(c, p.Invitation != ""))
		}
		view["checks"] = append(checks, view["checks"].([]any)...)
		q.tag(q.actor, fence, externalRevision, view, p.view(q))
	} else {
		q.tag(q.actor, fence, externalRevision, view)
	}
	return view
}

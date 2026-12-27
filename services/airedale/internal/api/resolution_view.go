package api

// Project only public evidence fields, never the proof payload, grant or Git
// configuration. Keep historical checks readable after a confirmation advances
// the source revision. Case links remain empty until U7 authorizes each source.
func (q *request) resolutionView(tid string) object {
	var view object
	var fence []any
	check(q.row(`WITH recent AS (
 SELECT DISTINCT ON (plan_id,environment_id) * FROM repair_verifications
 WHERE ticket_id=$1 ORDER BY plan_id,environment_id,created_at DESC,id DESC
 ), current_plan AS (
 SELECT id,state FROM repair_plans WHERE ticket_id=$1 ORDER BY created_at DESC,id DESC LIMIT 1
 )
 SELECT jsonb_build_object('ticketId',t.id,'inputRevision',t.input_revision,'cases','[]'::jsonb,
 'deliveries',coalesce((SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
 'planId',d.plan_id,'repositoryId',d.repository_id,'deployOrder',d.deploy_order,
 'branch',d.branch,'baseCommit',d.base_commit,'headCommit',d.head_commit,'mrRef',d.mr_ref,
 'state',CASE WHEN s.plan_id IS NULL THEN d.state ELSE 'stopped' END))
 ORDER BY p.created_at DESC,p.id DESC,d.deploy_order)
 FROM repair_deliveries d JOIN repair_plans p ON p.id=d.plan_id AND p.ticket_id=d.ticket_id
 LEFT JOIN repair_stops s ON s.plan_id=d.plan_id AND s.ticket_id=d.ticket_id
 WHERE d.ticket_id=t.id),'[]'::jsonb),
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
 jsonb_build_array(t.row_version,r.revision,b.row_version,p.id,p.state,a.revision)
 FROM tickets t JOIN source_refs sr ON sr.id=t.source_ref_id AND sr.report_id=t.id
 JOIN source_bindings b ON b.id=sr.binding_id AND b.enabled AND b.kind='native'
 JOIN reports r ON r.id=t.id AND r.deleted_at IS NULL
 LEFT JOIN current_plan p ON true LEFT JOIN analysis_policies a ON a.workspace_id=t.workspace_id
 WHERE t.id=$1`, tid).Scan(&view, &fence))
	q.tag(q.actor, fence, view)
	return view
}

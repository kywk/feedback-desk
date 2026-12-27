package api

func readAudit(q *request) {
	q.routingAdmin()
	rows := collect[object](q, `SELECT jsonb_build_object('position',id,'operationId',id,
 'action',action,'at',created_at,'actorRef',actor_ref)
 FROM audit_logs WHERE organization_id=$1 AND workspace_id=$2 AND id::text>$3
 ORDER BY id LIMIT $4`, q.org, q.ws, q.routePosition(), q.limit+1)
	for _, row := range rows {
		// Only published operation names may cross the audit boundary.
		if !q.operations[row["action"].(string)] {
			row["action"] = "other"
		}
		row["actorRef"] = hash("audit", q.ws, row["actorRef"])
	}
	q.routePage(rows)
	if q.output["nextCursor"] == nil {
		delete(q.output, "nextCursor")
	}
}

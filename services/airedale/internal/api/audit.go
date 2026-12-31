package api

func readAudit(q *request) {
	q.routingAdmin()
	rows := collect[object](q, `SELECT jsonb_build_object('position',id,'operationId',id,
 'action',action,'at',created_at,'actorRef',actor_ref)
 FROM audit_logs WHERE organization_id=$1 AND workspace_id=$2 AND id::text>$3
 ORDER BY id LIMIT $4`, q.org, q.ws, q.routePosition(), q.limit+1)
	l := q.lineage()
	for _, row := range rows {
		q.auditReferences(l, row)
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

func (q *request) noticeAllowed(l *lineage, e object) bool {
	if (e["topic"] == "decision" || e["topic"] == "memory") && !(q.editor() || q.humanReviewer()) {
		return false
	}
	ok := false
	visibleRun(func() {
		if e["topic"] == "memory" {
			key := e["todo"]
			if key == nil {
				return
			}
			if proposal := q.recordBody("proposal", key); proposal != nil {
				if !l.proposal(proposal) {
					return
				}
			} else if !l.allowed(sourceRef("memory", key, 1)) {
				return
			}
		}
		if run := e["run"]; run != nil && !l.allowed(sourceRef("run", run, 1)) {
			return
		}
		if e["item"] != nil && !l.item(e["item"]) {
			return
		}
		ok = true
	})
	return ok
}

func (q *request) auditReferences(l *lineage, row object) {
	for _, e := range collect[object](q, `SELECT jsonb_build_object('event',e.payload->>'eventId','ticket',`+linkedTicket+`,
 'topic',split_part(e.topic,'.',1),'item',i.id,'visit',coalesce(e.payload#>>'{current,visit,visitId}',e.payload#>>'{context,current,visit,visitId}',r.context#>>'{current,visit,visitId}'),
 'run',r.id,'todo',e.payload->>'versionId',
 'manual',CASE WHEN e.topic='work_item.acted' AND e.payload->>'action'='submit' THEN e.payload->>'runId' END,'scope',e.payload->>'scope','actor',o.actor_ref)`+eventLinks+`
 JOIN operation_receipts o ON o.id=e.receipt_id
 WHERE (e.id=$1 OR e.receipt_id=$1 AND e.topic=o.action OR e.receipt_id=$1 AND o.result#>>'{receipt,eventId}'=e.payload->>'eventId')
 AND e.payload?'eventId' ORDER BY e.id`, row["operationId"]) {
		if e["ticket"] != nil {
			if !q.team() || !q.canReadTicket(str(e, "ticket")) || !q.noticeAllowed(l, e) {
				continue
			}
		} else if e["topic"] != "notifications" || e["scope"] == "personal" && e["actor"] != q.member {
			continue
		}
		if e["manual"] != nil {
			e["run"] = e["manual"]
		}
		refs := object{}
		for src, key := range map[string]string{"event": "eventRef", "item": "workItemRef", "visit": "visitRef", "run": "runRef"} {
			if e[src] != nil {
				refs[key] = hash("sdlc", q.org, q.ws, src, e[src])
			}
		}
		row["sdlc"] = refs
		return
	}
}

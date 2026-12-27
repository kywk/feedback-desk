package api

func ticketEvents(q *request) {
	q.engineer()
	// The report payload can contain the initial report or a withdrawn message.
	// Select only the event envelope and the immutable version snapshot.
	q.controlPage(collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'eventId',e.id,'connectionId',s.binding_id,'kind',e.kind,'sourceRevision',e.revision::text,
 'inputRevision',e.snapshot->>'inputRevision','version',e.sequence::text,'occurredAt',e.occurred_at,
 'actorRef',e.actor_ref,'control',e.snapshot->>'control','progress',e.snapshot->>'progress',
 'controlVersion',e.snapshot->'controlVersion','round',e.snapshot->'round',
 'operationId',e.snapshot->'operationId','commentId',e.message_id))
 FROM report_events e JOIN source_refs s ON s.report_id=e.report_id
 WHERE e.report_id=$1 AND e.sequence>coalesce((SELECT sequence FROM report_events
 WHERE id=nullif($2,'')::uuid AND report_id=$1),0) ORDER BY e.sequence LIMIT $3`,
		q.r.PathValue("ticketId"), q.controlCursor(), q.limit+1), "eventId")
}

func ticketJobs(q *request) {
	q.engineer()
	q.controlPage(collect[object](q, taskRows+`, jobs AS (
 SELECT w.*,e.id event_id,CASE
 WHEN state='stopped' OR (write_blocked AND phase IS NULL) THEN 'cancelled'
 WHEN state IN ('stopping','reconciling') THEN 'reconciling'
 WHEN state IN ('completed','failed') THEN state
 WHEN phase IN ('claimed','running') THEN 'leased' ELSE 'pending' END job_state
 FROM work w JOIN LATERAL (SELECT id FROM report_events
 WHERE report_id=w.ticket_id AND revision::text=w.source_revision ORDER BY sequence DESC LIMIT 1) e ON true
 WHERE ticket_id=$1)
 SELECT jsonb_strip_nulls(jsonb_build_object('jobId',id,'taskId',id,'eventId',event_id,'inputRevision',input_revision,
 'stage',stage,'target',target,'state',job_state,'priority',0,'attempts',coalesce(attempt,0),
 'availableAt',dispatched_at,'controlVersion',control_version,'round',round,
 'leaseUntil',CASE WHEN job_state='leased' THEN lease_until END))
 FROM jobs WHERE ($2='' OR id>nullif($2,'')::uuid) AND ($3='' OR job_state=$3)
 AND ($4='' OR event_id::text=$4) ORDER BY id LIMIT $5`, q.r.PathValue("ticketId"), q.controlCursor(),
		q.query.Get("state"), q.query.Get("eventId"), q.limit+1), "jobId")
}

func ticketReceipts(q *request) {
	q.engineer()
	// Follow explicit ticket and attempt relationships. Never return the raw
	// result, operation key, provider references, or cleanup report.
	q.controlPage(collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object(
 'operationId',o.operation_id,'receiptId',o.id,'ticketId',t.id,
 'resourceId',coalesce(o.result->>'resourceId',a.id::text,t.id::text),
 'actorRef',o.actor_ref,'action',o.action,'updatedAt',o.updated_at,'checkedAt',o.checked_at,
 'jobId',a.task_id,'outboxId',b.id,'deliveryAttempts',b.attempts,'deliveredAt',b.delivered_at,
 'recovery',CASE WHEN o.state IN ('pending','reconciling') THEN
 jsonb_build_object('phase',CASE WHEN a.phase IN ('claimed','sent_unknown') THEN a.phase ELSE 'stopping' END,'retryAllowed',false)
 WHEN a.phase='committed_unacked' AND a.receipt_id=o.id THEN
 jsonb_build_object('phase',a.phase,'retryAllowed',false,'replayReceiptId',o.id) END) || `+operationStatus+`)
 FROM tickets t JOIN operation_receipts o ON
 (o.id=t.receipt_id OR (o.action='task_claim' AND o.result->>'ticketId'=t.id::text) OR
 (o.action IN ('controlTicket','acceptTicket','supplementTicket','postMessage','editMessage','withdrawMessage',
 'updateTicket','cancelTask','reconcileOperation','markRead','createDraft','actOnDraft','updateDraft')
 AND left(o.target_ref,36)=t.id::text) OR
 EXISTS(SELECT FROM task_attempts x JOIN tasks k ON k.id=x.task_id
 WHERE k.ticket_id=t.id AND x.id::text=o.target_ref))
 LEFT JOIN task_attempts a ON a.id::text=CASE WHEN o.action='task_claim' THEN o.result->>'attemptId' ELSE o.target_ref END
 LEFT JOIN LATERAL (SELECT id,attempts,delivered_at FROM outbox_events
 WHERE receipt_id=o.id ORDER BY id LIMIT 1) b ON true
 WHERE t.id=$1 AND ($2='' OR o.operation_id>nullif($2,'')::uuid)
 AND ($3='' OR o.operation_id=nullif($3,'')::uuid)
 ORDER BY o.operation_id LIMIT $4`, q.r.PathValue("ticketId"), q.controlCursor(), q.query.Get("operationId"), q.limit+1), "operationId")
}

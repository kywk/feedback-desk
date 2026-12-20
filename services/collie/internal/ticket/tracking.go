package ticket

// Keep the historical control and local version alongside the receipt.
// ticket_versions alone cannot distinguish internal notes or control changes.
func (s *request) recordEvent(result obj) error {
	kind := s.action
	switch kind {
	case "postMessage":
		kind = "comment." + str(s.in, "visibility")
	case "controlTicket":
		kind = str(s.in, "action")
	case "acceptTicket":
		kind = "acceptance." + str(s.in, "outcome")
	}
	var snapshot obj
	e := s.row(`with event as (
 insert into ticket_events(id,organization_id,workspace_id,binding_id,event_id,ticket_id,kind,digest,occurred_at,state,version_id)
 select $1,t.organization_id,t.workspace_id,t.binding_id,$2,t.id,$3,$4,clock_timestamp(),'processed',v.id
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision where t.id=$5
 returning ticket_id)
 select jsonb_build_object('version','v'||row_version,'progress',phase,'control',control)
 from tickets join event on ticket_id=id`, newID(), s.op, kind, s.digest, s.tid).Scan(&snapshot)
	if e != nil {
		return e
	}
	for k, v := range s.event {
		snapshot[k] = v
	}
	if s.event["jobId"] != nil {
		result["jobId"] = s.event["jobId"]
	}
	result["eventId"] = s.op
	result["event"] = snapshot
	if s.action == "controlTicket" || s.action == "acceptTicket" || s.action == "cancelTask" {
		result["request"] = s.in
	}
	return nil
}

func (s *request) track() (obj, error) {
	if !s.team {
		return nil, hidden
	}
	if s.action == "listTicketEvents" {
		return s.objects(`select jsonb_strip_nulls(jsonb_build_object(
 'eventId',e.event_id,'connectionId',e.binding_id,'kind',e.kind,'occurredAt',e.occurred_at,
 'sourceRevision',v.source_revision,'inputRevision','i'||v.revision,
 'actorRef',coalesce(r.actor_ref,'source'),'operationId',r.id,
 'commentId',case when e.kind like 'comment.%' then coalesce(r.result#>>'{event,commentId}',r.result->>'commentId',c.id::text,e.event_id) end,
 'version',coalesce(r.result#>>'{event,version}','v'||v.revision),
 'progress',coalesce(r.result#>>'{event,progress}',e.state),
 'control',coalesce(r.result#>>'{event,control}',v.snapshot->>'control','blocked')))
 from ticket_events e join ticket_versions v on v.id=e.version_id
 left join operation_receipts r on r.result->>'eventId'=e.event_id and r.result->>'ticketId'=e.ticket_id::text
 left join ticket_comments c on c.ticket_id=e.ticket_id and c.comment_ref=e.event_id
 where e.ticket_id=$1 order by e.occurred_at,e.id`, "eventId", s.tid)
	}
	q := s.r.URL.Query()
	return s.objects(`select jsonb_strip_nulls(jsonb_build_object(
 'jobId',w.id,'eventId',coalesce(o.result->>'eventId',r.trigger_ref),'inputRevision','i'||v.revision,
 'stage',w.stage,'state',w.state,'priority',w.priority,'attempts',w.attempts,
 'availableAt',w.available_at,'leaseUntil',w.lease_until,
 'taskId',(select id from agent_tasks where work_id=w.id and input_version_id=v.id order by created_at desc,id desc limit 1),
 'operationId',o.id,'errorCode',case when w.last_error is not null then 'work_failed' end))
 from work_items w join workflow_runs r on r.id=w.run_id join ticket_versions v on v.id=r.version_id
 left join operation_receipts o on o.id::text=r.trigger_ref and o.result->>'ticketId'=r.ticket_id::text
 where r.ticket_id=$1 and ($2='' or w.state=$2) and ($3='' or coalesce(o.result->>'eventId',r.trigger_ref)=$3)
 order by w.created_at desc,w.id`, "jobId", s.tid, q.Get("state"), q.Get("eventId"))
}

func (s *request) loadTask() error {
	return s.row(`select v.ticket_id::text,jsonb_build_object('taskId',a.id,'role',a.role,'state',a.state,'version','v'||a.row_version)
 from agent_tasks a join ticket_versions v on v.id=a.input_version_id
 join work_items w on w.id=a.work_id join workflow_runs r on r.id=w.run_id and r.version_id=v.id
 where a.id=$1 for share of a`, s.id).Scan(&s.tid, &s.task)
}

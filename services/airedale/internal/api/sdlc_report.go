package api

import (
	"time"

	"airedale/internal/analytics"
)

// End a visit on its first completion or exit. Consecutive waiting states
// belong to a single interval, even if the reason changes mid-wait.
const stageFacts = `WITH states AS (
 SELECT s.*,i.ticket_id,v.node_id,s.state IN ('waiting_human','waiting_approval','needs_help') waiting
 FROM item_state_events s JOIN work_items i ON i.id=s.work_item_id JOIN stage_visits v ON v.id=s.visit_id
 WHERE i.id=ANY($1::uuid[]) AND s.occurred_at<$2
), transitions AS (
 SELECT *, lag(visit_id) OVER w prior,lag(waiting,1,false) OVER w was_waiting
 FROM states WINDOW w AS (PARTITION BY work_item_id ORDER BY occurred_at,sequence)
), visits AS (
 SELECT *,lead(occurred_at) OVER(PARTITION BY work_item_id ORDER BY occurred_at,sequence) ended
 FROM transitions WHERE prior IS DISTINCT FROM visit_id OR state='completed'
), waits AS (
 SELECT *,lead(occurred_at) OVER(PARTITION BY work_item_id ORDER BY occurred_at,sequence) ended
 FROM transitions WHERE waiting<>was_waiting
)
SELECT 'visit:'||visit_id,ticket_id,ended,sequence,'stage_seconds',node_id,extract(epoch FROM ended-occurred_at)::float8
 FROM visits WHERE state<>'completed' AND ended IS NOT NULL
UNION ALL
SELECT 'wait:'||sequence,ticket_id,ended,sequence,'wait_seconds','',extract(epoch FROM ended-occurred_at)::float8
 FROM waits WHERE waiting AND ended IS NOT NULL
UNION ALL
SELECT 'work:'||sequence,ticket_id,occurred_at,sequence,'working','',0
 FROM states WHERE state IN ('agent_running','human_running','waiting_approval')
UNION ALL
SELECT 'return:'||i.id||':'||n,i.ticket_id,(d->>'at')::timestamptz,n,'stage_returns',v.node_id,0
 FROM work_items i CROSS JOIN LATERAL jsonb_array_elements(i.manual_detail->'decisions') WITH ORDINALITY a(d,n)
 JOIN stage_visits v ON v.id::text=d->>'visitId' AND v.work_item_id=i.id
 WHERE i.id=ANY($1::uuid[]) AND d->>'action'='return'
UNION ALL
SELECT 'takeover:'||id,(payload#>>'{ticket,ticketId}')::uuid, (payload->>'occurredAt')::timestamptz,0,'taken_over','',0
 FROM outbox_events WHERE topic='work_item.acted' AND payload->>'action'='takeover'
 AND (payload#>>'{current,workItemId}')::uuid=ANY($1::uuid[])`

func (q *request) sdlcReport(tickets []string, base []analytics.Event, from, until time.Time) object {
	now := q.runTime()
	events := make([]analytics.SDLCEvent, 0, len(base))
	for _, e := range base {
		events = append(events, analytics.SDLCEvent{Event: e})
	}
	l := q.lineage()
	items := []string{}
	for _, item := range collect[string](q, "SELECT id FROM work_items WHERE ticket_id=ANY($1::uuid[]) ORDER BY id", tickets) {
		if q.noticeAllowed(l, object{"item": item}) {
			items = append(items, item)
		}
	}
	rows, err := q.tx.Query(q.ctx, stageFacts, items, until)
	check(err)
	for rows.Next() {
		var e analytics.SDLCEvent
		var seconds float64
		check(rows.Scan(&e.ID, &e.CaseID, &e.At, &e.Seq, &e.Kind, &e.Group, &seconds))
		e.Seconds = int64(seconds)
		events = append(events, e)
	}
	check(rows.Err())
	for _, d := range collect[object](q, `SELECT jsonb_build_object('id',e.id,'ticket',e.report_id,'time',e.occurred_at,'sequence',e.sequence,
 'verified',o.action='inviteAcceptance')
 FROM report_events e LEFT JOIN operation_receipts o ON o.id::text=e.payload->>'receiptId'
 WHERE e.report_id=ANY($1::uuid[]) AND e.occurred_at<$2 AND e.kind='ticket.updated' AND e.payload->>'action'='request_confirmation'`, tickets, until) {
		e := analytics.Event{ID: "delivery:" + str(d, "id"), At: noticeTime(d, "time"), Seq: amount(d, "sequence") * 8, CaseID: str(d, "ticket"), Kind: "delivered"}
		events = append(events, analytics.SDLCEvent{Event: e})
		if d["verified"] == true {
			e.ID += ":verification"
			e.Kind = "repair_completed"
			e.Reason = "verified"
			events = append(events, analytics.SDLCEvent{Event: e})
		}
	}
	events = append(events, q.executionFacts(items, until, l)...)
	metrics, costs := analytics.ReplaySDLC(events, from, until)
	current := []object{}
	for _, a := range collect[object](q, currentAnomalies, items, now) {
		if a["runId"] != nil && (!q.editor() || !q.noticeAllowed(l, object{"run": a["runId"]})) {
			continue
		}
		current = append(current, a)
	}
	return object{"asOf": now, "metrics": metrics, "costs": costs, "current": current}
}

const currentAnomalies = `SELECT jsonb_strip_nulls(jsonb_build_object('ticketId',i.ticket_id,'workItemId',i.id,'runId',r.id,
 'since',coalesce(d.due_at,CASE WHEN t.due_at<=$2 THEN t.due_at END,i.updated_at),'reason',
 CASE WHEN d.id IS NOT NULL OR t.due_at<=$2 THEN 'overdue'
 WHEN i.state='failed' THEN 'failed'
 WHEN i.state IN ('stopping','reconciliation_required') OR r.monitor->>'State' IN ('pending','verifying','sent_unknown') THEN 'missing_evidence'
 WHEN i.state IN ('paused','waiting_dependency') OR r.monitor->>'State' IN ('probing','warning') THEN 'stalled'
 ELSE 'waiting_human' END))
 FROM work_items i JOIN tickets t ON t.id=i.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 LEFT JOIN reports p ON p.id=s.report_id LEFT JOIN decisions d ON d.work_item_id=i.id AND d.state IN ('pending','checking') AND d.due_at<=$2
 LEFT JOIN dispatch_runs r ON r.work_item_id=i.id AND r.released_at IS NULL
 WHERE i.id=ANY($1::uuid[]) AND i.state<>'completed' AND p.completed_at IS NULL AND NOT s.external_closed
 AND (i.state IN ('waiting_human','waiting_approval','needs_help','paused','waiting_dependency','failed','stopping','reconciliation_required')
 OR r.monitor->>'State' IN ('pending','verifying','sent_unknown','probing','warning') OR t.due_at<=$2 OR d.id IS NOT NULL)
 ORDER BY i.id,r.id`

// Only independent evidence matching this exact reservation and acceptance
// can establish a final charge. Usage counters can include earlier attempts.
const terminalRuns = `SELECT r.id,i.ticket_id,r.reservation->>'attemptId',r.instance_id,r.released_at,
 CASE WHEN r.monitor->>'Intent'='complete' AND e.signal->>'result'='COMPLETED' THEN 'succeeded'
 WHEN e.signal->>'result' IN ('FAILED','VALIDATION_FAILED') OR
 (r.monitor->>'Intent'='help' AND (r.monitor->'Incident'->>'code' IS NOT NULL OR EXISTS
 (SELECT FROM jsonb_array_elements(r.monitor->'Events') a WHERE a#>>'{signal,kind}'='error'))) THEN 'failed'
 ELSE 'other_terminal' END,
 ARRAY(SELECT jsonb_array_elements_text(r.reservation->'skillVersionIds')),
 CASE WHEN e.facts->>'currency' ~ '^[A-Z]{3}$' THEN e.facts->>'currency' ELSE '' END,
 (e.facts->>'tokens')::bigint,(e.facts->>'costMicros')::bigint
 FROM dispatch_runs r JOIN work_items i ON i.id=r.work_item_id
 LEFT JOIN dispatch_evidence e ON e.run_id=r.id AND e.acceptance=r.acceptance AND e.reservation=r.reservation
 AND e.id::text=r.monitor#>>'{Result,evidenceId}' AND e.signal=r.monitor->'Result'
 WHERE i.id=ANY($1::uuid[]) AND r.released_at<$2 AND r.acceptance->>'state'='accepted'`

func (q *request) executionFacts(items []string, until time.Time, l *lineage) []analytics.SDLCEvent {
	var events, final []analytics.SDLCEvent
	rows, err := q.tx.Query(q.ctx, terminalRuns, items, until)
	check(err)
	for rows.Next() {
		var e analytics.SDLCEvent
		check(rows.Scan(&e.ID, &e.CaseID, &e.AttemptID, &e.Group, &e.At, &e.Kind, &e.Skills, &e.Currency, &e.Tokens, &e.Micros))
		final = append(final, e)
	}
	check(rows.Err())
	for _, e := range final {
		if !q.noticeAllowed(l, object{"run": e.ID}) {
			continue
		}
		events = append(events, e)
		e.ID += ":bill"
		e.Kind = "receipt"
		e.Billable = true
		events = append(events, e)
	}
	for _, m := range collect[object](q, memoryFacts, items, until) {
		if !q.noticeAllowed(l, object{"run": m["run"]}) || !l.all(asList(m["sources"])) {
			continue
		}
		events = append(events, analytics.SDLCEvent{Event: analytics.Event{ID: str(m, "id"), At: noticeTime(m, "time"), CaseID: str(m, "ticket"), Kind: str(m, "kind")}})
	}
	return events
}

const memoryFacts = `WITH records AS (
 SELECT c.*,i.ticket_id FROM context_records c JOIN dispatch_runs r ON r.id=c.run_id
 JOIN work_items i ON i.id=r.work_item_id WHERE i.id=ANY($1::uuid[]) AND r.acceptance->>'state'='accepted'
), facts AS (
 SELECT 'reference:'||c.run_id||':'||(e#>>'{source,sourceId}') id,c.run_id,c.ticket_id,
 min((c.body->>'capturedAt')::timestamptz) at_time,'memory_references' kind,jsonb_build_array(jsonb_build_object('kind','memory','sourceId',e#>>'{source,sourceId}','version','1')) sources
 FROM records c CROSS JOIN LATERAL jsonb_array_elements(c.body->'entries') e
 WHERE c.kind='context' AND e->>'status'='loaded' AND e#>>'{source,kind}'='memory'
 GROUP BY c.run_id,c.ticket_id,e#>>'{source,sourceId}'
 UNION ALL
 SELECT 'adopt:'||id,run_id,ticket_id,(body#>>'{reviews,0,reviewedAt}')::timestamptz,'memory_adoptions',body#>'{proposal,evidence}'
 FROM records WHERE kind='proposal' AND body->>'state' IN ('approved','merged')
 UNION ALL
 SELECT 'expire:'||id||':'||revision,run_id,ticket_id,(body->>'expiredAt')::timestamptz,'memory_expired',body->'sources'
 FROM records WHERE kind='memory' AND body->>'state'='expired'
)
SELECT jsonb_build_object('id',id,'run',run_id,'ticket',ticket_id,'time',at_time,'kind',kind,'sources',sources)
 FROM facts WHERE at_time<$2`

package api

import (
	"time"

	"airedale/internal/analytics"
	"github.com/jackc/pgx/v5"
)

// Authorize before loading any history. ticketAccess also checks live external
// membership, filters and reporter identity. Never reuse that decision across requests.
func (q *request) reportTickets() []string {
	candidates := collect[string](q, `SELECT id FROM tickets WHERE organization_id=$1 AND workspace_id=$2 ORDER BY id`, q.org, q.ws)
	var allowed []string
	for _, tid := range candidates {
		if q.canReadTicket(tid) {
			allowed = append(allowed, tid)
		}
	}
	return allowed
}

func (q *request) reportEvents(allowed []string, until time.Time) []analytics.Event {
	if len(allowed) == 0 {
		return nil
	}
	var events []analytics.Event
	read := func(sql string, scan func(pgx.Rows)) {
		rows, err := q.tx.Query(q.ctx, sql, q.org, q.ws, allowed, until)
		check(err)
		defer rows.Close()
		for rows.Next() {
			scan(rows)
		}
		check(rows.Err())
	}
	read(reportSourceSQL, func(rows pgx.Rows) {
		var s reportSource
		check(rows.Scan(&s.ID, &s.CaseID, &s.At, &s.Seq, &s.Kind, &s.action, &s.outcome, &s.Reason, &s.Type, &s.Product, &s.Severity))
		events = s.appendTo(events)
	})
	read(reportDecisionsSQL, func(rows pgx.Rows) {
		var e analytics.Event
		check(rows.Scan(&e.ID, &e.CaseID, &e.At, &e.Kind, &e.Reason, &e.Type, &e.Severity))
		// At the same instant, replay source revisions, attempts, then decisions.
		e.Seq = 1 << 62
		events = append(events, e)
		if e.Type != "" || e.Severity != "" {
			e.ID += ":classification"
			e.Kind = "classified"
			events = append(events, e)
		}
	})
	read(reportAttemptsSQL, func(rows pgx.Rows) {
		var a reportAttempt
		check(rows.Scan(&a.AttemptID, &a.CaseID, &a.At, &a.retry, &a.start, &a.end, &a.terminal, &a.Billable, &a.Tokens, &a.Cost, &a.Currency))
		events = a.appendTo(events, until)
	})
	return events
}

// Only project controlled dimensions. In particular issueType is free text,
// and neither event payloads nor external snapshots belong in a report.
const reportSourceSQL = `
SELECT 'native:'||e.id,e.report_id,e.occurred_at,e.sequence,e.kind,
 CASE WHEN e.payload->>'action' IN ('classify','takeover') THEN e.payload->>'action' ELSE '' END,
 coalesce(a.outcome,''),CASE WHEN e.payload->>'closureReason'='expired' THEN 'expired' ELSE '' END,
 CASE WHEN e.payload->>'issueType' IN ('bug','feature','question','incident','request','task','support','other','defect','environment','data','test','operation','misunderstanding','insufficient')
 THEN e.payload->>'issueType' ELSE '' END,
 CASE WHEN e.kind='ticket.created' THEN coalesce(r.product_id::text,'') ELSE '' END,
 CASE WHEN e.payload->>'severity' IN ('S1','S2','S3','S4') THEN e.payload->>'severity' ELSE '' END
FROM report_events e
JOIN reports r ON r.id=e.report_id AND r.deleted_at IS NULL
JOIN tickets t ON t.id=r.id JOIN source_refs s ON s.id=t.source_ref_id AND s.kind='native' AND s.report_id=r.id
LEFT JOIN report_acceptances a ON a.report_id=e.report_id AND a.revision=e.revision AND a.receipt_id::text=e.payload->>'receiptId'
WHERE e.organization_id=$1 AND e.workspace_id=$2 AND e.report_id=ANY($3::uuid[]) AND e.occurred_at<$4
 AND e.kind IN ('ticket.created','ticket.closed','ticket.reopened','ticket.updated')
UNION ALL
SELECT 'external:'||c.id,c.ticket_id,c.occurred_at,c.seq,c.kind,'','',
 CASE WHEN c.is_history AND bool_or(c.kind='ticket.created') OVER revision
 AND bool_or(c.kind='ticket.closed') OVER revision THEN 'history_closed'
 WHEN c.is_history THEN 'history' ELSE '' END,'','',''
FROM source_changes c
JOIN tickets t ON t.id=c.ticket_id JOIN source_refs s ON s.id=t.source_ref_id AND s.binding_id=c.binding_id AND s.kind<>'native' AND NOT s.external_deleted
WHERE c.organization_id=$1 AND c.workspace_id=$2 AND c.ticket_id=ANY($3::uuid[]) AND c.occurred_at<$4
 AND c.kind IN ('ticket.created','ticket.closed','ticket.reopened','external.takeover')
WINDOW revision AS (PARTITION BY c.ticket_id,c.source_revision,c.occurred_at,c.is_history)`

type reportSource struct {
	analytics.Event
	action, outcome string
}

func (s reportSource) appendTo(dst []analytics.Event) []analytics.Event {
	// One source revision may answer the previous round and open the next.
	seq := s.Seq * 8
	emit := func(kind, reason string) {
		seq++
		e := analytics.Event{ID: s.ID + ":" + kind, CaseID: s.CaseID, At: s.At, Seq: seq, Kind: kind, Reason: reason}
		if kind == "classified" {
			e.Type, e.Product, e.Severity = s.Type, s.Product, s.Severity
		}
		dst = append(dst, e)
	}
	switch s.outcome {
	case "resolved":
		emit("resolved", "")
		emit("acceptance", "passed")
		s.Reason = "confirmed"
	case "unresolved":
		emit("unresolved", "")
		emit("acceptance", "rejected")
	case "help":
		emit("assistance", "")
	}
	switch s.Kind {
	case "ticket.created":
		if s.Reason == "history_closed" {
			emit("imported", "closed")
		} else if s.Reason == "history" {
			emit("imported", "")
		} else {
			emit("accepted", "")
		}
	case "ticket.reopened":
		emit("reopened", "")
	case "ticket.closed":
		if s.Reason != "history_closed" {
			if s.Reason == "history" {
				s.Reason = ""
			}
			emit("closed", s.Reason)
		}
	case "external.takeover":
		emit("taken_over", "")
	case "ticket.updated":
		switch s.action {
		case "takeover":
			emit("taken_over", "")
		case "classify":
			emit("corrected", "")
		}
	}
	if s.Type != "" || s.Product != "" || s.Severity != "" {
		emit("classified", "")
	}
	return dst
}

// A published reply is distinct from a recommendation or a clarification.
// A plan rejection is not evidence of overturning the initial classification.
const reportDecisionsSQL = `
WITH judgments AS (
 SELECT p.ticket_id,p.task_id,p.created_at,p.result,row_number() OVER (PARTITION BY p.ticket_id,k.round ORDER BY p.created_at,p.task_id) AS ordinal
 FROM pm_results p JOIN tasks k ON k.id=p.task_id AND k.ticket_id=p.ticket_id
 WHERE p.organization_id=$1 AND p.workspace_id=$2 AND p.ticket_id=ANY($3::uuid[]) AND p.created_at<$4
 AND jsonb_typeof(p.result->'classification')='object'
), checks AS (
 SELECT v.ticket_id,v.plan_id,v.created_at,v.state
 FROM repair_verifications v WHERE v.organization_id=$1 AND v.workspace_id=$2 AND v.ticket_id=ANY($3::uuid[])
 AND v.created_at<$4 AND v.state IN ('passed','failed')
 UNION ALL
 SELECT e.ticket_id,e.plan_id,o.checked_at,e.state
 FROM engineering_steps e JOIN task_attempts a ON a.id=e.attempt_id AND a.task_id=e.task_id
 JOIN operation_receipts o ON o.id=a.receipt_id AND o.target_ref=a.id::text AND o.state='recorded'
 WHERE e.organization_id=$1 AND e.workspace_id=$2 AND e.ticket_id=ANY($3::uuid[]) AND o.checked_at<$4
 AND (e.stage='qa' AND e.state IN ('passed','failed') OR e.stage IN ('repair','diff') AND e.state='failed')
)
SELECT 'pm:'||p.task_id,p.ticket_id,p.created_at,'triaged','',
 CASE WHEN p.result#>>'{classification,kind}' IN ('operation','misunderstanding','defect','test','environment','data','feature','insufficient')
 THEN p.result#>>'{classification,kind}' ELSE '' END,
 CASE WHEN p.result#>>'{classification,severity}' IN ('S1','S2','S3','S4') AND NOT EXISTS
 (SELECT FROM report_events e WHERE e.report_id=p.ticket_id AND e.kind='ticket.updated'
 AND e.payload->>'action'='classify' AND e.occurred_at<=p.created_at)
 THEN p.result#>>'{classification,severity}' ELSE '' END
FROM judgments p
UNION ALL
SELECT 'retriage:'||task_id,ticket_id,created_at,'retriaged','','','' FROM judgments
WHERE ordinal>1 OR result->>'reassessment'='true'
UNION ALL
SELECT 'reply:'||task_id,ticket_id,created_at,'auto_answered','','','' FROM pm_publications
WHERE organization_id=$1 AND workspace_id=$2 AND ticket_id=ANY($3::uuid[]) AND created_at<$4 AND kind='reply'
UNION ALL
SELECT 'review:'||id,ticket_id,decided_at,'review_decided',
 CASE WHEN state='approved' THEN 'approved' ELSE 'returned' END,'','' FROM repair_plans
WHERE organization_id=$1 AND workspace_id=$2 AND ticket_id=ANY($3::uuid[]) AND decided_at<$4 AND state<>'pending'
UNION ALL
SELECT 'repair:'||plan_id,ticket_id,created_at,'repair_completed',
 CASE WHEN state='passed' THEN 'verified' ELSE '' END,'',''
 FROM (SELECT DISTINCT ON (ticket_id,plan_id) * FROM checks ORDER BY ticket_id,plan_id,created_at,state) first_check
ORDER BY 3,1`

const reportAttemptsSQL = `
SELECT a.id,k.ticket_id,CASE WHEN a.attempt=1 THEN k.dispatched_at ELSE a.created_at END,
 a.attempt>1,a.started_at,o.checked_at,
 CASE WHEN o.result->>'status'='cancelled' THEN 'canceled'
 WHEN o.result->>'status' IN ('failed','not_sent') THEN 'failed'
 WHEN a.phase IN ('completed','committed_unacked') THEN 'succeeded' ELSE '' END,
 (c.state IS DISTINCT FROM 'released' AND a.phase<>'not_sent' AND
 (c.attempt_id IS NOT NULL OR (a.started_at IS NOT NULL AND k.stage IN ('pm','rd','reviewer','qa')))),
 CASE WHEN c.state='settled' THEN c.tokens END,CASE WHEN c.state='settled' THEN c.cost::float8/100000000 END,coalesce(c.currency,'')
FROM tasks k JOIN task_attempts a ON a.task_id=k.id
LEFT JOIN operation_receipts o ON o.id=coalesce(a.receipt_id,a.reconciliation_id)
 AND o.target_ref=a.id::text AND o.state='recorded' AND o.action IN ('result','reconcile')
LEFT JOIN agent_charges c ON c.attempt_id=a.id
WHERE k.organization_id=$1 AND k.workspace_id=$2 AND k.ticket_id=ANY($3::uuid[]) AND a.created_at<$4`

type reportAttempt struct {
	analytics.Event
	retry      bool
	start, end *time.Time
	terminal   string
}

func (a reportAttempt) appendTo(dst []analytics.Event, until time.Time) []analytics.Event {
	emit := func(at time.Time, kind string, seq int64) {
		e := analytics.Event{ID: "attempt:" + a.AttemptID + ":" + kind, CaseID: a.CaseID, AttemptID: a.AttemptID, At: at, Kind: kind, Seq: 1<<61 + seq}
		if kind == "receipt" {
			e.Billable, e.Currency, e.Tokens, e.Cost = a.Billable, a.Currency, a.Tokens, a.Cost
		}
		dst = append(dst, e)
	}
	emit(a.At, "queued", 1)
	if a.retry {
		emit(a.At, "retried", 2)
	}
	if a.start != nil && a.start.Before(until) {
		emit(*a.start, "started", 3)
	}
	if a.end != nil && a.end.Before(until) && a.terminal != "" {
		emit(*a.end, a.terminal, 4)
		if a.Billable {
			emit(*a.end, "receipt", 5)
		}
	}
	return dst
}

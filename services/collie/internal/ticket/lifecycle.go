package ticket

import (
	"collie/internal/cases"
	"collie/internal/platform"
	"context"
	"github.com/jackc/pgx/v5"
)

func (s *request) scope() (platform.Scope, error) {
	var sc platform.Scope
	if sc.OrganizationID.Scan(s.org) != nil || sc.WorkspaceID.Scan(s.ws) != nil || sc.UserID.Scan(s.user) != nil {
		return sc, denied
	}
	return sc, nil
}

func (s *request) accept() error {
	if s.Lifecycle == nil {
		return conflict
	}
	sc, err := s.scope()
	if err != nil {
		return err
	}
	v, err := s.currentVersion()
	if err != nil {
		return err
	}
	return s.Lifecycle.Accept(s, s.tx, sc, cases.Response{TicketID: s.tid, VersionID: v, SourceRevision: str(s.detail, "sourceRevision"), ReceiptID: s.op, ReporterRef: s.user, Outcome: str(s.in, "outcome"), Comment: str(s.in, "comment")})
}

// ExternalReopen runs only after the authorized source handler has stopped the
// old input and persisted the reread snapshot and event in this transaction.
func ExternalReopen(ctx context.Context, tx pgx.Tx, sc platform.Scope, l cases.Lifecycle, ticket, event string) error {
	var ok bool
	if err := tx.QueryRow(ctx, `select true from ticket_events e join tickets t on t.id=e.ticket_id and t.binding_id=e.binding_id
 join source_bindings b on b.id=t.binding_id and b.kind<>'builtin' and b.enabled_at is not null
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision and v.id=e.version_id
 join operation_receipts o on o.id=e.id and o.action='receiveEvent' and o.state='recorded'
 and o.actor_ref='binding:'||b.id and o.target_ref=b.id::text and o.operation_key=e.event_id and o.request_digest=e.digest
 and o.result->>'versionId'=v.id::text and o.result->>'sourceRevision'=v.source_revision and not o.result?'jobId'
 where t.id=$1 and e.kind='ticket.reopened' and e.event_id=$2 and e.state='processed' and t.workspace_id=$3 and t.organization_id=$4 for update of t`, ticket, event, sc.WorkspaceID, sc.OrganizationID).Scan(&ok); err != nil {
		return err
	}
	return reopen(ctx, tx, sc, l, ticket)
}

func reopen(ctx context.Context, tx pgx.Tx, sc platform.Scope, l cases.Lifecycle, ticket string) error {
	r := cases.Reanalysis{TicketID: ticket}
	err := tx.QueryRow(ctx, `select v.id::text,coalesce(w.id::text,''),coalesce((
 select o.result#>>'{Clearance,EvidenceDigest}' from workflow_events f join operation_receipts o on o.id=f.receipt_id
 where f.run_id=w.id and f.stage='acceptance' and o.action='case.invite' and o.state='recorded' and o.target_ref=t.id::text
 order by f.sequence desc limit 1),'')
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 left join lateral(select id from workflow_runs where ticket_id=t.id and version_id<>v.id order by round desc limit 1) w on true
 where t.id=$1`, ticket).Scan(&r.NewVersionID, &r.PreviousRunID, &r.EvidenceDigest)
	// Manual-only tickets have no round to compare.
	if err != nil || r.PreviousRunID == "" {
		return err
	}
	if l == nil {
		return conflict
	}
	return l.Reopen(ctx, tx, sc, r)
}

// ExternalAccept consumes the source handler's already verified response.
// The handler owns event deduplication and source confirmation before entry.
func ExternalAccept(ctx context.Context, tx pgx.Tx, sc platform.Scope, l cases.Lifecycle, event string, r cases.Response) error {
	if l == nil || event == "" || r.ReporterRef == "" {
		return cases.Denied
	}
	var ok bool
	err := tx.QueryRow(ctx, `select true from tickets t join source_bindings b on b.id=t.binding_id and b.kind<>'builtin' and b.enabled_at is not null
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join operation_receipts o on o.target_ref=t.id::text and o.actor_ref=$1 and o.id=$2
 where t.id=$3 and t.workspace_id=$4 and t.organization_id=$5 and t.reporter_ref=$6
 and v.id=$7 and v.source_revision=$8 and o.action='acceptTicket' and o.state='recorded'
 and o.result->>'eventId'=$9 and o.result->>'versionId'=v.id::text
 and o.result#>>'{request,outcome}'=$10 and coalesce(o.result#>>'{request,comment}','')=$11
 for update of t`, sc.UserID.String(), r.ReceiptID, r.TicketID, sc.WorkspaceID, sc.OrganizationID, r.ReporterRef, r.VersionID, r.SourceRevision, event, r.Outcome, r.Comment).Scan(&ok)
	if err != nil {
		return err
	}
	return l.Accept(ctx, tx, sc, r)
}

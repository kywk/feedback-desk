package ticket

import (
	"context"
	"errors"
	"time"

	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

// SourceResponse is issued by the trusted source verifier. VersionID is
// the local input the reporter answered, Revision the reread source head.
type SourceResponse struct {
	Organization, Workspace, Engineer, Binding, Ticket, VersionID           string
	EventID, ExternalID, Reporter, Revision, Outcome, Comment, InvitationID string
	OccurredAt                                                              time.Time
}

// RecordSourceResponse runs after signature verification, an authenticated
// reread and locked binding revalidation. No normal intake job is scheduled.
func RecordSourceResponse(ctx context.Context, tx pgx.Tx, s platform.Scope, l cases.Lifecycle, e SourceResponse, b source.Binding, r source.Snapshot) error {
	if e.EventID == "" || e.Reporter == "" || e.Revision == "" || e.OccurredAt.IsZero() || b.Kind == "builtin" || !b.Staff ||
		e.Engineer != s.UserID.String() || e.Organization != s.OrganizationID.String() || e.Workspace != s.WorkspaceID.String() ||
		b.ExternalID != e.ExternalID || r.TicketID != e.ExternalID || r.ReporterRef != e.Reporter || r.Version != e.Revision || !one(e.Outcome, "resolved unresolved help reopen") {
		return cases.Denied
	}
	digest := hash(e)
	var previous string
	err := tx.QueryRow(ctx, "select digest from ticket_events where binding_id=$1 and event_id=$2", e.Binding, e.EventID).Scan(&previous)
	if err == nil {
		if previous != digest {
			return cases.KeyConflict
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var version, revision, status, control string
	err = tx.QueryRow(ctx, `select v.id::text,v.source_revision,t.status,t.control from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.id=$1 and t.binding_id=$2 and t.external_id=$3 and t.reporter_ref=$4 and t.instance_key=$5 and t.deleted_at is null and $6<=clock_timestamp() for update of t`, e.Ticket, e.Binding, e.ExternalID, e.Reporter, b.Instance, e.OccurredAt).Scan(&version, &revision, &status, &control)
	if err != nil {
		return err
	}
	if version != e.VersionID {
		return cases.Stale
	}
	if e.Outcome == "resolved" {
		if r.Status != "closed" {
			return cases.Stale
		}
	} else if !r.Writable() || !(binding{config: obj{"filters": b.Filters}}).accepts(r) {
		return cases.Stale
	}
	op := newID()
	event := func(kind, ver string) error {
		_, err := tx.Exec(ctx, `insert into ticket_events(id,organization_id,workspace_id,binding_id,event_id,ticket_id,kind,digest,occurred_at,state,version_id)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'processed',$10)`, op, s.OrganizationID, s.WorkspaceID, e.Binding, e.EventID, e.Ticket, kind, digest, e.OccurredAt, ver)
		return err
	}
	receipt := func(actor, key, action, target string, result obj) error {
		_, err := tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,'recorded',$9,now())`, op, s.OrganizationID, s.WorkspaceID, actor, key, action, target, digest, result)
		return err
	}
	if e.Outcome != "reopen" {
		var current bool
		err = tx.QueryRow(ctx, `select exists(select from operation_receipts o join workflow_events f on f.receipt_id=o.id
 join workflow_runs w on w.id=f.run_id where o.id::text=$1 and o.action='case.invite' and o.state='recorded'
 and o.actor_ref=$2 and o.target_ref=$3 and w.version_id=$4 and f.stage='acceptance'
 and o.checked_at<=$5 and w.stopped_at is null and w.ticket_id::text=o.target_ref)`, e.InvitationID, e.Engineer, e.Ticket, version, e.OccurredAt).Scan(&current)
		if err != nil {
			return err
		}
		if !current {
			return cases.Stale
		}
		if err = event("acceptance."+e.Outcome, version); err != nil {
			return err
		}
		if err = receipt(e.Engineer, "source:"+e.Binding+":"+e.EventID, "acceptTicket", e.Ticket, obj{"eventId": e.EventID, "versionId": version, "sourceRevision": r.Version, "request": obj{"outcome": e.Outcome, "comment": e.Comment}}); err != nil {
			return err
		}
		err = ExternalAccept(ctx, tx, s, l, e.EventID, cases.Response{TicketID: e.Ticket, VersionID: version, SourceRevision: revision, ReceiptID: op, ReporterRef: e.Reporter, Outcome: e.Outcome, Comment: e.Comment})
		if err != nil || e.Outcome != "unresolved" {
			return err
		}
	} else if status != "closed" || !one(control, "active cancelled") || r.Status != "open" {
		return cases.Conflict
	}
	if r.Version == revision || r.Summary == "" {
		return cases.Stale
	}
	if err = queue.StopVersion(ctx, tx, version, "reopen"); err != nil {
		return err
	}
	next := newID()
	if r.Labels == nil {
		r.Labels = []string{}
	}
	snap := obj{"summary": r.Summary, "description": r.Description, "sourceState": r.SourceState, "control": r.Control, "labels": r.Labels, "environment": r.Environment, "component": r.Component, "inputRef": op}
	_, err = tx.Exec(ctx, `insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot)
 select $1,organization_id,workspace_id,id,current_revision+1,$3,$4,$5,$6,nullif($7,''),nullif($8,''),coalesce($9,'{}'::text[]),$10::jsonb#>>'{environment,name}',$10::jsonb#>>'{environment,version}',$10 from tickets where id=$2`, next, e.Ticket, r.Version, hash([]any{r, op}), r.Summary, r.Description, r.IssueType, r.Priority, r.Labels, snap)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `update tickets set current_revision=current_revision+1,status='open',control='active',phase='intake',closed_at=null where id=$1`, e.Ticket); err != nil {
		return err
	}
	if e.Outcome == "reopen" {
		if err = event("ticket.reopened", next); err != nil {
			return err
		}
		if err = receipt("binding:"+e.Binding, e.EventID, "receiveEvent", e.Binding, obj{"eventId": e.EventID, "versionId": next, "sourceRevision": r.Version}); err != nil {
			return err
		}
		return ExternalReopen(ctx, tx, s, l, e.Ticket, e.EventID)
	}
	var re cases.Reanalysis
	err = tx.QueryRow(ctx, `update outbox_events set delivered_at=now() where event_key=$1 and topic='case.reopen' and delivered_at is null returning payload`, "reopen:"+op).Scan(&re)
	if err != nil {
		return err
	}
	re.NewVersionID = next
	return l.Reopen(ctx, tx, s, re)
}

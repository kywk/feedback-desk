package cases

import (
	"collie/internal/platform"
	"collie/internal/queue"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

func (s Store) Accept(ctx context.Context, tx pgx.Tx, sc platform.Scope, r Response) error {
	x := session{s, ctx, tx, sc, ""}
	if e := x.lock(false); e != nil {
		return e
	}
	if e := x.group(r.TicketID, ""); e != nil {
		return e
	}
	i, _, e := x.input(r.TicketID)
	if e != nil {
		return e
	}
	if i.Reporter != r.ReporterRef || i.Kind == "builtin" && i.Reporter != sc.UserID.String() {
		return Denied
	}
	if i.VersionID != r.VersionID || i.SourceRevision != r.SourceRevision {
		return Stale
	}
	if !i.live() || i.Phase != "acceptance" {
		return Conflict
	}
	var d delivery
	e = x.row(`select o.result from operation_receipts o join workflow_events w on w.receipt_id=o.id
 join operation_receipts a on a.id=$1 and a.action='acceptTicket' and a.target_ref=$2 and a.actor_ref=$3 and a.state='recorded'
 where w.run_id=$4 and w.stage='acceptance' and o.action='case.invite' and o.target_ref=$2 and o.state='recorded' and o.external_ref is not null
 and not exists(select from acceptances where run_id=w.run_id or receipt_id=a.id)
 order by w.sequence desc limit 1`, r.ReceiptID, i.TicketID, sc.UserID.String(), i.RunID).Scan(&d)
	if e != nil {
		return missing(e)
	}
	c := d.Clearance
	if _, _, e = x.owner(c.Subject); e != nil {
		return e
	}
	if c.RunID != i.RunID || c.TicketID != i.TicketID || c.VersionID != i.VersionID || c.SourceRevision != i.SourceRevision || s.Current == nil || !s.Current(ctx, tx, sc, c) {
		return Stale
	}
	status, phase, control := "open", "handoff", "active"
	switch r.Outcome {
	case "resolved":
		status, phase = "closed", "completed"
	case "help":
		control = "manual_takeover"
	case "unresolved":
	default:
		return Invalid
	}
	if e = x.exec(`insert into acceptances(id,organization_id,workspace_id,run_id,reporter_ref,decision,receipt_id,note)
 values($1,$2,$3,$4,$5,$6,$7,nullif($8,''))`, id(), sc.OrganizationID, sc.WorkspaceID, i.RunID, i.Reporter, r.Outcome, r.ReceiptID, r.Comment); e != nil {
		return e
	}
	if e = x.event(i.RunID, phase, r.Outcome, r.ReceiptID); e != nil {
		return e
	}
	if status == "closed" {
		if e = x.exec(`update workflow_runs set state='completed',stopped_at=clock_timestamp() where id=$1`, i.RunID); e != nil {
			return e
		}
	}
	if e = queue.StopVersion(ctx, tx, i.VersionID, r.Outcome); e != nil {
		return e
	}
	if e = x.exec(`update tickets set status=$2,phase=$3,control=$4,closed_at=case when $2='closed' then clock_timestamp() end where id=$1`, i.TicketID, status, phase, control); e != nil {
		return e
	}
	if r.Outcome != "unresolved" {
		return nil
	}
	// External handlers ingest the new authoritative snapshot and call Reopen
	// in this transaction. Builtin responses advance the local input here.
	if i.Kind != "builtin" {
		return x.enqueue("reopen:"+r.ReceiptID, "case.reopen", Reanalysis{TicketID: i.TicketID, PreviousRunID: i.RunID, EvidenceDigest: c.EvidenceDigest})
	}
	next := id()
	if e = x.exec(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot)
 select $1,organization_id,workspace_id,ticket_id,revision+1,'v'||(revision+1),$2,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot||jsonb_build_object('inputRef',$3::text)
 from ticket_versions where id=$4`, next, digest(r), r.ReceiptID, i.VersionID); e != nil {
		return e
	}
	if e = x.exec(`update tickets set current_revision=current_revision+1 where id=$1`, i.TicketID); e != nil {
		return e
	}
	return s.Reopen(ctx, tx, sc, Reanalysis{i.TicketID, i.RunID, next, c.EvidenceDigest})
}

// Comparison contains only references and digests. Analyze must reauthorize
// any underlying evidence before preparing the new analysis.
type Comparison struct {
	Reanalysis
	PreviousInput, NewInput, PlanDigest, DeploymentDigest, Decision, PublicVersion string
	VerificationIDs                                                                []string
}

// Reclaim preserves the original actor even for binding-owned receiveEvent receipts.
type Reclaim struct {
	Reanalysis
	Actor                 string
	TicketRow, BindingRow int64
}

func (r Reanalysis) Busy(ctx context.Context, tx pgx.Tx) (bool, error) {
	var busy bool
	err := tx.QueryRow(ctx, `select exists(select from agent_tasks where input_version_id=w.version_id and state not in ('failed','completed','cancelled'))
 or exists(select from work_items where run_id=w.id and state in ('leased','reconciling','pending'))
 from workflow_runs w where w.id=$1 and w.ticket_id=$2`, r.PreviousRunID, r.TicketID).Scan(&busy)
	return busy, err
}

func (s Store) Reopen(ctx context.Context, tx pgx.Tx, sc platform.Scope, r Reanalysis) error {
	x := session{s, ctx, tx, sc, ""}
	if e := x.lock(false); e != nil {
		return e
	}
	if e := x.group(r.TicketID, ""); e != nil {
		return e
	}
	i, a, e := x.input(r.TicketID)
	if e != nil {
		return e
	}
	if !i.active() || i.VersionID != r.NewVersionID {
		return Stale
	}
	key := "compare:" + r.NewVersionID
	var prior Comparison
	e = x.row(`select payload from outbox_events where event_key=$1`, key).Scan(&prior)
	if e == nil {
		if prior.Reanalysis != r {
			return Conflict
		}
		return nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return e
	}
	if i.RunID != "" || i.Phase != "handoff" && i.Phase != "intake" {
		return Conflict
	}
	var old string
	var d delivery
	c := Comparison{Reanalysis: r}
	e = x.row(`select p.id::text,p.input_digest,n.input_digest,coalesce(o.result,'{}'::jsonb),coalesce(a.decision,'')
 from workflow_runs w join ticket_versions p on p.id=w.version_id join ticket_versions n on n.ticket_id=p.ticket_id and n.id=$1
 left join acceptances a on a.run_id=w.id
 left join lateral(select o.result from workflow_events f join operation_receipts o on o.id=f.receipt_id
 where f.run_id=w.id and f.stage='acceptance' and o.action='case.invite' and o.state='recorded' order by f.sequence desc limit 1) o on true
 where w.id=$2 and w.ticket_id=$3 and p.revision<n.revision
 and w.round=(select max(round) from workflow_runs where ticket_id=w.ticket_id)`, r.NewVersionID, r.PreviousRunID, i.TicketID).Scan(&old, &c.PreviousInput, &c.NewInput, &d, &c.Decision)
	if e != nil {
		return missing(e)
	}
	if d.Clearance.EvidenceDigest != r.EvidenceDigest || c.PreviousInput == c.NewInput {
		return Stale
	}
	if e = queue.StopVersion(ctx, tx, old, "reopen"); e != nil {
		return e
	}
	c.PlanDigest = d.Clearance.PlanDigest
	c.DeploymentDigest = d.Clearance.DeploymentDigest
	c.VerificationIDs = d.Clearance.VerificationIDs
	c.PublicVersion = d.Invitation.Version
	busy, e := r.Busy(ctx, tx)
	if e != nil {
		return e
	}
	if busy || !a.Operate || s.Analyze == nil || !s.Analyze(ctx, tx, sc, c) {
		if e = x.exec(`update tickets set phase='handoff' where id=$1 and phase<>'handoff'`, i.TicketID); e != nil || !busy {
			return e
		}
		pending := Reclaim{Reanalysis: r, Actor: sc.UserID.String()}
		if e = x.row(`select t.row_version,b.row_version from tickets t join source_bindings b on b.id=t.binding_id where t.id=$1`, i.TicketID).Scan(&pending.TicketRow, &pending.BindingRow); e != nil {
			return e
		}
		return x.exec(`insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token)
 values($1,$2,$3,$4,'case.reclaim',$5,clock_timestamp(),0,0)
 on conflict(organization_id,workspace_id,event_key) do nothing`, id(), sc.OrganizationID, sc.WorkspaceID, "reclaim:"+i.VersionID, pending)
	}
	var occupied bool
	if e = x.row(`select exists(select from work_items where dedup_key='ticket:'||$1::text||':analyze')`, i.VersionID).Scan(&occupied); e != nil {
		return e
	}
	if occupied {
		return Conflict
	}
	if e = x.enqueue(key, "case.comparison", c); e != nil {
		return e
	}
	job, e := queue.ScheduleAnalysis(ctx, tx, i.VersionID, key)
	if e != nil {
		return e
	}
	if job == "" {
		return Conflict
	}
	var run string
	if e = x.row("select run_id::text from work_items where id=$1", job).Scan(&run); e != nil {
		return e
	}
	if e = x.event(run, "analysis", digest(c), ""); e != nil {
		return e
	}
	return x.exec(`update tickets set phase='triage' where id=$1`, i.TicketID)
}

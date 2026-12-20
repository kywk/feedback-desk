package intake

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"collie/internal/queue"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var Conflict = errors.New("event key reused or source moved")

type Sync struct {
	source.Scope
	Binding string
	Reader  source.Reader
}
type Result struct{ Receipt, Ticket, Version, Job string }
type observation struct {
	source.Binding
	Ticket, Version, Revision, Control string
}

func id() string { return uuid.Must(uuid.NewV7()).String() }

func (s Sync) observe(ctx context.Context, tx pgx.Tx, ext, action string) (observation, error) {
	var o observation
	b, e := s.Access(ctx, tx, s.Binding, ext, action)
	if e != nil {
		return o, e
	}
	o.Binding = b
	e = tx.QueryRow(ctx, `select t.id::text,v.id::text,v.source_revision,t.control from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.instance_key=$1 and t.external_id=$2 and t.binding_id=$3 and t.deleted_at is null`, b.Instance, ext, s.Binding).Scan(&o.Ticket, &o.Version, &o.Revision, &o.Control)
	if errors.Is(e, pgx.ErrNoRows) {
		e = nil
	}
	return o, e
}

// Receive accepts an authenticated binding, never a tenant from the notification.
// Only a trusted adapter may attest an authorized trigger (including echo suppression).
func (s Sync) Receive(ctx context.Context, ch Channel, c source.Change, authorized bool) (Result, error) {
	return s.receive(ctx, ch, c, authorized, "", nil)
}
func (s Sync) receive(ctx context.Context, ch Channel, c source.Change, authorized bool, imp string, page *source.Binding) (Result, error) {
	var out Result
	if !validChange(c) {
		return out, ErrInvalid
	}
	action := map[Channel]string{Push: "webhook", Poll: "sync"}[ch]
	if action == "" || s.Reader == nil {
		return out, ErrDenied
	}
	c.OccurredAt = c.OccurredAt.UTC()
	var old observation
	err := s.Within(ctx, func(tx pgx.Tx) error { var e error; old, e = s.observe(ctx, tx, c.TicketID, action); return e })
	if err != nil {
		return out, err
	}
	if page != nil && !reflect.DeepEqual(*page, old.Binding) {
		return out, Conflict
	}
	if isNative(old.Binding) {
		if _, err = s.adapter(old.Binding); err != nil {
			return out, err
		}
	}
	r, err := s.Reader.Read(ctx, old.Reference)
	if err != nil {
		return out, err
	}
	if r.TicketID != c.TicketID || !valid(r.Version, r.Summary, r.Description, r.ReporterRef, r.SourceState, r.Status, r.Control) {
		return out, ErrDenied
	}
	matched, err := s.matches(ctx, old.Binding, r)
	if err != nil {
		return out, err
	}
	err = s.Within(ctx, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select id from workspaces where id=$1 for update", s.Workspace); e != nil {
			return e
		}
		now, e := s.observe(ctx, tx, c.TicketID, action)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(old.Binding, now.Binding) {
			return Conflict
		}
		out, e = s.lookup(ctx, tx, c)
		if e == nil {
			// Explicit historical import may admit an event previously skipped before enablement.
			if imp != "" && out.Ticket == "" && now.Ticket == "" && matched {
				if e = s.advance(ctx, tx, &out, now, r); e != nil {
					return e
				}
				if _, e = tx.Exec(ctx, "update ticket_events set ticket_id=$2,version_id=$3,state='processed' where id=$1", out.Receipt, out.Ticket, out.Version); e != nil {
					return e
				}
				_, e = tx.Exec(ctx, "update operation_receipts set result=result||jsonb_build_object('ticketId',$2::text,'versionId',$3::text) where id=$1", out.Receipt, out.Ticket, out.Version)
				return e
			}
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if !reflect.DeepEqual(old, now) {
			return Conflict
		}
		out = Result{Receipt: id(), Ticket: old.Ticket, Version: old.Version}
		state := "processed"
		if old.Ticket == "" && (imp == "" && c.OccurredAt.Before(old.Enabled) || !matched) {
			state = "ignored"
		} else {
			if old.Revision != r.Version {
				if e = s.advance(ctx, tx, &out, old, r); e != nil {
					return e
				}
			}
			authorized = authorized && matched
			trigger := old.Trigger == "automatic" || old.Trigger == "label" && slices.Contains(r.Labels, old.Value) || old.Trigger == "command" && c.Kind == "analysis.requested"
			if imp == "" && authorized && trigger && c.SourceRevision == r.Version && r.Writable() && (old.Control == "" || old.Control == "active") && !c.OccurredAt.Before(old.Enabled) && !strings.HasSuffix(c.Kind, ".deleted") && c.Kind != "ticket.closed" {
				out.Job, e = queue.ScheduleAnalysis(ctx, tx, out.Version, out.Receipt)
				if e != nil {
					return e
				}
			}
		}
		_, e = tx.Exec(ctx, `insert into ticket_events(id,organization_id,workspace_id,binding_id,event_id,ticket_id,kind,digest,occurred_at,state,version_id)
 values($1,$2,$3,$4,$5,nullif($6,'')::uuid,$7,$8,$9,$10,nullif($11,'')::uuid)`, out.Receipt, s.Org, s.Workspace, s.Binding, c.EventID, out.Ticket, c.Kind, digest(c), c.OccurredAt, state, out.Version)
		if e != nil {
			return e
		}
		meta := map[string]string{"eventId": c.EventID, "sourceRevision": c.SourceRevision}
		if out.Ticket != "" {
			meta["ticketId"] = out.Ticket
			meta["versionId"] = out.Version
		}
		if out.Job != "" {
			meta["jobId"] = out.Job
		}
		if c.CommentID != "" {
			meta["commentId"] = c.CommentID
		}
		_, e = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 values($1,$2,$3,$4,$5,'receiveEvent',$6,$7,'recorded',$8,now())`, out.Receipt, s.Org, s.Workspace, "binding:"+s.Binding, c.EventID, s.Binding, digest(c), meta)
		return e
	})
	if err != nil {
		return Result{}, err
	}
	return out, nil
}
func admits(filters map[string]any, r source.Snapshot) bool {
	for k, vs := range map[string][]string{"issueTypes": {r.IssueType}, "statuses": {r.Status, r.SourceState}, "components": {r.Component}, "priorities": {r.Priority}, "labels": r.Labels} {
		raw, exists := filters[k]
		opts, ok := raw.([]any)
		if exists && !ok {
			return false
		}
		if len(opts) > 0 && !slices.ContainsFunc(opts, func(v any) bool { x, ok := v.(string); return ok && slices.Contains(vs, x) }) {
			return false
		}
	}
	return true
}
func (s Sync) advance(ctx context.Context, tx pgx.Tx, out *Result, o observation, r source.Snapshot) error {
	var rev int64
	if out.Ticket == "" {
		out.Ticket = id()
		e := tx.QueryRow(ctx, `with n as (update workspaces set next_number=next_number+1 where id=$3 returning key_prefix||'-'||(next_number-1) as display)
 insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision,closed_at)
 select $1,$2,$3,$4,$5,$6,display,$7,$8,'intake',$9,1,case when $8 in ('closed','cancelled') then now() end from n returning current_revision`, out.Ticket, s.Org, s.Workspace, s.Binding, o.Instance, r.TicketID, r.ReporterRef, r.Status, r.Control).Scan(&rev)
		if e != nil {
			return e
		}
	} else {
		e := tx.QueryRow(ctx, `update tickets set current_revision=current_revision+1,reporter_ref=$2,status=$3,control=case when control='active' then $4 else control end,
 closed_at=case when $3 in ('closed','cancelled') then now() end where id=$1 returning current_revision`, out.Ticket, r.ReporterRef, r.Status, r.Control).Scan(&rev)
		if e != nil {
			return e
		}
		if e = queue.CancelVersion(ctx, tx, o.Version); e != nil {
			return e
		}
	}
	out.Version = id()
	if r.Labels == nil {
		r.Labels = []string{}
	}
	m := map[string]any{"summary": r.Summary, "description": r.Description, "sourceState": r.SourceState, "control": r.Control, "labels": r.Labels, "environment": r.Environment}
	if r.Component != "" {
		m["component"] = r.Component
	}
	_, e := tx.Exec(ctx, `insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,issue_type,priority,labels,environment_name,environment_version,snapshot)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''),nullif($11,''),$12,$13::jsonb#>>'{environment,name}',$13::jsonb#>>'{environment,version}',$13)`, out.Version, s.Org, s.Workspace, out.Ticket, rev, r.Version, digest(r), r.Summary, r.Description, r.IssueType, r.Priority, r.Labels, m)
	return e
}

// Pull commits a cursor only after every event has a durable receipt.
// A failed page is safe to restart. Historical imports have separate cursors.
func (s Sync) Pull(ctx context.Context, operation string) error {
	stream, ok := s.Reader.(source.Stream)
	if !ok {
		return ErrDenied
	}
	var b source.Binding
	var cursor string
	var generation int64
	var from, until time.Time
	name := "changes"
	if operation != "" {
		name = "import:" + operation
	}
	err := s.Within(ctx, func(tx pgx.Tx) error {
		var e error
		b, e = s.Access(ctx, tx, s.Binding, "", "sync")
		if e != nil {
			return e
		}
		if operation != "" {
			e = tx.QueryRow(ctx, `select (result#>>'{range,from}')::timestamptz,(result#>>'{range,until}')::timestamptz from operation_receipts where id=$1 and target_ref=$2 and actor_ref=$3 and action='importSource' and state='accepted'`, operation, s.Binding, s.User).Scan(&from, &until)
			if e != nil {
				return e
			}
		}
		if isNative(b) {
			name += ":" + strconv.FormatInt(b.Epoch, 10)
			if _, e = s.adapter(b); e != nil {
				return e
			}
		}
		return tx.QueryRow(ctx, "select coalesce(cursor,''),coalesce(row_version,0) from (select 1) seed left join source_cursors on binding_id=$1 and stream=$2", s.Binding, name).Scan(&cursor, &generation)
	})
	if err != nil {
		return err
	}
	var p source.Page
	var decisions []bool
	if isNative(b) {
		poller, ok := stream.(NativePoller)
		if !ok {
			return source.Hidden
		}
		p, decisions, err = poller.PollAuthorized(ctx, b.Reference, cursor)
		if err == nil && len(decisions) != len(p.Changes) {
			return ErrInvalid
		}
	} else {
		p, err = stream.Changes(ctx, b.Reference, cursor)
	}
	if err != nil {
		return err
	}
	if !valid(p.NextCursor) || len(p.Changes) > 0 && p.NextCursor == cursor {
		return ErrInvalid
	}
	for i, c := range p.Changes {
		if !validChange(c) {
			return ErrInvalid
		}
		if operation != "" && (c.OccurredAt.Before(from) || !c.OccurredAt.Before(until)) {
			continue
		}
		item := b
		item.ExternalID = c.TicketID
		authorized := b.Kind == "airedale" && (c.Kind == "ticket.created" || c.Kind == "ticket.reopened")
		if isNative(b) {
			authorized = decisions[i]
		}
		if _, err = s.receive(ctx, Poll, c, authorized, operation, &item); err != nil {
			return err
		}
	}
	return s.Within(ctx, func(tx pgx.Tx) error {
		current, e := s.Access(ctx, tx, s.Binding, "", "sync")
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(b, current) {
			return Conflict
		}
		tag, e := tx.Exec(ctx, `insert into source_cursors(id,organization_id,workspace_id,binding_id,stream,cursor,last_success_at)
 values($1,$2,$3,$4,$5,$6,now()) on conflict(organization_id,workspace_id,binding_id,stream) do update set cursor=excluded.cursor,last_success_at=now() where source_cursors.row_version=$7`, id(), s.Org, s.Workspace, s.Binding, name, p.NextCursor, generation)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return Conflict
		}
		if operation != "" && (isNative(b) || len(p.Changes) == 0) {
			tag, e = tx.Exec(ctx, `update operation_receipts set state='recorded',checked_at=now() where id=$1 and state='accepted'`, operation)
			if e == nil && tag.RowsAffected() != 1 {
				return Conflict
			}
		}
		return e
	})
}

// Due respects the configured interval. Imports are authorized independently.
func (s Sync) Due(ctx context.Context) error {
	var op string
	var due bool
	e := s.Within(ctx, func(tx pgx.Tx) error {
		if _, err := s.Access(ctx, tx, s.Binding, "", "sync"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `select coalesce((select id::text from operation_receipts where target_ref=$1 and actor_ref=$2 and action='importSource' and state='accepted' order by created_at limit 1),''),
 exists(select from source_bindings b left join source_cursors c on c.binding_id=b.id and c.stream=case when b.kind in ('jira','gitlab') then 'changes:'||b.writer_epoch::text else 'changes' end where b.id::text=$1 and b.sync_mode in ('poll','hybrid') and (c.last_success_at is null or c.last_success_at+coalesce(b.interval_seconds,60)*interval '1 second'<=clock_timestamp()))`, s.Binding, s.User).Scan(&op, &due)
	})
	if e != nil {
		return e
	}
	if op != "" {
		if e = s.Pull(ctx, op); e != nil {
			return e
		}
	}
	if due {
		return s.Pull(ctx, "")
	}
	return nil
}

func validChange(c source.Change) bool {
	if !valid(c.EventID, c.TicketID, c.SourceRevision) || len([]rune(c.EventID)) > 256 || c.OccurredAt.IsZero() || strings.HasPrefix(c.Kind, "comment.") != valid(c.CommentID) || c.CommentID != "" && !valid(c.CommentID) {
		return false
	}
	switch c.Kind {
	case "ticket.created", "ticket.updated", "ticket.reopened", "ticket.closed", "ticket.deleted", "comment.created", "comment.updated", "comment.deleted", "analysis.requested":
	default:
		return false
	}
	return true
}

// Lookup verifies current access before returning an existing ACK receipt.
// It never creates a ticket or schedules a job.
func (s Sync) Lookup(ctx context.Context, ch Channel, c source.Change) (Result, error) {
	action := map[Channel]string{Push: "webhook", Poll: "sync"}[ch]
	if action == "" || !validChange(c) || s.Reader == nil {
		return Result{}, ErrDenied
	}
	c.OccurredAt = c.OccurredAt.UTC()
	var b source.Binding
	err := s.Within(ctx, func(tx pgx.Tx) error {
		var e error
		b, e = s.Access(ctx, tx, s.Binding, c.TicketID, action)
		return e
	})
	if err != nil {
		return Result{}, err
	}
	r, err := s.Reader.Read(ctx, b.Reference)
	if err != nil {
		return Result{}, err
	}
	if r.TicketID != c.TicketID || r.Version == "" {
		return Result{}, ErrDenied
	}
	var out Result
	err = s.Within(ctx, func(tx pgx.Tx) error {
		current, e := s.Access(ctx, tx, s.Binding, c.TicketID, action)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, b) {
			return ErrDenied
		}
		out, e = s.lookup(ctx, tx, c)
		return e
	})
	if err != nil {
		return Result{}, err
	}
	return out, nil
}

func (s Sync) lookup(ctx context.Context, tx pgx.Tx, c source.Change) (Result, error) {
	var out Result
	var hash string
	e := tx.QueryRow(ctx, `select e.id::text,e.digest,coalesce(e.ticket_id::text,''),coalesce(e.version_id::text,''),coalesce(r.result->>'jobId','') from ticket_events e join operation_receipts r on r.id=e.id where e.binding_id=$1 and e.event_id=$2`, s.Binding, c.EventID).Scan(&out.Receipt, &hash, &out.Ticket, &out.Version, &out.Job)
	if e == nil && hash != digest(c) {
		return Result{}, Conflict
	}
	return out, e
}

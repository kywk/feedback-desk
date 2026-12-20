package resolution

import (
	"context"
	"reflect"

	"collie/internal/cases"
	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Reclaim accepts only the new input UUID. Never hold database locks across
// a source read. The second pass serializes with lifecycle changes and replay.
func (c Config) Reclaim(ctx context.Context, pool *pgxpool.Pool, worker platform.Scope, version string) error {
	id, err := uuid.Parse(version)
	if err != nil || id == uuid.Nil || id.String() != version {
		return cases.Invalid
	}
	key := "reclaim:" + version
	s := worker
	err = platform.WithScope(ctx, pool, worker, func(tx pgx.Tx) error {
		if err := verificationWorker(ctx, tx, worker); err != nil {
			return cases.Denied
		}
		var actor string
		if err := tx.QueryRow(ctx, `select payload->>'Actor' from outbox_events where event_key=$1 and topic='case.reclaim' and delivered_at is null`, key).Scan(&actor); err != nil {
			return err
		}
		if s.UserID.Scan(actor) != nil || s.UserID.String() != actor || s.UserID == worker.UserID {
			return cases.Denied
		}
		return nil
	})
	if err != nil {
		return err
	}

	type check struct {
		Pending                 cases.Reclaim
		Source                  observation
		Revision, Event, Digest string
	}
	inspect := func(tx pgx.Tx) (check, error) {
		var a check
		if err := verificationWorker(ctx, tx, worker); err != nil {
			return a, cases.Denied
		}
		err := tx.QueryRow(ctx, `select payload from outbox_events where topic='case.reclaim' and event_key=$1
 and organization_id=$2 and workspace_id=$3 and delivered_at is null and available_at<=clock_timestamp()
 and (lease_until is null or lease_until<=clock_timestamp()) for update`, key, s.OrganizationID, s.WorkspaceID).Scan(&a.Pending)
		if err != nil {
			return a, err
		}
		r := a.Pending
		if r.Actor != s.UserID.String() || r.NewVersionID != version {
			return a, cases.Stale
		}
		var binding, ext, instance, kind string
		o := observation{Scope: s, Ticket: r.TicketID, Version: version, Action: "comment"}
		err = tx.QueryRow(ctx, reclaimEvent, r.TicketID, version, r.PreviousRunID, r.TicketRow, r.BindingRow, r.Actor).Scan(&binding, &ext, &instance, &o.Reporter, &a.Revision, &a.Event, &a.Digest, &kind)
		if err != nil {
			return a, err
		}
		o.BindingID = binding
		o.Binding, err = actor(s).Access(ctx, tx, binding, ext, "comment")
		if err != nil || o.Binding.Instance != instance {
			return a, cases.Denied
		}
		if o.Binding.Kind != "builtin" {
			if _, err = actor(s).Access(ctx, tx, binding, ext, "sync"); err != nil {
				return a, cases.Denied
			}
		} else if kind == "acceptance.unresolved" && o.Reporter != r.Actor {
			return a, cases.Denied
		}
		if !o.Binding.Staff && !(o.Binding.Kind == "builtin" && kind == "acceptance.unresolved") {
			return a, cases.Denied
		}
		a.Source = o
		busy, err := r.Busy(ctx, tx)
		if err != nil {
			return a, err
		}
		if busy {
			return a, cases.Conflict
		}
		return a, nil
	}
	var before check
	err = platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
		var e error
		before, e = inspect(tx)
		return e
	})
	if err != nil {
		return err
	}
	if err = c.checkObservation(ctx, before.Source, v.Subject{SourceRevision: before.Revision}); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, observedKey{}, before.Source)
	return platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, "select true from workspaces where id=$1 and state='active' for update", s.WorkspaceID).Scan(&ok); err != nil {
			return err
		}
		live, err := inspect(tx)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(before, live) {
			return cases.Stale
		}
		r := live.Pending.Reanalysis
		if err = c.lifecycle(pool).Reopen(ctx, tx, s, r); err != nil {
			return err
		}
		busy, err := r.Busy(ctx, tx)
		if err != nil {
			return err
		}
		if busy {
			return cases.Conflict
		}
		_, err = tx.Exec(ctx, "update outbox_events set delivered_at=clock_timestamp() where event_key=$1 and topic='case.reclaim' and delivered_at is null", key)
		return err
	})
}

// Builtin events reference the receipt by event_id. External unresolved
// events describe the answered version, while reopen describes the new one.
const reclaimEvent = `select b.id::text,t.external_id,t.instance_key,t.reporter_ref,n.source_revision,e.event_id,e.digest,e.kind
 from tickets t join source_bindings b on b.id=t.binding_id
 join ticket_versions n on n.ticket_id=t.id and n.revision=t.current_revision
 join workflow_runs w on w.ticket_id=t.id and w.id=$3 and w.stopped_at is not null
 join operation_receipts o on o.id::text=n.snapshot->>'inputRef' and o.state='recorded' and not o.result?'jobId'
 join ticket_events e on e.binding_id=b.id and e.ticket_id=t.id and e.state='processed'
 and e.event_id=o.result->>'eventId' and e.digest=o.request_digest
 join users u on u.id::text=$6 and u.kind='human' and u.disabled_at is null
 where t.id=$1 and n.id=$2 and t.row_version=$4 and b.row_version=$5
 and t.deleted_at is null and t.closed_at is null and t.status='open' and t.control='active' and t.phase='handoff'
 and (e.kind<>'acceptance.unresolved' or exists(select from acceptances where run_id=w.id and receipt_id=o.id and decision='unresolved' and reporter_ref=t.reporter_ref))
 and ((b.kind='builtin' and e.event_id=o.id::text and e.version_id=n.id and o.actor_ref=$6 and o.target_ref=t.id::text
 and ((e.kind='reopen' and o.action='controlTicket' and o.result#>>'{request,action}'='reopen')
 or (e.kind='acceptance.unresolved' and o.action='acceptTicket' and o.result#>>'{request,outcome}'='unresolved')))
 or (b.kind<>'builtin' and e.id=o.id and o.result->>'sourceRevision'=n.source_revision and o.result->>'versionId'=e.version_id::text
 and ((e.kind='ticket.reopened' and e.version_id=n.id and o.action='receiveEvent' and o.actor_ref='binding:'||b.id
 and o.target_ref=b.id::text and o.operation_key=e.event_id)
 or (e.kind='acceptance.unresolved' and e.version_id=w.version_id and o.action='acceptTicket' and o.actor_ref=$6
 and o.target_ref=t.id::text and o.result#>>'{request,outcome}'='unresolved' and o.operation_key='source:'||b.id||':'||e.event_id))))
 for share of t,b,w,o,e,u`

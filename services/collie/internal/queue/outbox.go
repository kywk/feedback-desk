package queue

import (
	"context"
	"errors"

	src "collie/internal/source"
	"github.com/jackc/pgx/v5"
)

type delivery struct {
	id, user, operation string
	token               int64
	attempts            int
	unknown             bool
}

// Claim before any I/O. A crash after arming leaves a durable lookup-only marker.
func (s Store) take(ctx context.Context, kind string) (delivery, error) {
	var d delivery
	if s.TTL <= 0 || s.MaxAttempts < 1 {
		return d, ErrFenced
	}
	e := s.workerTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with candidate as (
 select o.id,r.actor_ref,r.state from outbox_events o join operation_receipts r on r.id::text=o.event_key
 join source_bindings b on b.id::text=o.payload->>'connectionId' and b.kind=$2
 where o.topic='ticket.comment' and r.result->>'ticketId'=o.payload->>'ticketId' and r.action='postMessage' and r.state in ('accepted','reconciling')
 and o.delivered_at is null and o.available_at<=clock_timestamp() and (o.lease_until is null or o.lease_until<=clock_timestamp())
 order by o.available_at,o.id limit 1 for update of o skip locked)
 update outbox_events o set attempts=attempts+1,lease_token=lease_token+1,lease_until=clock_timestamp()+$1::bigint*interval '1 microsecond'
 from candidate c where o.id=c.id returning o.id::text,c.actor_ref,o.event_key,o.lease_token,o.attempts,c.state='reconciling'`, s.TTL.Microseconds(), kind).Scan(&d.id, &d.user, &d.operation, &d.token, &d.attempts, &d.unknown)
	})
	return d, e
}

func (s Store) message(ctx context.Context, tx pgx.Tx, d delivery) (src.Comment, error) {
	var m src.Comment
	var binding, ext, instance string
	var epoch int64
	e := tx.QueryRow(ctx, `select b.id::text,t.external_id,t.instance_key,b.writer_epoch,v.source_revision,c.body,coalesce(o.payload->>'sourceETag','')
 from outbox_events o join tickets t on t.id::text=o.payload->>'ticketId'
 join source_bindings b on b.id=t.binding_id and b.id::text=o.payload->>'connectionId'
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join ticket_comments c on c.ticket_id=t.id and c.comment_ref=o.event_key and c.id::text=o.payload->>'commentId'
 where o.id=$1 and o.lease_token=$2 and o.lease_until>clock_timestamp() and o.delivered_at is null
 and o.event_key=$3 and o.payload->>'operationId'=o.event_key and o.payload->>'actorRef'=$4 and c.author_ref=$4
 and c.visibility='public' and c.deleted_at is null and c.revision='v1'
 and t.control='active' and t.status not in ('closed','cancelled') and t.closed_at is null and t.deleted_at is null
 and 'i'||t.current_revision=o.payload->>'inputRevision' and v.source_revision=o.payload->>'sourceRevision'
 and b.writer_epoch::text=o.payload->>'writerEpoch' and b.kind<>'builtin'
 and not exists(select from ticket_attachments a where a.comment_id=c.id)
 for update of o for share of t,b,c`, d.id, d.token, d.operation, d.user).Scan(&binding, &ext, &instance, &epoch, &m.Version, &m.Body, &m.ETag)
	if errors.Is(e, pgx.ErrNoRows) {
		return m, ErrFenced
	}
	if e != nil {
		return m, e
	}
	b, e := s.Access(ctx, tx, binding, ext, "comment")
	if e != nil {
		return m, e
	}
	if b.Instance != instance || b.Epoch != epoch || (b.Kind == "airedale" && !src.StrongETag(m.ETag)) {
		return m, ErrFenced
	}
	m.Staff = b.Staff
	m.Reference = b.Reference
	m.Operation = d.operation
	return m, nil
}

func (s Store) Deliver(ctx context.Context, w src.Writer) error {
	if w == nil {
		return ErrFenced
	}
	d, e := s.take(ctx, w.Kind())
	if e != nil {
		return e
	}
	s.User = d.user
	var msg src.Comment
	e = s.workerTx(ctx, func(tx pgx.Tx) error { var err error; msg, err = s.message(ctx, tx, d); return err })
	if e == nil {
		var snap src.Snapshot
		snap, e = w.Read(ctx, msg.Reference)
		if e == nil && (snap.TicketID != msg.ExternalID || !snap.Writable() || !d.unknown && (snap.Version != msg.Version || snap.ETag != msg.ETag)) {
			e = ErrFenced
		}
		if e == nil {
			e = s.workerTx(ctx, func(tx pgx.Tx) error {
				current, err := s.message(ctx, tx, d)
				if err != nil {
					return err
				}
				if current != msg {
					return ErrFenced
				}
				if !current.Staff && snap.ReporterRef != msg.Actor {
					return ErrFenced
				}
				_, err = tx.Exec(ctx, "update operation_receipts set state='reconciling',checked_at=now() where id=$1", d.operation)
				return err
			})
		}
	}
	if e != nil {
		return s.settle(ctx, d, e)
	}
	var ref string
	if d.unknown {
		ref, e = w.Lookup(ctx, msg)
	} else {
		ref, e = w.Post(ctx, msg)
	}
	if !d.unknown && errors.Is(e, src.Hidden) {
		return s.settle(ctx, d, e)
	}
	d.unknown = true
	if e != nil || ref == "" {
		return s.settle(ctx, d, src.Unknown)
	}
	return s.workerTx(ctx, func(tx pgx.Tx) error {
		current, err := s.message(ctx, tx, d)
		if err != nil {
			return err
		}
		if current != msg {
			return ErrFenced
		}
		return d.record(ctx, tx, "recorded", ref)
	})
}
func (s Store) settle(ctx context.Context, d delivery, cause error) error {
	state := "accepted"
	if d.unknown {
		state = "reconciling"
	} else if d.attempts >= s.MaxAttempts || errors.Is(cause, src.Hidden) || errors.Is(cause, ErrFenced) {
		state = "failed"
	}
	if e := s.workerTx(ctx, func(tx pgx.Tx) error { return d.record(ctx, tx, state, "") }); e != nil {
		return e
	}
	return cause
}
func (d delivery) record(ctx context.Context, tx pgx.Tx, state, ref string) error {
	tag, e := tx.Exec(ctx, `update outbox_events set lease_until=null,available_at=clock_timestamp()+$3::int*interval '1 second',
 delivered_at=case when $4 then now() end where id=$1 and lease_token=$2 and delivered_at is null and lease_until>clock_timestamp()`, d.id, d.token, 1<<min(d.attempts-1, 10), state == "recorded")
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return ErrFenced
	}
	_, e = tx.Exec(ctx, `update operation_receipts set state=$2,external_ref=nullif($3,''),checked_at=now() where id=$1 and state in ('accepted','reconciling')`, d.operation, state, ref)
	return e
}

package queue

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"time"

	src "collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Store is scoped to one workspace and a verified execution principal.
type Store struct {
	src.Scope
	Reader             src.Reader
	Limit, MaxAttempts int
	TTL                time.Duration
}

type Job struct {
	ID, Ticket, Version, Stage, Owner, Revision string
	Epoch, Token                                int64
	Attempts                                    int
	Until                                       time.Time
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// Schedule is also usable in the transaction that advances the input.
// UUIDs are immutable. A stage is unique for an effective ticket version.
func Schedule(ctx context.Context, tx pgx.Tx, version, stage string, priority int, delay time.Duration) (string, error) {
	if strings.TrimSpace(stage) == "" || priority < 0 || delay < 0 {
		return "", ErrFenced
	}
	var id string
	err := tx.QueryRow(ctx, `insert into work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch)
 select $1,t.organization_id,t.workspace_id,$2,'ticket:'||v.id||':'||$2,'pending',$3,clock_timestamp()+$4::bigint*interval '1 microsecond',0,0,b.writer_epoch
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision join source_bindings b on b.id=t.binding_id
 where v.id=$5 and t.control='active' and t.status not in ('closed','cancelled') and t.deleted_at is null and b.enabled_at is not null
 on conflict(organization_id,workspace_id,dedup_key) do nothing returning id::text`, newID(), stage, priority, delay.Microseconds(), version).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, "select id::text from work_items where dedup_key='ticket:'||$1::text||':'||$2", version, stage).Scan(&id)
	}
	return id, err
}

const currentJob = ` from work_items j join ticket_versions v on j.dedup_key='ticket:'||v.id||':'||j.stage
 join tickets t on t.id=v.ticket_id and t.current_revision=v.revision
 join source_bindings b on b.id=t.binding_id and b.writer_epoch=j.writer_epoch
 where t.control='active' and t.status not in ('closed','cancelled') and t.deleted_at is null and t.closed_at is null
 and b.enabled_at is not null and not b.filters?'_deleted' `

func (s Store) Claim(ctx context.Context, owner string) (Job, error) {
	var j Job
	if strings.TrimSpace(owner) == "" || s.TTL.Microseconds() < 1 || s.Limit < 1 || s.MaxAttempts < 1 {
		return j, ErrFenced
	}
	// Commit expiry even if no job is available.
	found := false
	err := s.Within(ctx, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", s.Workspace); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `update work_items set state='reconciling',lease_owner=null,lease_until=null,last_error='lease_expired'
 where state='leased' and lease_until<=clock_timestamp() and dedup_key like 'ticket:%'`); e != nil {
			return e
		}
		e := tx.QueryRow(ctx, `select j.id::text,t.id::text,v.id::text,j.stage,v.source_revision,j.writer_epoch`+currentJob+`
 and j.state='pending' and j.available_at<=clock_timestamp()
 and (select count(*) from work_items where state='leased' and lease_until>clock_timestamp())<$1
 and (b.kind='builtin' or exists(select from connection_grants g join connections c on c.id=g.connection_id
 join external_accounts a on a.instance_key=c.instance_key join workspace_members wm on wm.id=a.member_id join organization_members m on m.id=wm.member_id
 where g.id=b.grant_id and g.revoked_at is null and c.enabled and c.instance_key=t.instance_key and b.allowed_actions<@g.actions and a.verified_at is not null and m.user_id=$2))
 order by j.priority desc,j.available_at,j.id limit 1 for update of j skip locked`, s.Limit, s.User).Scan(&j.ID, &j.Ticket, &j.Version, &j.Stage, &j.Revision, &j.Epoch)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		j.Owner = owner
		e = tx.QueryRow(ctx, `update work_items set state='leased',lease_owner=$2,lease_until=clock_timestamp()+$3::bigint*interval '1 microsecond',lease_token=lease_token+1,attempts=attempts+1 where id=$1 returning attempts,lease_token,lease_until`, j.ID, owner, s.TTL.Microseconds()).Scan(&j.Attempts, &j.Token, &j.Until)
		if e != nil {
			return e
		}
		_, e = s.check(ctx, tx, j)
		found = e == nil
		return e
	})
	if err == nil && !found {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return Job{}, err
	}
	// A lease alone does not grant permission to dispatch.
	if err = s.Validate(ctx, j); err != nil {
		if fail := s.Fail(ctx, j, false); fail != nil {
			return Job{}, errors.Join(err, fail)
		}
		return Job{}, err
	}
	return j, nil
}

func (s Store) check(ctx context.Context, tx pgx.Tx, j Job) (src.Binding, error) {
	if j.Owner == "" {
		return src.Binding{}, ErrFenced
	}
	return s.inspect(ctx, tx, j)
}
func (s Store) inspect(ctx context.Context, tx pgx.Tx, j Job) (src.Binding, error) {
	var binding, ext, instance string
	e := tx.QueryRow(ctx, `select b.id::text,t.external_id,t.instance_key`+currentJob+`
 and j.id=$1 and j.lease_token=$3 and ((j.state='leased' and j.lease_owner=$2 and j.lease_until>clock_timestamp()) or (j.state='reconciling' and $2=''))
 and v.id=$4 and t.id=$5 and v.source_revision=$6 and j.writer_epoch=$7 and j.stage=$8 and j.attempts=$9
 for update of j for share of t,b`, j.ID, j.Owner, j.Token, j.Version, j.Ticket, j.Revision, j.Epoch, j.Stage, j.Attempts).Scan(&binding, &ext, &instance)
	if errors.Is(e, pgx.ErrNoRows) {
		return src.Binding{}, ErrFenced
	}
	if e != nil {
		return src.Binding{}, e
	}
	b, e := s.Access(ctx, tx, binding, ext, "read")
	if errors.Is(e, src.Hidden) || e == nil && instance != b.Instance {
		return b, ErrFenced
	}
	return b, e
}

func live(ctx context.Context, r src.Reader, b src.Binding, rev string) error {
	if b.Kind == "builtin" {
		return nil
	}
	if r == nil {
		return ErrFenced
	}
	snap, e := r.Read(ctx, b.Reference)
	if e != nil {
		return e
	}
	if snap.TicketID != b.ExternalID || snap.Version != rev || !snap.Writable() {
		return ErrFenced
	}
	return nil
}

// Validate immediately before dispatch. R7 still checks provider and policy permissions.
func (s Store) Validate(ctx context.Context, j Job) error {
	return s.guarded(ctx, j, func(pgx.Tx) error { return nil })
}
func (s Store) guarded(ctx context.Context, j Job, f func(pgx.Tx) error) error {
	var before src.Binding
	err := s.Within(ctx, func(tx pgx.Tx) error { var e error; before, e = s.check(ctx, tx, j); return e })
	if err != nil {
		return err
	}
	if err = live(ctx, s.Reader, before, j.Revision); err != nil {
		return err
	}
	return s.Within(ctx, func(tx pgx.Tx) error {
		b, e := s.check(ctx, tx, j)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(before, b) {
			return ErrFenced
		}
		return f(tx)
	})
}

// Complete applies only database effects. Remote calls belong outside this transaction.
func (s Store) Complete(ctx context.Context, j Job, apply func(pgx.Tx) error) error {
	return s.guarded(ctx, j, func(tx pgx.Tx) error {
		if apply != nil {
			if e := apply(tx); e != nil {
				return e
			}
			if _, e := s.check(ctx, tx, j); e != nil {
				return e
			}
		}
		return finish(ctx, tx, j, "completed", 0, "")
	})
}

func finish(ctx context.Context, tx pgx.Tx, j Job, state string, delay int, reason string) error {
	tag, e := tx.Exec(ctx, `update work_items set state=$2,lease_owner=null,lease_until=null,available_at=clock_timestamp()+$3::int*interval '1 second',last_error=nullif($4,'') where id=$1 and lease_until>clock_timestamp()`, j.ID, state, delay, reason)
	if e == nil && tag.RowsAffected() != 1 {
		return ErrFenced
	}
	return e
}
func (s Store) Heartbeat(ctx context.Context, j Job) error {
	return s.guarded(ctx, j, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, "update work_items set lease_until=clock_timestamp()+$2::bigint*interval '1 microsecond' where id=$1", j.ID, s.TTL.Microseconds())
		return e
	})
}
func (s Store) Fail(ctx context.Context, j Job, uncertain bool) error {
	return s.Within(ctx, func(tx pgx.Tx) error {
		if _, e := s.check(ctx, tx, j); e != nil {
			return e
		}
		if uncertain {
			return finish(ctx, tx, j, "reconciling", 0, "unknown")
		}
		if j.Attempts >= s.MaxAttempts {
			return finish(ctx, tx, j, "quarantined", 0, "exhausted")
		}
		return finish(ctx, tx, j, "pending", 1<<min(j.Attempts-1, 10), "transient")
	})
}

// Recovery returns one durable reconciliation candidate after a restart.
// It confers no lease. The caller must verify the external effect before Resolve.
func (s Store) Recovery(ctx context.Context) (Job, error) {
	var j Job
	err := s.Within(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `select j.id::text,t.id::text,v.id::text,j.stage,v.source_revision,j.writer_epoch,j.lease_token,j.attempts`+currentJob+`
 and j.state='reconciling' order by j.updated_at,j.id limit 1`).Scan(&j.ID, &j.Ticket, &j.Version, &j.Stage, &j.Revision, &j.Epoch, &j.Token, &j.Attempts)
		if e != nil {
			return e
		}
		_, e = s.inspect(ctx, tx, j)
		return e
	})
	if err != nil {
		return Job{}, err
	}
	return j, nil
}

// Resolve is called only after R7 has verified the side effect or its absence.
func (s Store) Resolve(ctx context.Context, j Job, recorded bool) error {
	j.Owner = ""
	var before src.Binding
	err := s.Within(ctx, func(tx pgx.Tx) error { var e error; before, e = s.inspect(ctx, tx, j); return e })
	if err != nil {
		return err
	}
	if err = live(ctx, s.Reader, before, j.Revision); err != nil {
		return err
	}
	return s.Within(ctx, func(tx pgx.Tx) error {
		b, e := s.inspect(ctx, tx, j)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(before, b) {
			return ErrFenced
		}
		_, e = tx.Exec(ctx, `update work_items set state=case when $2 then 'completed' when attempts>=$3 then 'quarantined' else 'pending' end,
 available_at=clock_timestamp()+interval '1 second' where id=$1`, j.ID, recorded, s.MaxAttempts)
		return e
	})
}

// CancelVersion must run in the same transaction as local takeover or closure.
// In-flight effects remain visible for reconciliation.
func CancelVersion(ctx context.Context, tx pgx.Tx, version string) error {
	_, e := tx.Exec(ctx, `update work_items set state=case when state='leased' then 'reconciling' else 'cancelled' end,lease_owner=null,lease_until=null,last_error='superseded'
 where dedup_key='ticket:'||$1::text||':'||stage and state in ('pending','leased')`, version)
	return e
}

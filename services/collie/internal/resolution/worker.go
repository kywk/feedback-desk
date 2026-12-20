package resolution

import (
	"context"
	"errors"
	"reflect"

	"collie/internal/cases"
	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/source"
	"collie/internal/ticket"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Dispatch accepts only a trusted deployment scope. An empty operation
// drains one bounded batch. Handler alone owns Claim, Lookup and Confirm.
func Dispatch(ctx context.Context, pool *pgxpool.Pool, scope platform.Scope, h invitation.Handler, operation string) error {
	type job struct{ ID, Actor string }
	var jobs []job
	err := platform.WithScope(ctx, pool, scope, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `select o.event_key,r.actor_ref from outbox_events o
 join operation_receipts r on r.id::text=o.event_key and r.action=o.topic
 where o.topic='case.invite' and o.delivered_at is null and o.available_at<=clock_timestamp()
 and (o.lease_until is null or o.lease_until<=clock_timestamp()) and r.state in ('accepted','reconciling')
 and ($1='' or o.event_key=$1) order by o.available_at,o.id limit 32`, operation)
		if e != nil {
			return e
		}
		jobs, e = pgx.CollectRows(rows, pgx.RowToStructByPos[job])
		return e
	})
	if err != nil {
		return err
	}
	if len(jobs) == 0 && operation != "" {
		return pgx.ErrNoRows
	}
	for _, j := range jobs {
		s := scope
		if s.UserID.Scan(j.Actor) != nil {
			return cases.Denied
		}
		if e := h.Handle(ctx, s, j.ID); e != nil {
			err = errors.Join(err, e)
			// Failed checks never authorize a resend. Delay even pre-Claim
			// failures so a revoked ticket cannot starve the next page.
			retry := platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
				_, e := tx.Exec(ctx, `update outbox_events set available_at=clock_timestamp()+interval '1 minute'
 where topic='case.invite' and event_key=$1 and delivered_at is null and available_at<=clock_timestamp()`, j.ID)
				return e
			})
			err = errors.Join(err, retry)
		}
	}
	return err
}

type observation struct {
	Action                               string
	Scope                                platform.Scope
	Ticket, Version, Reporter, BindingID string
	Binding                              source.Binding
}

func observeBinding(ctx context.Context, tx pgx.Tx, s platform.Scope, ticket string) (observation, error) {
	return observeAction(ctx, tx, s, ticket, "comment")
}

func observeAction(ctx context.Context, tx pgx.Tx, s platform.Scope, ticket, action string) (observation, error) {
	o := observation{Scope: s, Ticket: ticket, Action: action}
	var ext, instance string
	err := tx.QueryRow(ctx, `select t.binding_id::text,t.external_id,t.instance_key,t.reporter_ref,v.id::text
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.id=$1 and t.deleted_at is null for share of t`, ticket).Scan(&o.BindingID, &ext, &instance, &o.Reporter, &o.Version)
	if err != nil {
		return o, err
	}
	o.Binding, err = actor(s).Access(ctx, tx, o.BindingID, ext, action)
	if err != nil || !o.Binding.Staff || o.Binding.Instance != instance {
		return o, cases.Denied
	}
	return o, nil
}

func (o observation) access(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
	if i.Kind != "builtin" {
		if i.TicketID != o.Ticket || s != o.Scope || i.VersionID != o.Version {
			return cases.Access{}
		}
		live, err := observeAction(ctx, tx, s, i.TicketID, o.Action)
		if err != nil || !reflect.DeepEqual(live, o) {
			return cases.Access{}
		}
	}
	return staffAccess(ctx, tx, s, i)
}

func (c Config) refresh(ctx context.Context, pool *pgxpool.Pool, s platform.Scope, u v.Subject) (observation, invitation.Approval, error) {
	var o observation
	var a invitation.Approval
	err := platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
		var err error
		o, err = observeBinding(ctx, tx, s, u.TicketID)
		if err != nil {
			return err
		}
		a, err = approval(ctx, tx, s, u)
		return err
	})
	if err == nil {
		err = c.checkObservation(ctx, o, u)
	}
	return o, a, err
}

func (c Config) checkObservation(ctx context.Context, o observation, u v.Subject) error {
	if o.Binding.Kind != "builtin" {
		if c.Reader == nil {
			return cases.Denied
		}
		reader := c.Reader(o.Scope)
		if reader == nil {
			return cases.Denied
		}
		snap, e := reader.Read(ctx, o.Binding.Reference)
		if e != nil || snap.ReporterRef != o.Reporter || snap.Version != u.SourceRevision || snap.TicketID != o.Binding.ExternalID || !snap.Writable() {
			return cases.Stale
		}
	}
	return nil
}

type observedKey struct{}

// Apply requires a source-verified event. The actor is the engineer whose
// delegated source account will perform the independent read, not the signer.
func (c Config) Apply(ctx context.Context, pool *pgxpool.Pool, s platform.Scope, e ticket.SourceResponse) error {
	if c.Reader == nil || e.Organization != s.OrganizationID.String() || e.Workspace != s.WorkspaceID.String() || s.UserID.Scan(e.Engineer) != nil {
		return cases.Denied
	}
	reader := c.Reader(s)
	if reader == nil {
		return cases.Denied
	}
	var o observation
	check := func(tx pgx.Tx) (observation, error) {
		live, err := observeBinding(ctx, tx, s, e.Ticket)
		if err != nil || live.Binding.Kind == "builtin" || live.BindingID != e.Binding || live.Binding.ExternalID != e.ExternalID || live.Reporter != e.Reporter {
			return live, cases.Denied
		}
		_, err = actor(s).Access(ctx, tx, e.Binding, e.ExternalID, "sync")
		return live, err
	}
	err := platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error { var err error; o, err = check(tx); return err })
	if err != nil {
		return err
	}
	snap, err := reader.Read(ctx, o.Binding.Reference)
	if err != nil {
		return err
	}
	ctx = context.WithValue(ctx, observedKey{}, o)
	return platform.WithScope(ctx, pool, s, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, "select true from workspaces where id=$1 and state='active' for update", s.WorkspaceID).Scan(&ok); err != nil {
			return err
		}
		live, err := check(tx)
		if err != nil || !reflect.DeepEqual(live, o) {
			return cases.Stale
		}
		return ticket.RecordSourceResponse(ctx, tx, s, c.lifecycle(pool), e, o.Binding, snap)
	})
}

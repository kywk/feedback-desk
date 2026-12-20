package resolution

import (
	"context"
	"reflect"

	"collie/internal/cases"
	"collie/internal/invitation"
	"collie/internal/platform"
	"collie/internal/source"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A reporter can answer only their own ticket. Never use this store for
// engineering endpoints or as the verification engine's Sharing provider.
func (c Config) lifecycle(pool *pgxpool.Pool) cases.Lifecycle {
	return cases.Store{DB: pool, Analyze: c.Analyze, Access: func(ctx context.Context, tx pgx.Tx, s platform.Scope, i cases.Input) cases.Access {
		var binding, external, instance string
		if tx.QueryRow(ctx, "select binding_id::text,external_id,instance_key from tickets where id=$1", i.TicketID).Scan(&binding, &external, &instance) != nil {
			return cases.Access{}
		}
		b, err := actor(s).Access(ctx, tx, binding, external, "comment")
		if err != nil || b.Instance != instance {
			return cases.Access{}
		}
		reporter := b.Actor
		if b.Kind == "builtin" {
			reporter = s.UserID.String()
		}
		operate := b.Staff
		if b.Kind != "builtin" {
			o, ok := ctx.Value(observedKey{}).(observation)
			operate = operate && ok && o.Ticket == i.TicketID && o.Scope == s && reflect.DeepEqual(o.Binding, b)
		}
		return cases.Access{Read: b.Staff || reporter == i.Reporter, Operate: operate, Revision: i.VersionID}
	}, Current: func(ctx context.Context, tx pgx.Tx, s platform.Scope, clear v.Clearance) bool {
		var engineer string
		var d struct {
			Clearance  v.Clearance
			Invitation cases.Invitation
		}
		if tx.QueryRow(ctx, `select o.actor_ref,o.result from workflow_events f join operation_receipts o on o.id=f.receipt_id
 where f.run_id=$1 and f.stage='acceptance' and o.action='case.invite' and o.state='recorded' and o.target_ref=$2
 and o.external_ref is not null and f.actor_ref=o.actor_ref order by f.sequence desc limit 1 for share of o`, clear.RunID, clear.TicketID).Scan(&engineer, &d) != nil || !reflect.DeepEqual(clear, d.Clearance) {
			return false
		}
		original := s.UserID.String()
		if s.UserID.Scan(engineer) != nil {
			return false
		}
		// CheckShare verifies app.user_id. Only the actor of the recorded
		// delivery can supply this identity. Restore before any reporter write.
		if _, err := tx.Exec(ctx, "select set_config('app.user_id',$1,true)", engineer); err != nil {
			return false
		}
		o, _ := ctx.Value(observedKey{}).(observation)
		_, gate := compose(pool, c, o.access)
		got, err := gate.Check(ctx, tx, s, clear.Subject, c.current(ctx, tx, clear.Subject))
		a, e := approval(ctx, tx, s, clear.Subject)
		ok := err == nil && e == nil && a.Matches(clear, d.Invitation) && reflect.DeepEqual(got, clear) && approved(ctx, tx, s, clear, d.Invitation)
		_, err = tx.Exec(ctx, "select set_config('app.user_id',$1,true)", original)
		return err == nil && ok
	}}
}

func actor(s platform.Scope) source.Scope {
	return source.Scope{Org: s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), User: s.UserID.String()}
}

// The independent reviewer supplies the full approved content. The receipt
// and the outbox are never used to reconstruct an approval.
func approval(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject) (invitation.Approval, error) {
	var a invitation.Approval
	rows, err := tx.Query(ctx, `select source_ref::jsonb from evidence where ticket_id=$1 and revision=$2 and kind='case.delivery'
 and visibility='internal' and expires_at>clock_timestamp() and digest=$3`, u.TicketID, u.VersionID, pin(s.OrganizationID.String(), s.WorkspaceID.String(), s.UserID.String(), u))
	if err != nil {
		return a, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowTo[invitation.Approval])
}

func (c Config) Handler(pool *pgxpool.Pool) invitation.Handler {
	h := invitation.Handler{DB: pool}
	h.Refresh = func(ctx context.Context, s platform.Scope, u v.Subject) (cases.Store, invitation.Approval, error) {
		o, a, err := c.refresh(ctx, pool, s, u)
		store, _ := compose(pool, c, o.access)
		store.Approved = func(ctx context.Context, tx pgx.Tx, s platform.Scope, b v.Clearance, in cases.Invitation) bool {
			fresh, e := approval(ctx, tx, s, b.Subject)
			return e == nil && fresh.Matches(b, in) && approved(ctx, tx, s, b, in)
		}
		return *store, a, err
	}
	return h
}

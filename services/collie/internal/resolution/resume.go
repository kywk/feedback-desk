package resolution

import (
	"context"

	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func verificationWorker(ctx context.Context, tx pgx.Tx, s platform.Scope) error {
	var ok bool
	if tx.QueryRow(ctx, `select true from users u join organization_members m on m.user_id=u.id
 join workspace_members w on w.member_id=m.id join member_roles r on r.member_id=w.id
 join workspaces ws on ws.id=w.workspace_id join organizations o on o.id=ws.organization_id
 where u.id=$1 and u.kind='service' and u.disabled_at is null and r.role='developer'
 and o.id=$2 and m.organization_id=o.id and ws.id=$3 and o.state='active' and ws.state='active'
 and m.state='active' and w.state='active' for share of u,m,w`, s.UserID, s.OrganizationID, s.WorkspaceID).Scan(&ok) != nil || !ok {
		return v.ErrDenied
	}
	return nil
}

// ResumeVerification accepts only a receipt ID from the trusted worker.
// The original engineer owns all source reads and verification decisions.
func (c Config) ResumeVerification(ctx context.Context, pool *pgxpool.Pool, worker platform.Scope, id string) error {
	key, err := uuid.Parse(id)
	if err != nil || key.String() != id || key == uuid.Nil || c.Whippet == nil || c.QA == nil {
		return v.ErrDenied
	}
	engineer := worker
	var u v.Subject
	err = platform.WithScope(ctx, pool, worker, func(tx pgx.Tx) error {
		if err := verificationWorker(ctx, tx, worker); err != nil {
			return err
		}
		var actor string
		if tx.QueryRow(ctx, `select actor_ref,result from operation_receipts o
 where id=$1 and organization_id=$2 and workspace_id=$3 and action='verification'
 and state in ('accepted','reconciling') and checked_at is not null
 and result->>'Mode'='whippet' and result->>'State'='verifying'
 and result->>'ID'=id::text and result->>'Actor'=actor_ref
 and result->>'TicketID'=target_ref and result->>'VersionID'=expected_revision
 and jsonb_array_length(result->'Runs')>0
 and exists(select from workflow_events e where e.receipt_id=o.id and e.stage='verification'
 and e.actor_ref=o.actor_ref and e.run_id::text=o.result->>'RunID') for share`, id, worker.OrganizationID, worker.WorkspaceID).Scan(&actor, &u) != nil ||
			engineer.UserID.Scan(actor) != nil || engineer.UserID.String() != actor || engineer.UserID == worker.UserID {
			return v.ErrDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	var o observation
	err = platform.WithScope(ctx, pool, engineer, func(tx pgx.Tx) error {
		var err error
		o, err = observeAction(ctx, tx, engineer, u.TicketID, "read")
		if err != nil || o.Version != u.VersionID {
			return v.ErrDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err = c.checkObservation(ctx, o, u); err != nil {
		return err
	}
	_, engine := compose(pool, c, o.access)
	// Recheck service membership inside every locked engine step as well.
	engine.Authorize = func(ctx context.Context, tx pgx.Tx, s platform.Scope, subject v.Subject, targets []v.Target) (v.Access, error) {
		if err := verificationWorker(ctx, tx, worker); err != nil {
			return v.Access{}, err
		}
		return c.authorize(ctx, tx, s, subject, targets)
	}
	receipt, err := engine.Resume(ctx, engineer, u, id)
	if err != nil {
		return err
	}
	if receipt.State != "recorded" {
		return v.ErrBlocked
	}
	return nil
}

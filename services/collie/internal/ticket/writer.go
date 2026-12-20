package ticket

import (
	"context"
	"errors"

	"collie/internal/source"

	"github.com/jackc/pgx/v5"
)

// Writer identifies a single claim. InputID is ticket_versions.id, not an ETag.
type Writer struct {
	TicketID, InputID, JobID, Owner string
	Token, Epoch                    int64
}

// CheckWrite locks local authority in the caller's RLS transaction. Call after
// checking live actor/source permissions, immediately before persisting results.
// Any error (including pgx.ErrNoRows) must abort that transaction.
func (w Writer) CheckWrite(ctx context.Context, tx pgx.Tx) error {
	var scope source.Scope
	err := tx.QueryRow(ctx, `select id::text,scope_id('app.user_id')::text from workspaces
 where id=scope_id('app.workspace_id') and state='active' for share`).Scan(&scope.Workspace, &scope.User)
	if err != nil {
		return err
	}
	var binding, external, instance string
	err = tx.QueryRow(ctx, `select b.id::text,t.external_id,t.instance_key from tickets t
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id
 join workflow_runs r on r.ticket_id=t.id and r.version_id=v.id
 join policies p on p.id=r.policy_id
 join work_items j on j.run_id=r.id and j.dedup_key='ticket:'||v.id||':'||j.stage
 where t.id=$1 and v.id=$2 and j.id=$3 and j.lease_owner=$4 and j.lease_token=$5
 and j.writer_epoch=$6 and b.writer_epoch=j.writer_epoch
 and t.deleted_at is null and t.closed_at is null and t.status not in ('closed','cancelled')
 and t.control='active' and 'read'=any(b.allowed_actions) and b.enabled_at is not null and not(b.filters ? '_deleted')
 and p.enabled and r.state in ('pending','running') and j.state='leased'
 for share of t,b,r,p for update of j`, w.TicketID, w.InputID, w.JobID, w.Owner, w.Token, w.Epoch).Scan(&binding, &external, &instance)
	if err != nil {
		return err
	}
	b, err := scope.Access(ctx, tx, binding, external, "read")
	if errors.Is(err, source.Hidden) || err == nil && b.Instance != instance {
		return pgx.ErrNoRows
	}
	if err != nil {
		return err
	}
	var ok bool
	// Recheck the database clock after any wait for the locks.
	return tx.QueryRow(ctx, "select true from work_items where id=$1 and lease_until>clock_timestamp()", w.JobID).Scan(&ok)
}

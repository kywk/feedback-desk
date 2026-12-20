package ticket

import (
	"context"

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
	var ok bool
	err := tx.QueryRow(ctx, `select true from tickets t
 join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id
 join workflow_runs r on r.ticket_id=t.id and r.version_id=v.id
 join policies p on p.id=r.policy_id
 join work_items j on j.run_id=r.id
 where t.id=$1 and v.id=$2 and j.id=$3 and j.lease_owner=$4 and j.lease_token=$5
 and j.writer_epoch=$6 and b.writer_epoch=j.writer_epoch
 and t.deleted_at is null and t.closed_at is null and t.status not in ('closed','cancelled')
 and t.control='active' and b.enabled_at is not null and not(b.filters ? '_deleted')
 and (b.kind='builtin' or exists(select from connection_grants g join connections c on c.id=g.connection_id
 where g.id=b.grant_id and g.revoked_at is null and c.enabled and c.kind=b.kind and c.instance_key=t.instance_key
 and (c.private_workspace_id is null or c.private_workspace_id=t.workspace_id)
 and 'read'=any(g.actions) and b.allowed_actions <@ g.actions for share of g,c))
 and p.enabled and r.state in ('pending','running') and j.state='leased'
 for share of t,b,r,p for update of j`, w.TicketID, w.InputID, w.JobID, w.Owner, w.Token, w.Epoch).Scan(&ok)
	if err != nil {
		return err
	}
	// Recheck the database clock after any wait for the locks.
	return tx.QueryRow(ctx, "select true from work_items where id=$1 and lease_until>clock_timestamp()", w.JobID).Scan(&ok)
}

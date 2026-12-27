// Package notification queues public ticket events in the caller's transaction.
package notification

import (
	"context"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Re-adding a member reuses the membership IDs. A fresh assignment must
// not silently reactivate an old endpoint subscription.
const GrantSQL = `s.created_at>=w.updated_at AND s.created_at>=o.updated_at
 AND (s.token_id IS NULL OR EXISTS (SELECT FROM api_tokens a WHERE a.id=s.token_id AND a.member_id=w.id
 AND (a.kind='service')=(u.kind='service') AND a.revoked_at IS NULL AND a.expires_at>clock_timestamp()
 AND 'tickets:read'=ANY(a.scopes) FOR SHARE))`

// Use the subscriber's rights, never the event author's rights. A service
// account, like a reporter, can only see its own native reports.
const RecipientsSQL = ` FROM subscriptions s
 JOIN notification_endpoints e ON e.id=s.endpoint_id AND e.member_id=s.member_id
 JOIN workspace_members w ON w.id=s.member_id
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 JOIN workspaces p ON p.id=w.workspace_id JOIN organizations g ON g.id=p.organization_id
 JOIN reports r ON r.id=$1 JOIN source_refs f ON f.report_id=r.id
 JOIN tickets t ON t.id=r.id AND t.source_ref_id=f.id JOIN source_bindings b ON b.id=f.binding_id
 WHERE s.enabled AND e.approved AND e.verified AND r.deleted_at IS NULL AND b.enabled AND b.kind='native'
 AND (SELECT count(*) FROM source_bindings WHERE kind='native')=1
 AND u.disabled_at IS NULL AND w.state='active' AND o.state='active' AND p.state='active' AND g.state='active'
 AND EXISTS (SELECT FROM member_roles m WHERE m.member_id=w.id AND m.role IN ('developer','reviewer','viewer','reporter')
 AND (r.reporter_ref=w.id::text OR (u.kind='human' AND m.role<>'reporter')))
 AND ` + GrantSQL

// Enqueue accepts only public source events. A comment and its associated
// status change share one visible revision and one event per subscription.
func Enqueue(ctx context.Context, tx pgx.Tx, org, ws, tid string, rev int64, kind string) error {
	switch kind {
	case "ticket.created", "ticket.updated", "ticket.reopened", "ticket.closed", "ticket.reminded", "comment.created", "comment.updated", "comment.deleted":
	default:
		return nil
	}
	rows, err := tx.Query(ctx, "SELECT s.id"+RecipientsSQL, tid)
	if err != nil {
		return err
	}
	subscribers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, sid := range subscribers {
		_, err = tx.Exec(ctx, `INSERT INTO notifications(organization_id,workspace_id,id,subscription_id,ticket_id,revision)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(organization_id,workspace_id,subscription_id,ticket_id,revision) DO NOTHING`, org, ws, platform.NewID(), sid, tid, rev)
		if err != nil {
			return err
		}
	}
	return nil
}

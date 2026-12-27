// Package identity verifies live principals in the caller's business transaction.
package identity

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type Session struct {
	ID, UserID, DisplayName, OrganizationID, WorkspaceID string
	PlatformAdmin                                        bool
	Version                                              int64
}

// Authenticate locks both the credential and user until the caller commits.
// The first lookup is limited by RLS to a single digest. Bind its owner before
// the second lookup, which rechecks revocation, expiry and interactive purpose.
func Authenticate(ctx context.Context, tx pgx.Tx, digest string, rotate bool) (Session, error) {
	var s Session
	if _, err := tx.Exec(ctx, `SELECT set_config('app.credential_digest',$1,true),
 set_config('app.user_id','',true),set_config('app.organization_id','',true),
 set_config('app.workspace_id','',true),set_config('app.route_id','',true)`, digest); err != nil {
		return Session{}, err
	}
	if err := tx.QueryRow(ctx, "SELECT user_id FROM credentials WHERE digest=$1 AND kind='session'", digest).Scan(&s.UserID); err != nil {
		return Session{}, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.user_id',$1,true),set_config('app.credential_digest','',true)", s.UserID); err != nil {
		return Session{}, err
	}
	lock := " FOR SHARE OF c,u"
	if rotate {
		lock = " FOR UPDATE OF c FOR SHARE OF u"
	}
	err := tx.QueryRow(ctx, `SELECT c.id,u.display_name,c.row_version,u.platform_admin,
 coalesce(c.organization_id::text,''),coalesce(c.workspace_id::text,'')
 FROM credentials c JOIN users u ON u.id=c.user_id
 WHERE current_user='airedale_app' AND u.kind='human' AND c.digest=$1 AND c.kind='session'
 AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp() AND u.disabled_at IS NULL`+lock, digest).Scan(
		&s.ID, &s.DisplayName, &s.Version, &s.PlatformAdmin, &s.OrganizationID, &s.WorkspaceID)
	if err != nil {
		return Session{}, err
	}
	return s, nil
}

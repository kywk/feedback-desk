package observability

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"strings"

	"collie/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed snapshot.sql
var snapshotSQL string

var unavailable = errors.New("health check unavailable")

func Snapshot(ctx context.Context, pool *pgxpool.Pool, org, workspace, session string) ([]byte, error) {
	if org == "" || workspace == "" || session == "" || strings.ContainsAny(session, ". \r\n\t") {
		return nil, unavailable
	}
	// Authenticate locally. No HTTP transport or external probe.
	req := (&http.Request{Method: http.MethodGet, Header: make(http.Header)}).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer "+session)
	actor, err := identity.Authenticate(req, pool)
	if err != nil || actor.Kind != "session" {
		return nil, unavailable
	}

	var data []byte
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `select set_config('app.organization_id',$1,true),
 set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)`, org, workspace, actor.UserID)
		if err != nil {
			return err
		}
		// Recheck the session and membership in the same statement snapshot as all metrics.
		return tx.QueryRow(ctx, snapshotSQL, org, workspace, actor.UserID, actor.CredentialID).Scan(&data)
	})
	if err != nil {
		return nil, unavailable
	}
	return data, nil
}

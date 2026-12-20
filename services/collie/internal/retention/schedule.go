package retention

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RunScheduled performs one bounded pass for a deployment-pinned workspace.
func RunScheduled(ctx context.Context, pool *pgxpool.Pool, org, ws, user string) error {
	if !valid(org) || !valid(ws) || !valid(user) {
		return problem(400)
	}
	tx, e := pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	s := request{Context: ctx, Tx: tx, org: org, ws: ws, action: "scheduled", trace: id()}
	s.actor.UserID = user
	if e = s.scope(); e != nil {
		return e
	}
	if e = s.authorize(); e != nil {
		return e
	}
	if _, e = s.cleanup(""); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

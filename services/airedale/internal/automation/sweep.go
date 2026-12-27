package automation

import (
	"context"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Sweep is recovery only. Use a bounded page and a transaction per attempt
// so unrelated tickets never hold one another's source locks.
func Sweep(ctx context.Context, db platform.Database, scope platform.Scope) error {
	var after string
	for {
		var ids []string
		err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id::text FROM task_attempts
 WHERE phase IN ('claimed','sent_unknown','running','stopping','committed_unacked')
 AND id::text>$1 ORDER BY id::text LIMIT 100`, after)
			if err != nil {
				return err
			}
			ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil || len(ids) == 0 {
			return err
		}
		for _, id := range ids {
			err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
				return Reconcile(ctx, tx, scope.OrganizationID.String(), scope.WorkspaceID.String(), id)
			})
			if err != nil {
				return err
			}
			after = id
		}
	}
}

package resolutionconfig

import (
	"context"
	"time"

	"collie/internal/platform"
	"collie/internal/resolution"
	auto "collie/internal/resolutionauto"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

// Stop only follows an existing, independently fenced round. It never cancels
// other work on the same version or constructs a replacement task.
func Stop(ctx context.Context, db platform.Beginner, c resolution.Config, s platform.Scope, id string) error {
	adapter, ok := c.Whippet.(*auto.Adapter)
	if !ok {
		return v.ErrDenied
	}
	var round struct {
		v.Subject
		ID, QAIntent string
		Runs         []v.Run
	}
	p, err := fromPolicy(db, c.Sources)
	if err != nil {
		return err
	}
	reclaim := func(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, key string) error {
		if !p.service(ctx, tx, s) {
			return v.ErrDenied
		}
		approved, err := read[bool](p, time.Now(), "stop", s, u, key, round.Runs)
		if err != nil || !approved {
			return v.ErrDenied
		}
		var fenced bool
		if tx.QueryRow(ctx, `select true from workflow_runs f where f.id=$1 and f.ticket_id=$2 and f.version_id=$3
 and f.stopped_at is not null and not exists(select from work_items where run_id=f.id and stage='verification' and state in ('pending','leased','reconciling'))
 for share of f`, u.RunID, u.TicketID, u.VersionID).Scan(&fenced) != nil || !fenced {
			return v.ErrDenied
		}
		return nil
	}
	err = platform.WithScope(ctx, db, s, func(tx pgx.Tx) error {
		if tx.QueryRow(ctx, `select result from operation_receipts where id=$1 and action='verification' and state in ('accepted','reconciling')
 and result->>'Mode'='whippet' and actor_ref<>scope_id('app.user_id')::text for share`, id).Scan(&round) != nil || round.ID != id || len(round.Runs) == 0 {
			return v.ErrDenied
		}
		return reclaim(ctx, tx, s, round.Subject, id)
	})
	if err != nil {
		return err
	}
	if round.QAIntent != "" {
		if round.QAIntent != v.QAKey(round.Subject, round.Runs) {
			return v.ErrStale
		}
		if err = adapter.StopQA(ctx, s, round.Subject, round.Runs); err != nil {
			return err
		}
	}
	engine := v.Engine{DB: db, Whippet: adapter, Reclaim: reclaim}
	receipt, err := engine.Stop(ctx, s, round.Subject, id)
	if err != nil {
		return err
	}
	if receipt.State != "recorded" {
		return v.ErrBlocked
	}
	return nil
}

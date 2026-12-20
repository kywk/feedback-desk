package verification

import (
	"collie/internal/platform"
	"context"
	"github.com/jackc/pgx/v5"
)

// Stop is restricted to the reclamation worker. It can fence a stale round
// even after the original operator lost access. It never adopts late results.
func (e *Engine) Stop(ctx context.Context, s platform.Scope, u Subject, key string) (Receipt, error) {
	v := Receipt{key, u.TicketID, "reconciling"}
	if e.Reclaim == nil || e.Whippet == nil {
		return v, ErrDenied
	}
	var r round
	var claimed []bool
	fence := func(finish bool) error {
		return platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
			if err := e.Reclaim(ctx, tx, s, u, key); err != nil {
				return err
			}
			current, state, err := latest(ctx, tx, snapshot{Subject: u})
			if err != nil {
				return err
			}
			if current.ID != key || current.Subject != u || current.Mode != "whippet" || state != "reconciling" && state != "accepted" {
				return ErrConflict
			}
			if finish {
				if current.Generation != r.Generation || current.State != "cancelling" {
					return ErrConflict
				}
				r.Generation++
				r.State = "inconclusive"
				return save(ctx, tx, r, "recorded")
			}
			r = current
			for _, run := range r.Runs {
				var sent bool
				if err := tx.QueryRow(ctx, `select attempts>0 from outbox_events where event_key=$1 and topic='verification.whippet' and payload=$2 for update`, run.OperationID, run.Test).Scan(&sent); err != nil {
					return err
				}
				claimed = append(claimed, sent)
			}
			r.Generation++
			r.State = "cancelling"
			return save(ctx, tx, r, "reconciling")
		})
	}
	if err := fence(false); err != nil {
		return v, err
	}
	for i, x := range r.Runs {
		if !claimed[i] {
			continue
		}
		found, err := e.Whippet.Lookup(ctx, s, u, x.Test)
		if err != nil || found.Test != x.Test || found.RunRef == "" || x.RunRef != "" && found.RunRef != x.RunRef {
			return v, nil
		}
		switch found.State {
		case "passed", "failed", "cancelled", "error", "inconclusive":
		case "cancelling":
			return v, nil
		default:
			// Claim once. Later recovery uses Lookup alone, including after a lost response.
			var send bool
			err = platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
				if err := e.Reclaim(ctx, tx, s, u, key); err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `update outbox_events set attempts=2 where event_key=$1 and topic='verification.whippet' and payload=$2 and attempts=1`, found.OperationID, found.Test)
				send = tag.RowsAffected() == 1
				return err
			})
			if err != nil || !send {
				return v, err
			}
			stopped, err := e.Whippet.Cancel(ctx, s, u, found)
			if err != nil || stopped.Test != found.Test || stopped.RunRef != found.RunRef || stopped.AttemptRef != found.AttemptRef || stopped.State != "cancelled" {
				return v, nil
			}
			found = stopped
		}
		r.Runs[i] = found
	}
	if err := fence(true); err != nil {
		return v, err
	}
	v.State = "recorded"
	return v, nil
}

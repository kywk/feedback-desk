package resolutionauto

import (
	"context"
	"slices"

	w "collie/internal/integration/whippet"
	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

func (a *Adapter) authorize(ctx context.Context, s platform.Scope, u v.Subject, x v.Run, action w.Action) (w.Session, error) {
	var session w.Session
	err := platform.WithScope(ctx, a.opts.DB, s, func(tx pgx.Tx) error {
		r, err := latest(ctx, tx, u)
		if err != nil {
			return err
		}
		reclaim := r.State == "cancelling"
		if reclaim {
			if action != w.Lookup && action != w.Accept && action != w.Cancel && action != w.ConfirmCancel {
				return v.ErrDenied
			}
		} else if r.State != "verifying" || r.Actor != s.UserID.String() || r.QAIntent != "" || action == w.Cancel || action == w.ConfirmCancel {
			return v.ErrDenied
		}
		i := slices.IndexFunc(r.Runs, func(run v.Run) bool { return run.Test == x.Test })
		if i < 0 || x.DeploymentDigest != r.DeploymentDigest {
			return v.ErrDenied
		}
		saved := r.Runs[i]
		if saved.RunRef != "" && x.RunRef != "" && saved.RunRef != x.RunRef || saved.AttemptRef != "" && x.AttemptRef != "" && saved.AttemptRef != x.AttemptRef {
			return v.ErrDenied
		}
		o, err := a.observe(ctx, tx, s, u, Request{Action: action, Run: x, Reclaim: reclaim})
		if err != nil || !o.matches(x.Test) {
			return v.ErrDenied
		}
		if !reclaim {
			if len(o.Tests) != len(r.Runs) {
				return v.ErrDenied
			}
			for n, run := range r.Runs {
				if !o.matches(run.Test) || o.Tests[n].TestRef != run.TestRef || o.Tests[n].TestVersion != run.TestVersion {
					return v.ErrDenied
				}
			}
		}
		if len(x.ArtifactRefs) > 0 && !slices.ContainsFunc(o.Runs, func(run v.Run) bool { return equalRun(x, run) }) {
			return v.ErrDenied
		}
		// Engine owns attempts. lease_token separately consumes each POST right,
		// including a lost response or concurrent invocation after a restart.
		var attempts, token int
		err = tx.QueryRow(ctx, `select attempts,lease_token from outbox_events where event_key=$1
 and topic='verification.whippet' and payload=$2 for update`, x.OperationID, x.Test).Scan(&attempts, &token)
		if err != nil || attempts < 1 || attempts > 2 || !reclaim && attempts != 1 {
			return v.ErrDenied
		}
		if action == w.Start || action == w.Cancel {
			if action == w.Start && (token != 0 || saved.RunRef != "") || action == w.Cancel && (attempts != 2 || token != 1) {
				return v.ErrDenied
			}
			tag, err := tx.Exec(ctx, `update outbox_events set lease_token=lease_token+1 where event_key=$1 and lease_token=$2`, x.OperationID, token)
			if err != nil || tag.RowsAffected() != 1 {
				return v.ErrDenied
			}
		} else if token < 1 || token > attempts || action == w.ConfirmCancel && token != 2 {
			return v.ErrDenied
		}
		session = o.Session
		return nil
	})
	if err != nil {
		return w.Session{}, w.ErrDenied
	}
	return session, nil
}

func normalize(r v.Run, err error) (v.Run, error) {
	if err != nil {
		return v.Run{}, err
	}
	switch r.State {
	case "queued":
		r.State = "pending"
	case "canceling":
		r.State = "cancelling"
	case "canceled":
		r.State = "cancelled"
	case "plan":
		r.State = "inconclusive"
	case "running", "passed", "failed", "error", "inconclusive":
	default:
		return v.Run{}, w.ErrUnconfirmed
	}
	return r, nil
}
func (a *Adapter) Start(ctx context.Context, s platform.Scope, u v.Subject, t v.Test) (v.Run, error) {
	return normalize(a.client.Start(ctx, s, u, t))
}
func (a *Adapter) Lookup(ctx context.Context, s platform.Scope, u v.Subject, t v.Test) (v.Run, error) {
	return normalize(a.client.Lookup(ctx, s, u, t))
}
func sameAttempt(original v.Run, current v.Run, err error) (v.Run, error) {
	if err == nil && (original.AttemptRef == "" || original.AttemptRef != current.AttemptRef || original.RunRef != current.RunRef || original.Test != current.Test) {
		return v.Run{}, w.ErrUnconfirmed
	}
	return normalize(current, err)
}
func (a *Adapter) Read(ctx context.Context, s platform.Scope, u v.Subject, r v.Run) (v.Run, error) {
	x, err := a.client.Read(ctx, s, u, r)
	return sameAttempt(r, x, err)
}
func (a *Adapter) Cancel(ctx context.Context, s platform.Scope, u v.Subject, r v.Run) (v.Run, error) {
	x, err := a.client.Cancel(ctx, s, u, r)
	return sameAttempt(r, x, err)
}
func (a *Adapter) ConfirmCancel(ctx context.Context, s platform.Scope, u v.Subject, r v.Run) (v.Run, error) {
	x, err := a.client.ConfirmCancel(ctx, s, u, r)
	return sameAttempt(r, x, err)
}

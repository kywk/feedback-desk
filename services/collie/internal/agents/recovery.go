package agents

import (
	"context"
	"errors"
	"slices"
	"time"

	"collie/internal/corgi"
	"collie/internal/queue"
)

type Work struct{ WorkID, Role string }

func (r *Runtime) identity() string {
	return key(r.Scope.WorkspaceID, r.Scope.ProjectID, r.Scope.UserID, r.Scope.LineageID)
}

// Outstanding is a private worker restart inventory, including superseded
// work that C2 no longer leases. Use RecoverWithLease for pending sends.
func (r *Runtime) Outstanding(ctx context.Context) ([]Work, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT work_id,agent_role FROM public.agent_tasks
 WHERE organization_id=$1 AND project_id=$2 AND identity_digest=$3 AND NOT reclaimed
 ORDER BY work_id,agent_role`, r.OrganizationID, r.ProjectID, r.identity())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var work []Work
	for rows.Next() {
		var w Work
		if err = rows.Scan(&w.WorkID, &w.Role); err != nil {
			return nil, err
		}
		work = append(work, w)
	}
	return work, rows.Err()
}

// Pin the first observed attempt. Only an explicit resume opens a new slot.
func (r *Runtime) observe(ctx context.Context, x *record) (corgi.Task, error) {
	t, err := r.Client.Get(ctx, x.ref())
	if err != nil {
		return corgi.Task{}, err
	}
	if x.ResultRef != "" && x.ResultRef != t.ResultRef {
		return corgi.Task{}, corgi.ErrUnreleased
	}
	changed := false
	if t.Status == "succeeded" && !t.PendingReconciliation && t.ResultRef != "" && x.ResultRef == "" {
		x.ResultRef = t.ResultRef
		changed = true
	}
	a := t.Attempt
	if a.ID == "" {
		if x.Attempt.ID != "" || t.Status == "running" || t.Status == "succeeded" || t.Status == "waiting_input" {
			return corgi.Task{}, ErrPending
		}
	} else {
		if a.LeaseVersion <= 0 || slices.Contains(x.Previous, a.ID) || x.Attempt.ID != "" && (a.ID != x.Attempt.ID || a.LeaseVersion != x.Attempt.LeaseVersion) {
			return corgi.Task{}, ErrPending
		}
		if x.Attempt.ID == "" {
			x.Attempt = a
			changed = true
		}
	}
	if changed {
		if err = r.save(ctx, x); err != nil {
			return corgi.Task{}, err
		}
	}
	return t, nil
}

func terminal(t corgi.Task) bool {
	return t.Status == "succeeded" || t.Status == "failed" || t.Status == "cancelled"
}

// Recover observes sent tasks and reconciles obsolete work without a lease.
// Pending dispatch or resume requires RecoverWithLease.
func (r *Runtime) Recover(ctx context.Context, workID, role string) (corgi.Task, error) {
	return r.recover(ctx, workID, role, nil)
}

// RecoverWithLease may replay the persisted request with its original key.
func (r *Runtime) RecoverWithLease(ctx context.Context, l queue.Lease, role string) (corgi.Task, error) {
	if !r.owns(l) {
		return corgi.Task{}, deny(ctx)
	}
	return r.recover(ctx, l.ID, role, &l)
}

func (r *Runtime) recover(ctx context.Context, workID, role string, l *queue.Lease) (corgi.Task, error) {
	x, err := r.work(ctx, workID, role)
	if err != nil {
		return corgi.Task{}, err
	}
	if x.Stopping {
		t, e := r.stop(ctx, &x)
		if e == nil && t.Status == "succeeded" {
			return corgi.Task{}, ErrDenied
		}
		return t, e
	}
	if _, err = r.send(ctx, &x, l, false); err != nil {
		// Lease turnover alone must not cancel the replacement worker's task.
		if errors.Is(err, errLeaseLost) {
			return corgi.Task{}, err
		}
		if errors.Is(err, queue.ErrFenced) || errors.Is(err, ErrDenied) {
			if _, stopErr := r.stop(ctx, &x); stopErr != nil {
				return corgi.Task{}, stopErr
			}
		}
		return corgi.Task{}, err
	}
	t, err := r.observe(ctx, &x)
	if err != nil {
		return corgi.Task{}, err
	}
	if _, err = r.check(ctx, x, x.request().Input, nil); err != nil {
		return corgi.Task{}, err
	}
	if t.PendingReconciliation || t.Status == "cancelling" {
		return t, ErrPending
	}
	if t.Status == "failed" || t.Status == "cancelled" {
		return r.stop(ctx, &x)
	}
	return t, nil
}

func (r *Runtime) Poll(ctx context.Context, workID, role string) (corgi.Task, error) {
	return r.poll(ctx, workID, role, nil)
}

// PollWithLease allows pending requests to be retried during polling.
func (r *Runtime) PollWithLease(ctx context.Context, l queue.Lease, role string) (corgi.Task, error) {
	if !r.owns(l) {
		return corgi.Task{}, deny(ctx)
	}
	return r.poll(ctx, l.ID, role, &l)
}

func (r *Runtime) poll(ctx context.Context, workID, role string, l *queue.Lease) (corgi.Task, error) {
	for n := 0; ; n++ {
		t, err := r.recover(ctx, workID, role, l)
		delay := corgi.RetryDelay(err, n)
		if errors.Is(err, ErrPending) || err == nil && (t.Status == "queued" || t.Status == "running") {
			delay = time.Second << min(n, 5)
		}
		if delay == 0 {
			return t, err
		}
		select {
		case <-ctx.Done():
			return corgi.Task{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}

// Cancel is a privileged worker operation. Persist the fence before contacting
// the Gateway. Neither a cancel response nor an expired lease proves release.
func (r *Runtime) Cancel(ctx context.Context, workID, role string) (corgi.Task, error) {
	x, err := r.work(ctx, workID, role)
	if err != nil {
		return corgi.Task{}, err
	}
	return r.stop(ctx, &x)
}
func (r *Runtime) stop(ctx context.Context, x *record) (corgi.Task, error) {
	if !x.Stopping {
		x.Stopping = true
		if err := r.save(ctx, x); err != nil {
			return corgi.Task{}, err
		}
	}
	// Never create an unknown task after revocation. Keep its slot blocked
	// until the original dispatch can be reconciled externally.
	if x.taskID == "" || x.Conflict {
		return corgi.Task{}, ErrConflict
	}
	t, err := r.observe(ctx, x)
	if err != nil {
		return corgi.Task{}, err
	}
	if !terminal(t) && t.Status != "cancelling" {
		if _, err = r.Client.Cancel(ctx, x.ref()); err != nil {
			return corgi.Task{}, err
		}
		t, err = r.observe(ctx, x)
		if err != nil {
			return corgi.Task{}, err
		}
	}
	if t.PendingReconciliation || !terminal(t) {
		return t, ErrPending
	}
	if !x.reclaimed {
		if r.Reclaimed == nil {
			return t, ErrPending
		}
		if err = r.Reclaimed(ctx, x.Job, t); err != nil {
			return t, err
		}
		x.reclaimed = true
		if err = r.save(ctx, x); err != nil {
			return corgi.Task{}, err
		}
	}
	return t, nil
}

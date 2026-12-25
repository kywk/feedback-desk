package remote

import (
	"context"
	"errors"

	"collie/internal/agent"
	"collie/internal/integration/corgi"
)

// A dispatch-only grant cannot authorize the Get required by Rudy. Hand
// control to the owner's recovery loop, which binds a fresh lookup grant.
type corgiWorker struct {
	agent.Executor
	task agent.Task
}

func (w corgiWorker) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	e, err := w.Executor.Send(ctx, a)
	if (errors.Is(err, corgi.ErrUnknown) || e.Action == "unaccepted") && w.task.State == "dispatched" && a.Handle == w.task.Handle() {
		return agent.Event{Action: "unknown", Attempt: w.task.Attempt, Lease: w.task.Lease}, nil
	}
	return e, err
}

// Cleanup callers expect a verified terminal event. Cancel responses are
// never evidence. Discover missing handles and poll the original task only.
func (w corgiWorker) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	if w.task.State != "cancelling" || h != w.task.Handle() {
		return agent.Event{}, agent.ErrConflict
	}
	if e, err := w.Lookup(ctx, h); err == nil || !errors.Is(err, corgi.ErrUnknown) {
		return e, err
	}
	if _, err := w.Executor.Cancel(ctx, h); err != nil && !errors.Is(err, corgi.ErrUnknown) {
		return agent.Event{}, err
	}
	return w.Lookup(ctx, h)
}

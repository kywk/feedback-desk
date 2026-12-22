package analysisworker

import (
	"collie-contracts/routing"
	"context"
	"encoding/json"
	"reflect"
	"sync/atomic"
	"time"

	"collie/internal/agent"
	"collie/internal/integration/corgi"
	"collie/internal/integration/openai"
	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
)

// Only Process receives a one-shot sender. Reconciliation has no job permit.
type executor struct {
	*Worker
	job  queue.Job
	used atomic.Bool
}

func (x *executor) task(ctx context.Context, h agent.Handle) (agent.Task, error) {
	var id string
	err := x.engine.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "select task_id::text from agent_attempts where id=$1", h.Attempt).Scan(&id)
	})
	if err != nil {
		return agent.Task{}, err
	}
	t, err := x.engine.Agents.Recover(ctx, x.engine.Scope, id)
	if err != nil {
		return agent.Task{}, err
	}
	if t.Handle() != h || !x.route(t).approved(t) {
		return agent.Task{}, agent.ErrDenied
	}
	return t, nil
}

func (x *executor) live(ctx context.Context, t agent.Task, action string) error {
	if action != "send" {
		current, err := x.task(ctx, t.Handle())
		if err != nil {
			return err
		}
		if current.State != t.State || current.Authorization != t.Authorization {
			return agent.ErrDenied
		}
		return nil
	}
	if t.Work != x.job.ID || t.WorkLease != x.job.Token || t.WriterEpoch != x.job.Epoch || !time.Now().Before(t.Until) {
		return agent.ErrDenied
	}
	if err := x.engine.Queue.Validate(ctx, x.job); err != nil {
		return err
	}
	return x.engine.Queue.Within(ctx, func(tx pgx.Tx) error {
		_, err := x.engine.Agents.Auth.Authorize(ctx, tx, x.engine.Scope, t, agent.Event{Action: "heartbeat"})
		return err
	})
}

func (x *executor) bind(ctx context.Context, t agent.Task, send bool) (agent.Executor, error) {
	route, ok := routing.Resolve(t.Route.Source, t.Route.Protocol)
	if !ok {
		return nil, agent.ErrDenied
	}
	switch route.Executor {
	case routing.Managed:
		return openai.New(x.engine.Agents, x.engine.Scope, t, x.route(t), nil, openai.Journal(x.route(t).Journal))
	case routing.Corgi:
		var g *corgi.Gateway
		var err error
		if send {
			g, err = corgi.Open(ctx, x.corgiConfig(t))
		} else {
			g, err = corgi.Restore(x.corgiConfig(t))
		}
		if err != nil {
			return nil, err
		}
		return g.Bind(t, x.live)
	}
	return nil, agent.ErrDenied
}

func (x *executor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	if x.job.ID == "" || !x.used.CompareAndSwap(false, true) {
		return agent.Event{}, agent.ErrDenied
	}
	t, err := x.task(ctx, a.Handle)
	if err != nil {
		return agent.Event{}, err
	}
	// JSONB reorders keys. Preserve the actual assignment supplied by Dispatch.
	var stored, original any
	if t.State != "dispatched" || json.Unmarshal(t.Input, &stored) != nil || json.Unmarshal(a.Input, &original) != nil || !reflect.DeepEqual(stored, original) {
		return agent.Event{}, agent.ErrDenied
	}
	t.Input = a.Input
	if !a.Deadline.Equal(t.Deadline) {
		return agent.Event{}, agent.ErrDenied
	}
	t.Deadline = a.Deadline
	if !reflect.DeepEqual(t.Assignment(), a) {
		return agent.Event{}, agent.ErrDenied
	}
	if err = x.live(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	adapter, err := x.bind(ctx, t, true)
	if err != nil {
		return agent.Event{}, err
	}
	e, err := adapter.Send(ctx, a)
	if e.Action == "failed" && e.Proof != "" {
		return e, nil
	}
	return e, err
}

func (x *executor) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	t, err := x.task(ctx, h)
	if err != nil {
		return agent.Event{}, err
	}
	adapter, err := x.bind(ctx, t, false)
	if err != nil {
		return agent.Event{}, err
	}
	return adapter.Lookup(ctx, h)
}
func (x *executor) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	t, err := x.task(ctx, h)
	if err != nil {
		return agent.Event{}, err
	}
	adapter, err := x.bind(ctx, t, false)
	if err != nil {
		return agent.Event{}, err
	}
	return adapter.Cancel(ctx, h)
}

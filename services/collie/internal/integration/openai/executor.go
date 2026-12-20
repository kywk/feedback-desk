// Package openai binds a single committed managed attempt to its Store.
package openai

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"slices"
	"sync"
	"time"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/platform"
)

type Loader interface {
	// Resolve must pin provider version and enforce egress for the scoped input.
	Resolve(context.Context, platform.Scope, agent.Route) (rt.Config, string, error)
	Knowledge(context.Context, platform.Scope, string) (string, error)
}

// ImageLoader only resolves approved evidence. Never fetch URLs from model text.
type ImageLoader interface {
	Images(context.Context, platform.Scope, []string) ([][]byte, error)
}

type Executor struct {
	store   agent.Store
	scope   platform.Scope
	task    agent.Task
	loader  Loader
	runner  Runner
	journal Journal
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
}

var _ agent.Executor = (*Executor)(nil)

func New(s agent.Store, scope platform.Scope, t agent.Task, l Loader, r Runner, j Journal) (*Executor, error) {
	if t.Route.Source != "managed" || t.Route.Instance != "" || t.Attempt == "" || t.Task == "" || j == "" || s.Auth == nil || s.DB == nil {
		return nil, agent.ErrInvalid
	}
	t.Input = slices.Clone(t.Input)
	t.Required = slices.Clone(t.Required)
	t.Route.Knowledge = slices.Clone(t.Route.Knowledge)
	t.Route.Tools = slices.Clone(t.Route.Tools)
	t.Route.Commands = slices.Clone(t.Route.Commands)
	return &Executor{store: s, scope: scope, task: t, loader: l, runner: r, journal: j}, nil
}
func (x *Executor) event(action string) agent.Event {
	t := x.task
	return agent.Event{Action: action, Attempt: t.Attempt, Lease: t.Lease, External: "managed/" + t.Attempt, Context: t.Task, Tokens: t.Tokens, Cost: t.Cost}
}
func (x *Executor) apply(ctx context.Context, e agent.Event) (agent.Task, error) {
	return x.store.Apply(ctx, x.scope, x.task.Task, e)
}
func (x *Executor) active(ctx context.Context, e agent.Event) error {
	t, err := x.apply(ctx, e)
	if err != nil {
		return err
	}
	if t.State != "running" || !reflect.DeepEqual(t.Route, x.task.Route) || !slices.Equal(t.Required, x.task.Required) {
		return agent.ErrConflict
	}
	if e.Action == "started" {
		var a, b any
		if json.Unmarshal(t.Input, &a) != nil || json.Unmarshal(x.task.Input, &b) != nil || !reflect.DeepEqual(a, b) || t.Currency != x.task.Currency || t.MaxTokens != x.task.MaxTokens || t.MaxCost != x.task.MaxCost || !t.Deadline.Equal(x.task.Deadline) {
			return agent.ErrConflict
		}
	}
	if !time.Now().Before(t.Until) {
		return agent.ErrConflict
	}
	return nil
}

type session struct {
	*Executor
	current agent.Event
}

func (s *session) Before(ctx context.Context) error { return s.active(ctx, s.event("heartbeat")) }
func (s *session) Record(ctx context.Context, b []byte, u rt.Usage) error {
	e := s.current
	if e.Tokens > math.MaxInt64-u.Input-u.Output || e.Cost > math.MaxInt64-u.Cost {
		return rt.ErrUnknown
	}
	e.Action = "usage"
	e.Tokens += u.Input + u.Output
	e.Cost += u.Cost
	e, err := s.journal.save(s.task, e, b, u)
	if err != nil {
		return rt.ErrUnknown
	}
	s.current = e
	return s.active(ctx, e)
}

func (s *session) run(ctx context.Context, a agent.Assignment) (json.RawMessage, error) {
	t := s.task
	c, guide, err := s.loader.Resolve(ctx, s.scope, t.Route)
	if err != nil || c.Model != t.Route.Target || c.Protocol != t.Route.Protocol {
		return nil, rt.ErrConfig
	}
	j := rt.Job{Attempt: a.Attempt, Instruction: guide, Input: a.Input, Required: t.Required, Tools: a.Tools, Tokens: a.RemainingTokens, Cost: a.RemainingCost, Currency: a.Currency}
	if slices.Contains(t.Required, "image") {
		l, ok := s.loader.(ImageLoader)
		var input struct {
			Refs []string `json:"evidence_refs"`
		}
		if !ok || json.Unmarshal(a.Input, &input) != nil || len(input.Refs) == 0 {
			return nil, agent.ErrDenied
		}
		j.Images, err = l.Images(ctx, s.scope, input.Refs)
		if err != nil || len(j.Images) == 0 {
			return nil, agent.ErrDenied
		}
	}
	for _, ref := range t.Route.Knowledge {
		v, err := s.loader.Knowledge(ctx, s.scope, ref)
		if err != nil {
			return nil, agent.ErrDenied
		}
		j.Knowledge = append(j.Knowledge, v)
	}
	return c.Run(ctx, j, s)
}

// Send commits started, usage and tool permits. Apply the returned event once,
// including unknown/failed when err is non-nil, or call Execute.
func (x *Executor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	if x.task.State != "dispatched" || !reflect.DeepEqual(a, x.task.Assignment()) || x.loader == nil || len(a.Tools) > 0 && x.runner == nil {
		return agent.Event{}, agent.ErrDenied
	}
	x.mu.Lock()
	if x.done != nil {
		x.mu.Unlock()
		return agent.Event{}, agent.ErrConflict
	}
	work, cancel := context.WithDeadline(ctx, a.Deadline)
	x.cancel = cancel
	x.done = make(chan struct{})
	x.mu.Unlock()
	defer close(x.done)
	defer cancel()
	start, err := x.journal.save(x.task, x.event("started"), nil, rt.Usage{})
	if err != nil {
		return agent.Event{}, err
	}
	if err = x.active(work, start); err != nil {
		return agent.Event{}, err
	}
	s := &session{x, start}
	work, stop := context.WithCancel(work)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				if s.Before(work) != nil {
					stop()
					return
				}
			}
		}
	}()
	result, runErr := s.run(work, x.task.Assignment())
	stop()
	<-finished
	if errors.Is(runErr, rt.ErrUnknown) {
		return x.event("unknown"), runErr
	}
	e := s.current
	e.Action = "completed"
	if result != nil {
		e.Result, _ = json.Marshal(result)
	}
	if runErr != nil {
		e.Action = "failed"
		e.Result = nil
	}
	e, err = x.journal.finish(x.task, e)
	if err != nil {
		return x.event("unknown"), err
	}
	return e, runErr
}

func (x *Executor) Execute(ctx context.Context) (agent.Task, error) {
	e, err := x.Send(ctx, x.task.Assignment())
	if e.Action == "" {
		return agent.Task{}, err
	}
	commit, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	t, applyErr := x.apply(commit, e)
	return t, errors.Join(err, applyErr)
}

func (x *Executor) check(h agent.Handle) bool {
	e := x.event("")
	return h.Attempt == e.Attempt && (h.External == "" && h.Context == "" || h.External == e.External && h.Context == e.Context)
}
func (x *Executor) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	if !x.check(h) {
		return agent.Event{}, agent.ErrDenied
	}
	if err := ctx.Err(); err != nil {
		return agent.Event{}, err
	}
	e, err := x.journal.readFinal(x.task)
	if err != nil {
		return x.event("unknown"), err
	}
	e.Action = "found_" + e.Action
	return e, nil
}

func (x *Executor) cancelIntent() agent.Event {
	intent := x.event("cancel")
	intent.OperationKey = "cancel/" + intent.Attempt
	return intent
}

// Revocation can block both unknown and found events. Persist only the
// independently authorized stop intent. A later pass must prove release.
func (x *Executor) reconcileEvent(ctx context.Context, e agent.Event) (agent.Task, error) {
	t, err := x.apply(ctx, e)
	if errors.Is(err, agent.ErrDenied) {
		return x.apply(ctx, x.cancelIntent())
	}
	return t, err
}

// Cancel persists intent before interrupting local work. A broken HTTP
// connection alone is never a stop or release acknowledgement.
func (x *Executor) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	if !x.check(h) {
		return agent.Event{}, agent.ErrDenied
	}
	intent := x.cancelIntent()
	t, err := x.apply(ctx, intent)
	if err != nil {
		return agent.Event{}, err
	}
	if t.State != "cancelling" {
		return agent.Event{}, agent.ErrConflict
	}
	x.mu.Lock()
	done := x.done
	if done != nil {
		x.cancel()
	}
	x.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-ctx.Done():
			return agent.Event{}, ctx.Err()
		}
	}
	if t.External == "" {
		// started cannot commit once cancelling is persisted.
		e := x.event("cancelled")
		e.OperationKey = intent.OperationKey
		return x.journal.save(x.task, e, nil, rt.Usage{})
	}
	e, err := x.journal.readFinal(x.task)
	if err != nil {
		return agent.Event{}, err
	}
	e.Action = "cancelled"
	e.OperationKey = intent.OperationKey
	e.Result = nil
	return x.journal.save(x.task, e, nil, rt.Usage{})
}

// Reconcile uses a fresh Store.Recover snapshot. It cannot invoke the model.
func (x *Executor) Reconcile(ctx context.Context) (agent.Task, error) {
	t, err := x.store.Recover(ctx, x.scope, x.task.Task)
	if err != nil {
		return agent.Task{}, err
	}
	if t.Attempt != x.task.Attempt {
		return agent.Task{}, agent.ErrConflict
	}
	switch t.State {
	case "completed", "failed", "cancelled":
		return t, nil
	case "cancelling":
		e, err := x.Cancel(ctx, t.Handle())
		if err != nil {
			return t, err
		}
		return x.apply(ctx, e)
	default:
		t, err = x.reconcileEvent(ctx, x.event("unknown"))
		if err != nil || t.State != "reconciling" {
			return t, err
		}
	}
	e, err := x.Lookup(ctx, t.Handle())
	if err != nil || e.Action == "unknown" {
		return t, err
	}
	return x.reconcileEvent(ctx, e)
}

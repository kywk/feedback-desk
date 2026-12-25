package corgi

import (
	"context"
	"encoding/json"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
)

// Check revalidates worker identity, live scope, lease and operation immediately before I/O.
type Check func(context.Context, agent.Task, string) error
type Executor struct {
	gateway *Gateway
	task    agent.Task
	check   Check
}

var _ agent.Executor = (*Executor)(nil)

func (g *Gateway) Bind(t agent.Task, check Check) (*Executor, error) {
	var in struct {
		Task    string `json:"task_ref"`
		Attempt string `json:"attempt_ref"`
		Version string `json:"schema_version"`
	}
	if check == nil || !g.matches(t) || t.Task == "" || t.Authorization == "" || t.Lease < 1 || !uniqueJSON(t.Input) || json.Unmarshal(t.Input, &in) != nil || in.Task != t.Task || in.Attempt != t.Attempt || in.Version != "1.0" {
		return nil, agent.ErrDenied
	}
	t.Input = slices.Clone(t.Input)
	t.Required = slices.Clone(t.Required)
	return &Executor{g, t, check}, nil
}
func (x *Executor) record() string {
	g, t := x.gateway, x.task
	return id(g.binding(), g.project, t.Route.Provider, t.Route.Target, t.Task, t.Attempt, t.Authorization)
}

func (x *Executor) beforeSend(ctx context.Context, a agent.Assignment) (string, error) {
	t := x.task
	if x.gateway.recovery || t.State != "dispatched" || t.External != "" || t.Context != "" || !reflect.DeepEqual(a, t.Assignment()) || a.RemainingTokens < 0 || a.RemainingCost < 0 || !time.Now().Before(t.Until) || !time.Now().Before(t.Deadline) {
		return "", agent.ErrConflict
	}
	if err := x.check(ctx, t, "send"); err != nil {
		return "", err
	}
	var input struct{ Role string }
	if json.Unmarshal(a.Input, &input) != nil {
		return "", agent.ErrInvalid
	}
	return input.Role, nil
}

func (x *Executor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	switch os.Getenv("COLLIE_CORGI_DISPATCH") {
	case "", "rudy":
		return (&rudyExecutor{x}).Send(ctx, a)
	case "legacy":
	default:
		return agent.Event{}, agent.ErrDenied
	}
	role, err := x.beforeSend(ctx, a)
	if err != nil {
		return agent.Event{}, err
	}
	t := x.task
	g := x.gateway
	path, err := g.Discover(ctx, t.Route.Target, role, t.Required)
	if err != nil {
		return agent.Event{}, err
	}
	payload := sdk.Object{
		"configuration": sdk.Object{"returnImmediately": true},
		"message":       map[string]any{"messageId": t.Attempt, "role": "ROLE_USER", "parts": []any{map[string]any{"data": a.Input}}},
		"metadata":      map[string]any{"operationKey": t.Attempt, "instructionId": a.Instruction, "tools": a.Tools, "deadline": a.Deadline, "remainingTokens": a.RemainingTokens, "remainingCost": a.RemainingCost, "currency": a.Currency},
	}
	client, tr, err := g.client(ctx)
	if err != nil {
		return agent.Event{}, err
	}
	if err = g.publish("send-"+id(t.Attempt), []byte(x.record()+" "+path), false); err != nil {
		return agent.Event{}, err
	}
	if err = x.check(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	if !time.Now().Before(t.Until) || !time.Now().Before(t.Deadline) {
		return agent.Event{}, agent.ErrConflict
	}
	_, err = client.SendMessage(ctx, g.agent(t.Route.Target), payload)
	if err != nil {
		return agent.Event{}, remoteError(err)
	}
	var env map[string]json.RawMessage
	if json.Unmarshal(tr.raw, &env) != nil || env["task"] == nil || env["message"] != nil {
		return agent.Event{}, ErrUnknown
	}
	return x.receive(ctx, env["task"])
}
func (x *Executor) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, false)
}
func (x *Executor) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, true)
}

func (x *Executor) read(ctx context.Context, h agent.Handle, cancel bool) (agent.Event, error) {
	t, g := x.task, x.gateway
	if h != t.Handle() || cancel && t.State != "cancelling" || t.State != "cancelling" && t.State != "running" && t.State != "reconciling" && t.State != "dispatched" {
		return agent.Event{}, agent.ErrConflict
	}
	action := "lookup"
	if cancel {
		action = "cancel"
	}
	if err := x.check(ctx, t, action); err != nil {
		return agent.Event{}, err
	}
	path, err := os.ReadFile(filepath.Join(g.cfg.Dir, "send-"+id(t.Attempt)))
	if err != nil {
		return agent.Event{}, ErrUnknown
	}
	// Read with the writer of this intent, irrespective of today's dispatch
	// setting. Neither route is a fallback for malformed data.
	if json.Valid(path) {
		return (&rudyExecutor{x}).read(ctx, h, cancel)
	}
	record, base, ok := strings.Cut(string(path), " ")
	a := g.agent(t.Route.Target)
	if !ok || record != x.record() || base != a.CardURL {
		return agent.Event{}, agent.ErrDenied
	}
	c, tr, err := g.client(ctx)
	if err != nil {
		return agent.Event{}, err
	}
	var saved agent.Handle
	b, err := os.ReadFile(filepath.Join(g.cfg.Dir, "handle-"+x.record()))
	switch {
	case os.IsNotExist(err) && !cancel && (t.State == "reconciling" || t.State == "cancelling"):
		if h.External != "" {
			saved = h
		} else {
			keys, err := c.FetchJWKS(ctx)
			if err != nil {
				return agent.Event{}, ErrUnknown
			}
			key, err := g.pinned(keys)
			if err != nil {
				return agent.Event{}, ErrUnknown
			}
			tr.card = func(raw []byte) error { _, e := verifyCard(raw, key, a); return e }
			obj, err := c.GetTaskByMessageID(ctx, a, t.Attempt)
			if err != nil || obj == nil {
				return agent.Event{}, ErrUnknown
			}
			saved.Attempt = t.Attempt
			saved.External, _ = obj["id"].(string)
			saved.Context, _ = obj["contextId"].(string)
		}
	case err != nil || json.Unmarshal(b, &saved) != nil:
		return agent.Event{}, ErrUnknown
	}
	if saved.Attempt != t.Attempt || !segment.MatchString(saved.External) || !segment.MatchString(saved.Context) || (h.External != "" || h.Context != "") && saved != h {
		return agent.Event{}, ErrUnknown
	}
	if err = x.check(ctx, t, action); err != nil {
		return agent.Event{}, err
	}
	if cancel {
		if ctx.Err() != nil {
			return agent.Event{}, ctx.Err()
		}
		name := "cancel-" + x.record()
		if err = g.publish(name, b, false); err != nil {
			return agent.Event{}, ErrUnknown
		}
		// The legacy SDK has no delivery status. Only observe whether the
		// transport acquired a connection. Never interrupt a connected call.
		var connected atomic.Bool
		trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
		_, err = c.CancelTask(httptrace.WithClientTrace(ctx, trace), a, saved.External)
		if err != nil && !connected.Load() {
			if removeErr := os.Remove(filepath.Join(g.cfg.Dir, name)); removeErr != nil {
				return agent.Event{}, ErrUnknown
			}
		}
	} else {
		_, err = c.GetTask(ctx, a, saved.External)
	}
	if err != nil {
		return agent.Event{}, ErrUnknown
	}
	if err = x.check(ctx, t, action); err != nil {
		return agent.Event{}, err
	}
	copyX := *x
	copyX.task.External, copyX.task.Context = saved.External, saved.Context
	if !cancel && t.State == "cancelling" {
		// Only GetTask can supply stop evidence. Even a complete CancelTask
		// response must never enter this path.
		return copyX.receiveLookup(ctx, tr.raw)
	}
	return copyX.receive(ctx, tr.raw)
}

func (x *Executor) remember(raw []byte) (remoteTask, error) {
	g, t := x.gateway, x.task
	var task remoteTask
	if decodeTask(raw, &task) != nil || !segment.MatchString(task.ID) || !segment.MatchString(task.ContextID) || t.External != "" && (t.External != task.ID || t.Context != task.ContextID) {
		return remoteTask{}, agent.ErrInvalid
	}
	h, _ := json.Marshal(agent.Handle{Attempt: t.Attempt, External: task.ID, Context: task.ContextID})
	if err := g.publish("handle-"+x.record(), h, true); err != nil {
		return remoteTask{}, err
	}
	return task, nil
}

func (x *Executor) receive(ctx context.Context, raw []byte) (agent.Event, error) {
	g, t := x.gateway, x.task
	task, err := x.remember(raw)
	if err != nil {
		return agent.Event{}, err
	}
	ref := g.proof(t, raw)
	if err := g.publish("proof-"+ref, raw, true); err != nil {
		return agent.Event{}, err
	}
	if t.State == "cancelling" || task.Status.State == "TASK_STATE_CANCELED" || task.Status.State == "TASK_STATE_FAILED" {
		return agent.Event{}, ErrUnknown
	}
	if task.Status.State == "TASK_STATE_COMPLETED" {
		c, _, err := g.client(ctx)
		if err != nil {
			return agent.Event{}, err
		}
		keys, err := c.FetchJWKS(ctx)
		if err != nil {
			return agent.Event{}, remoteError(err)
		}
		key, err := g.pinned(keys)
		if err != nil {
			return agent.Event{}, err
		}
		b, _ := json.Marshal(key)
		if err = g.publish("key-"+ref, b, true); err != nil {
			return agent.Event{}, err
		}
	}
	return x.event(ctx, ref)
}

func (x *Executor) event(ctx context.Context, ref string) (agent.Event, error) {
	g, t := x.gateway, x.task
	r, err := g.Authenticate(ctx, nil, t, ref)
	if err != nil {
		return agent.Event{}, err
	}
	action := r.Status
	if action == "running" {
		switch t.State {
		case "dispatched":
			action = "started"
		case "reconciling":
			action = "found"
		default:
			action = "usage"
		}
	} else if t.State == "reconciling" {
		action = "found_" + action
	}
	return agent.Event{Action: action, Attempt: t.Attempt, Lease: t.Lease, OperationKey: r.OperationKey, External: r.External, Context: r.Context, Tokens: r.Tokens, Cost: r.Cost, Proof: ref, Stop: r.Stop, Release: r.Release, Result: r.Result}, nil
}

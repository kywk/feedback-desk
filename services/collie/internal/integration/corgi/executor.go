package corgi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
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
	if check == nil || !g.matches(t) || t.Task == "" || t.Authorization == "" || t.Lease < 1 || json.Unmarshal(t.Input, &in) != nil || in.Task != t.Task || in.Attempt != t.Attempt || in.Version != "1.0" {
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
func cancelKey(t agent.Task) string { return id("cancel", t.Attempt) }
func (x *Executor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	t := x.task
	if x.gateway.recovery || t.State != "dispatched" || t.External != "" || t.Context != "" || !reflect.DeepEqual(a, t.Assignment()) || a.RemainingTokens < 0 || a.RemainingCost < 0 || !time.Now().Before(t.Until) || !time.Now().Before(t.Deadline) {
		return agent.Event{}, agent.ErrConflict
	}
	if err := x.check(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	var input struct{ Role string }
	if json.Unmarshal(a.Input, &input) != nil {
		return agent.Event{}, agent.ErrInvalid
	}
	g := x.gateway
	path, err := g.Discover(ctx, t.Route.Target, input.Role, t.Required)
	if err != nil {
		return agent.Event{}, err
	}
	payload := map[string]any{
		"message":  map[string]any{"messageId": t.Attempt, "role": "ROLE_USER", "parts": []any{map[string]any{"data": a.Input}}},
		"metadata": map[string]any{"operationKey": t.Attempt, "instructionId": a.Instruction, "tools": a.Tools, "deadline": a.Deadline, "remainingTokens": a.RemainingTokens, "remainingCost": a.RemainingCost, "currency": a.Currency},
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
	return x.exchange(ctx, path+"/v1/message:send", t.Attempt, payload)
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
	record, base, ok := strings.Cut(string(path), " ")
	if !ok || record != x.record() {
		return agent.Event{}, agent.ErrDenied
	}
	var saved agent.Handle
	b, err := os.ReadFile(filepath.Join(g.cfg.Dir, "handle-"+x.record()))
	if os.IsNotExist(err) && !cancel && g.cfg.LookupMessage != nil && (t.State == "reconciling" || t.State == "cancelling") {
		raw, err := g.cfg.LookupMessage(ctx, MessageQuery{
			Organization: g.cfg.Organization, Workspace: g.cfg.Workspace,
			Provider: t.Route.Provider, Version: t.Route.ProviderVersion,
			Project: g.project, Alias: t.Route.Target, MessageID: t.Attempt,
		})
		if err != nil || len(raw) == 0 || len(raw) > responseLimit {
			return agent.Event{}, ErrUnknown
		}
		return x.receive(raw)
	}
	if err != nil || json.Unmarshal(b, &saved) != nil || saved.Attempt != t.Attempt || !segment.MatchString(saved.External) || h.External != "" && h != saved {
		return agent.Event{}, ErrUnknown
	}
	xcopy := *x
	xcopy.task.External, xcopy.task.Context = saved.External, saved.Context
	endpoint := base + "/v1/tasks/" + saved.External
	if cancel {
		return xcopy.exchange(ctx, endpoint+":cancel", cancelKey(t), struct{}{})
	}
	return xcopy.exchange(ctx, endpoint, "", nil)
}

func (x *Executor) exchange(ctx context.Context, path, key string, body any) (agent.Event, error) {
	raw, err := x.gateway.call(ctx, path, key, body, true)
	if err != nil {
		return agent.Event{}, err
	}
	return x.receive(raw)
}

func (x *Executor) receive(raw []byte) (agent.Event, error) {
	g, t := x.gateway, x.task
	ref := g.proof(t, raw)
	if err := g.publish("proof-"+ref, raw, true); err != nil {
		return agent.Event{}, err
	}
	r, err := g.verifyResponse(t, raw)
	if err != nil {
		return agent.Event{}, err
	}
	h, _ := json.Marshal(agent.Handle{Attempt: t.Attempt, External: r.External, Context: r.Context})
	if err = g.publish("handle-"+x.record(), h, true); err != nil {
		return agent.Event{}, err
	}
	// A verified running task supplies the handle needed to stop it, but
	// cannot acknowledge an outstanding cancellation.
	if t.State == "cancelling" && r.Status == "running" {
		return agent.Event{}, ErrUnknown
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

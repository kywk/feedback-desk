package a2a

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"time"

	"collie/internal/agent"
)

type Check func(context.Context, agent.Task, string) error
type Executor struct {
	client *Client
	task   agent.Task
	check  Check
}

var _ agent.Executor = (*Executor)(nil)

func (c *Client) matches(t agent.Task) bool {
	cfg, r := c.cfg, t.Route
	return c.formal() && len(cfg.CardDigest) == 64 && r.Source == cfg.Source && r.Protocol == cfg.Protocol &&
		r.Provider == cfg.Provider && r.ProviderVersion == cfg.Version && r.Target == cfg.Alias && r.Instance == "" &&
		t.Authorization != "" && t.Lease > 0 && segment.MatchString(t.Attempt) && segment.MatchString(t.Task) &&
		(t.External == "") == (t.Context == "") && (t.External == "" || segment.MatchString(t.External))
}

func (c *Client) Bind(t agent.Task, check Check) (*Executor, error) {
	if check == nil || !c.matches(t) || !uniqueJSON(t.Input) || !sameInput(t, t.Input) {
		return nil, agent.ErrDenied
	}
	t.Input = slices.Clone(t.Input)
	t.Required = slices.Clone(t.Required)
	return &Executor{c, t, check}, nil
}
func (c *Client) binding(t agent.Task) string {
	p := c.cfg
	// JSONB may reorder object fields between dispatch and recovery.
	var input map[string]any
	decoder := json.NewDecoder(bytes.NewReader(t.Input))
	decoder.UseNumber()
	if decoder.Decode(&input) != nil {
		return ""
	}
	normalized, _ := json.Marshal(input)
	return id(p.Organization, p.Workspace, p.Provider, strconv.FormatInt(p.Version, 10), p.Endpoint, p.Service, p.Alias, p.CardDigest, digest(p.PublicKey), t.Task, t.Attempt, t.Authorization, digest(normalized))
}

// Install once across workers. Never overwrite conflicting handles or send intents.
func (c *Client) save(name string, b []byte, replay bool) error {
	f, err := os.CreateTemp(c.cfg.Dir, ".pending-")
	if err != nil {
		return ErrUnknown
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return ErrUnknown
	}
	path := filepath.Join(c.cfg.Dir, name)
	if err = os.Link(f.Name(), path); err != nil {
		if os.IsExist(err) {
			if old, e := os.ReadFile(path); replay && e == nil && bytes.Equal(old, b) {
				return nil
			}
			return agent.ErrConflict
		}
		return ErrUnknown
	}
	d, err := os.Open(c.cfg.Dir)
	if err != nil {
		return ErrUnknown
	}
	defer d.Close()
	if d.Sync() != nil {
		return ErrUnknown
	}
	return nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func (x *Executor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	t, c := x.task, x.client
	if t.State != "dispatched" || t.External != "" || !reflect.DeepEqual(t.Assignment(), a) || a.RemainingTokens < 0 || a.RemainingCost < 0 ||
		!time.Now().Before(t.Until) || !time.Now().Before(t.Deadline) {
		return agent.Event{}, agent.ErrConflict
	}
	if err := x.check(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	target, err := c.recheck(ctx)
	if err != nil {
		return agent.Event{}, err
	}
	var input struct{ Role string }
	if json.Unmarshal(t.Input, &input) != nil || !slices.Contains(target.Roles, input.Role) {
		return agent.Event{}, agent.ErrDenied
	}
	for _, cap := range t.Required {
		if !slices.Contains(target.Capabilities, cap) {
			return agent.Event{}, agent.ErrDenied
		}
	}
	a = t.Assignment()
	body := object{"message": object{"messageId": t.Attempt, "role": "ROLE_USER", "parts": []object{{"data": a.Input}}},
		"metadata": object{"binding": c.binding(t), "operationKey": t.Attempt, "instructionId": a.Instruction, "tools": a.Tools, "deadline": a.Deadline, "remainingTokens": a.RemainingTokens, "remainingCost": a.RemainingCost, "currency": a.Currency}}
	if err = x.check(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	ctx, cancel := context.WithDeadline(ctx, minTime(t.Until, t.Deadline))
	defer cancel()
	if err = c.save("send-"+id(t.Attempt), []byte(c.binding(t)), false); err != nil {
		return agent.Event{}, err
	}
	event, err := x.exchange(ctx, "/message:send", t.Attempt, body)
	if err != nil {
		// An invalid or missing reply does not establish non-acceptance.
		return agent.Event{}, ErrUnknown
	}
	return event, nil
}
func (x *Executor) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, false)
}
func (x *Executor) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, true)
}
func cancelKey(t agent.Task) string { return id("cancel", t.Attempt) }
func (x *Executor) read(ctx context.Context, h agent.Handle, cancel bool) (agent.Event, error) {
	t, c := x.task, x.client
	if h != t.Handle() || cancel && t.State != "cancelling" || !slices.Contains([]string{"running", "dispatched", "reconciling", "cancelling"}, t.State) {
		return agent.Event{}, agent.ErrConflict
	}
	op := "lookup"
	if cancel {
		op = "cancel"
	}
	if err := x.check(ctx, t, op); err != nil {
		return agent.Event{}, err
	}
	b, err := os.ReadFile(filepath.Join(c.cfg.Dir, "send-"+id(h.Attempt)))
	if err != nil || string(b) != c.binding(t) {
		return agent.Event{}, agent.ErrDenied
	}
	raw, err := os.ReadFile(filepath.Join(c.cfg.Dir, "handle-"+c.binding(t)))
	if os.IsNotExist(err) && !cancel && h.External == "" {
		return x.exchange(ctx, "/tasks?messageId="+t.Attempt, "", nil)
	}
	var saved agent.Handle
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Attempt != h.Attempt || !segment.MatchString(saved.External) || saved.Context == "" || h.External != "" && saved != h {
		return agent.Event{}, ErrUnknown
	}
	copyX := *x
	copyX.task.External, copyX.task.Context = saved.External, saved.Context
	path := "/tasks/" + saved.External
	if cancel {
		return copyX.exchange(ctx, path+":cancel", cancelKey(t), object{})
	}
	return copyX.exchange(ctx, path, "", nil)
}
func (x *Executor) exchange(ctx context.Context, path, key string, body any) (agent.Event, error) {
	t, c := x.task, x.client
	raw, err := c.call(ctx, c.cfg.Endpoint+path, key, body, true)
	if err != nil {
		return agent.Event{}, err
	}
	ref := id(c.binding(t), digest(raw))
	if err = c.save("proof-"+ref, raw, true); err != nil {
		return agent.Event{}, err
	}
	r, err := c.verify(ctx, nil, t, raw, ref)
	if err != nil {
		return agent.Event{}, err
	}
	b, _ := json.Marshal(agent.Handle{Attempt: t.Attempt, External: r.External, Context: r.Context})
	if err = c.save("handle-"+c.binding(t), b, true); err != nil {
		return agent.Event{}, err
	}
	if t.State == "cancelling" && r.Status != "cancelled" {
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
	return agent.Event{Action: action, Attempt: t.Attempt, Lease: t.Lease, External: r.External, Context: r.Context, OperationKey: r.OperationKey, Proof: ref, Result: r.Result, Tokens: r.Tokens, Cost: r.Cost, Stop: r.Stop, Release: r.Release}, nil
}

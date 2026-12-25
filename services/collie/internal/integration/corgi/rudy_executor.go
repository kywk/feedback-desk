package corgi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"time"

	"collie/internal/agent"
	"github.com/kywk/rudy"
)

type rudyExecutor struct{ *Executor }

var _ agent.Executor = (*rudyExecutor)(nil)

type dispatchIntent struct {
	Binding, InputDigest, OperationKey, Instruction, Currency string
	Tools                                                     []string
	Deadline                                                  time.Time
	RemainingTokens, RemainingCost                            int64
	Record                                                    rudy.TaskRecord
}

// PostgreSQL JSONB may reorder fields between Dispatch and Recover.
// Normalize only the local input fingerprint, never signed output.
func inputDigest(raw []byte) string {
	var value any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&value) != nil {
		return ""
	}
	b, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return digest(b)
}

func (x *Executor) validIntent(b []byte) bool {
	if string(b) == x.record()+" "+x.gateway.agent(x.task.Route.Target).CardURL {
		return true
	}
	var i dispatchIntent
	return uniqueJSON(b) && json.Unmarshal(b, &i) == nil && x.matchesIntent(i)
}
func (x *Executor) matchesIntent(i dispatchIntent) bool {
	return i.Binding == x.record() && i.OperationKey == x.task.Attempt &&
		i.InputDigest != "" && i.InputDigest == inputDigest(x.task.Input) &&
		i.Record == x.initialRecord(x.gateway.target(x.task.Route.Target))
}

func rudyError(err error) error {
	switch {
	case errors.Is(err, rudy.UnknownOutcome):
		return ErrUnknown
	case errors.Is(err, rudy.PermissionDenied), errors.Is(err, rudy.EndpointDenied), errors.Is(err, rudy.AuthenticationFailed), errors.Is(err, rudy.VerificationFailed):
		return agent.ErrDenied
	case errors.Is(err, rudy.InvalidRequest), errors.Is(err, rudy.InvalidConfig), errors.Is(err, rudy.UnsupportedCapability):
		return agent.ErrInvalid
	default:
		return ErrUnknown
	}
}

// Keep each returned record even on failure. The first known ID is immutable.
func (x *rudyExecutor) saveResult(op string, r rudy.Result) error {
	g := x.gateway
	if r.Task != nil {
		rec := *r.Task
		target := rec.Target
		target.AgentID = ""
		expected := x.initialRecord(g.target(x.task.Route.Target))
		if target != expected.Target || rec.SourceID != expected.SourceID || rec.SourceVersion != expected.SourceVersion ||
			rec.MessageID != expected.MessageID || rec.RequestID != expected.RequestID || rec.TaskID != r.TaskID || rec.Status != r.Status {
			return ErrUnknown
		}
		if rec.TaskID != "" {
			if !segment.MatchString(rec.TaskID) || x.task.External != "" && rec.TaskID != x.task.External {
				return ErrUnknown
			}
			if err := g.publish("remote-"+x.record(), []byte(rec.TaskID), true); err != nil {
				return ErrUnknown
			}
		}
	}
	b, err := json.Marshal(outcome{r.Status, r.Task})
	if err != nil {
		return err
	}
	name := "result-" + id(x.record(), op, digest(b))
	if op == "send" {
		name = x.sendResultName()
	}
	if err = g.publish(name, b, true); err != nil {
		return ErrUnknown
	}
	return nil
}

func (x *rudyExecutor) sendResultName() string {
	return "result-" + id(x.record(), "send")
}

func (x *rudyExecutor) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	role, err := x.beforeSend(ctx, a)
	if err != nil {
		return agent.Event{}, err
	}
	g, t := x.gateway, x.task
	until := t.Until
	if t.Deadline.Before(until) {
		until = t.Deadline
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	c, err := g.forAlias(ctx, t.Route.Target)
	if err != nil {
		return agent.Event{}, err
	}
	directory, err := c.Discover(ctx)
	if err != nil {
		return agent.Event{}, rudyError(err)
	}
	listed := false
	for _, entry := range directory.Agents {
		if entry.Alias == t.Route.Target && entry.Status == "available" {
			listed = true
		}
	}
	if directory.ProjectID != g.project || !listed {
		return agent.Event{}, agent.ErrDenied
	}
	v, target, err := g.resolve(ctx, c, t.Route.Target)
	if err != nil {
		return agent.Event{}, err
	}
	if !x.approved(ctx, role, v) {
		return agent.Event{}, agent.ErrDenied
	}
	intent := dispatchIntent{
		Binding: x.record(), InputDigest: inputDigest(t.Input), OperationKey: t.Attempt,
		Instruction: a.Instruction, Tools: a.Tools, Deadline: a.Deadline,
		RemainingTokens: a.RemainingTokens, RemainingCost: a.RemainingCost, Currency: a.Currency,
		Record: x.initialRecord(target),
	}
	b, err := json.Marshal(intent)
	if err != nil {
		return agent.Event{}, err
	}
	if err = g.publish("send-"+id(t.Attempt), b, false); err != nil {
		return agent.Event{}, err
	}
	// Rudy v0.2.0 opens a new HTTP/1 connection for each request, including
	// its internal resolution. Cancel before dialing. Pass the untraced
	// context to the grant check, which may itself use HTTP.
	sendCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	validate := func() {
		if sendCtx.Err() != nil {
			return
		}
		if err := x.check(sendCtx, t, "send"); err != nil {
			stop(err)
			return
		}
		if !time.Now().Before(until) {
			stop(context.DeadlineExceeded)
		}
	}
	validate()
	result := rudy.Result{Status: rudy.StatusNotSent}
	var callErr error
	if sendCtx.Err() == nil {
		traced := httptrace.WithClientTrace(sendCtx, &httptrace.ClientTrace{GetConn: func(string) { validate() }})
		result, callErr = c.Send(traced, rudy.Request{RequestID: t.Task, MessageID: t.Attempt, Input: rudy.Input{JSON: t.Input}})
	}
	if err = x.saveResult("send", result); err != nil {
		return agent.Event{}, err
	}
	switch result.Status {
	case rudy.StatusNotSent, rudy.StatusRejected:
		event, err := x.unaccepted(result.Status)
		if err != nil {
			return agent.Event{}, err
		}
		if cause := context.Cause(sendCtx); cause != nil && result.Status == rudy.StatusNotSent {
			return event, cause
		}
		if callErr == nil {
			return event, agent.ErrDenied
		}
		if e := rudyError(callErr); e != ErrUnknown {
			return event, e
		}
		return event, agent.ErrConflict
	case rudy.StatusAccepted, rudy.StatusCompleted:
		if callErr != nil || result.TaskID == "" {
			return agent.Event{}, ErrUnknown
		}
		// A dispatch-only binding cannot authorize a Get. Its separately
		// authorized reconciliation worker resumes from the saved ID.
		ev, err := x.Lookup(ctx, t.Handle())
		if errors.Is(err, agent.ErrDenied) {
			return agent.Event{}, ErrUnknown
		}
		return ev, err
	default:
		return agent.Event{}, ErrUnknown
	}
}

func (x *rudyExecutor) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, false)
}
func (x *rudyExecutor) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	return x.read(ctx, h, true)
}

func (x *rudyExecutor) read(ctx context.Context, h agent.Handle, cancel bool) (agent.Event, error) {
	t, g := x.task, x.gateway
	if h != t.Handle() || cancel && t.State != "cancelling" || t.State != "cancelling" && t.State != "running" && t.State != "reconciling" && t.State != "dispatched" {
		return agent.Event{}, agent.ErrConflict
	}
	op := "lookup"
	if cancel {
		op = "cancel"
	}
	if err := x.check(ctx, t, op); err != nil {
		return agent.Event{}, err
	}
	b, err := os.ReadFile(filepath.Join(g.cfg.Dir, "send-"+id(t.Attempt)))
	var i dispatchIntent
	if err != nil {
		return agent.Event{}, ErrUnknown
	}
	if string(b) == x.record()+" "+g.agent(t.Route.Target).CardURL {
		// A legacy intent binds the same target, but stores its ID in handle-.
		i.Record = x.initialRecord(g.target(t.Route.Target))
		i.Record.TaskID = h.External
		raw, e := os.ReadFile(filepath.Join(g.cfg.Dir, "handle-"+x.record()))
		if e == nil {
			var old agent.Handle
			if json.Unmarshal(raw, &old) != nil || old.Attempt != t.Attempt || !segment.MatchString(old.External) || !segment.MatchString(old.Context) || h.External != "" && old != h {
				return agent.Event{}, agent.ErrDenied
			}
			i.Record.TaskID = old.External
		} else if !os.IsNotExist(e) {
			return agent.Event{}, ErrUnknown
		}
	} else if !uniqueJSON(b) || json.Unmarshal(b, &i) != nil || !x.matchesIntent(i) {
		return agent.Event{}, ErrUnknown
	}
	// A crash before the result was saved is ambiguous. Only an explicit
	// negative disposition rules out recovery by message ID.
	outcome, err := os.ReadFile(filepath.Join(g.cfg.Dir, x.sendResultName()))
	if err == nil {
		var saved struct{ Status rudy.Status }
		if !uniqueJSON(outcome) || json.Unmarshal(outcome, &saved) != nil || saved.Status == "" {
			return agent.Event{}, ErrUnknown
		}
		if saved.Status == rudy.StatusRejected || saved.Status == rudy.StatusNotSent {
			return x.unaccepted(saved.Status)
		}
	} else if !os.IsNotExist(err) {
		return agent.Event{}, ErrUnknown
	}
	rec := i.Record
	known, err := os.ReadFile(filepath.Join(g.cfg.Dir, "remote-"+x.record()))
	if err == nil {
		if rec.TaskID != "" && rec.TaskID != string(known) {
			return agent.Event{}, agent.ErrDenied
		}
		rec.TaskID = string(known)
		if !segment.MatchString(rec.TaskID) || h.External != "" && h.External != rec.TaskID {
			return agent.Event{}, agent.ErrDenied
		}
	} else if !os.IsNotExist(err) {
		return agent.Event{}, ErrUnknown
	} else if h.External != "" && rec.TaskID != h.External {
		return agent.Event{}, agent.ErrDenied
	}
	c, err := g.forAlias(ctx, t.Route.Target)
	if err != nil {
		return agent.Event{}, err
	}
	if rec.TaskID == "" {
		if cancel || t.State != "reconciling" && t.State != "cancelling" {
			return agent.Event{}, ErrUnknown
		}
		if err = x.check(ctx, t, op); err != nil {
			return agent.Event{}, err
		}
		result, callErr := c.Recover(ctx, rec)
		if err = x.saveResult("recover", result); err != nil || callErr != nil || result.TaskID == "" {
			return agent.Event{}, ErrUnknown
		}
		if result.Status == rudy.StatusCompleted && result.Verification.Receipt.Status != rudy.Verified {
			return agent.Event{}, ErrUnknown
		}
		rec.TaskID = result.TaskID
	}
	rec.Status = rudy.StatusAccepted
	if err = x.check(ctx, t, op); err != nil {
		return agent.Event{}, err
	}
	if cancel {
		saved, err := os.ReadFile(filepath.Join(g.cfg.Dir, "handle-"+x.record()))
		var handle agent.Handle
		if err != nil || json.Unmarshal(saved, &handle) != nil || handle.External != rec.TaskID || handle.Attempt != t.Attempt || !segment.MatchString(handle.Context) || h.External != "" && h != handle {
			return agent.Event{}, ErrUnknown
		}
		if ctx.Err() != nil {
			return agent.Event{}, ctx.Err()
		}
		// Reserve exclusively before I/O. Release only our own reservation
		// when Rudy proves the request never left. A crash or lost response
		// leaves the fence in place: subsequent workers may only query.
		name := "cancel-" + x.record()
		if err = g.publish(name, saved, false); err != nil {
			return agent.Event{}, ErrUnknown
		}
		result, cancelErr := c.Cancel(ctx, rec)
		if cancelErr != nil && !errors.Is(cancelErr, rudy.UnknownOutcome) && result.Task != nil && result.Task.Stop.CancelAccepted == nil {
			if err := os.Remove(filepath.Join(g.cfg.Dir, name)); err != nil {
				return agent.Event{}, ErrUnknown
			}
		}
		if err = x.saveResult("cancel", result); err != nil {
			return agent.Event{}, err
		}
		return agent.Event{}, ErrUnknown
	}
	result, callErr := c.Get(ctx, rec)
	if err = x.saveResult("get", result); err != nil || callErr != nil || result.TaskID != rec.TaskID {
		return agent.Event{}, ErrUnknown
	}
	// Keep the remote record for reconciliation, but never expose a result
	// if the grant or lease changed while the GET was in flight.
	if err = x.check(ctx, t, op); err != nil {
		return agent.Event{}, err
	}
	return x.observeGet(ctx, result)
}

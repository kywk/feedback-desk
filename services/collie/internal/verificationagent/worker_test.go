package verificationagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
)

func TestRound(t *testing.T) {
	q := v.Subject{TicketID: "ticket"}
	var runs []v.Run
	for _, id := range []string{"b", "a"} {
		runs = append(runs, v.Run{Test: v.Test{OperationID: "op" + id, GrantID: "grant", ProjectRef: "project", TestPlanRef: "plan", TestRef: id, TestVersion: "1", DeploymentDigest: "sha256:" + strings.Repeat("a", 64)}, RunRef: "run" + id, AttemptRef: "attempt" + id, State: "passed", ArtifactRefs: []string{"private"}})
	}
	build := func() (json.RawMessage, error) { return input(q, runs, []string{"criterion"}, "task", "2", "3", "4") }
	raw, err := build()
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := v.QAInput(raw)
	if err != nil || !bytes.Equal(canonical, raw) || bytes.Contains(raw, []byte("private")) {
		t.Fatal(string(raw))
	}
	var in struct {
		Refs       []string `json:"run_refs"`
		Deployment string   `json:"deployment_ref"`
	}
	if json.Unmarshal(raw, &in) != nil || !slices.Equal(in.Refs, []string{"runb", "runa"}) || in.Deployment != runs[0].DeploymentDigest {
		t.Fatal(string(raw))
	}
	for _, change := range []func(*v.Run){
		func(r *v.Run) { r.State = "cancelled" },
		func(r *v.Run) { r.AttemptRef = "" },
		func(r *v.Run) { r.RunRef = runs[0].RunRef },
		func(r *v.Run) { r.DeploymentDigest = "sha256:" + strings.Repeat("b", 64) },
		func(r *v.Run) { r.GrantID = "other" },
	} {
		original := runs[1]
		change(&runs[1])
		if _, err = build(); !errors.Is(err, proof.ErrBlocked) {
			t.Fatal(runs)
		}
		runs[1] = original
	}
}

type synthetic struct {
	task    agent.Task
	calls   []string
	release string
}

func (f *synthetic) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	f.calls = append(f.calls, "send:"+a.Attempt)
	return agent.Event{}, context.DeadlineExceeded
}
func (f *synthetic) Lookup(_ context.Context, h agent.Handle) (agent.Event, error) {
	f.calls = append(f.calls, "lookup:"+h.Attempt)
	return event(f.task, "found_completed"), nil
}
func (f *synthetic) Cancel(_ context.Context, h agent.Handle) (agent.Event, error) {
	f.calls = append(f.calls, "stop:"+h.Attempt)
	return event(f.task, "cancelled"), nil
}
func (f *synthetic) Apply(_ context.Context, _ platform.Scope, id string, e agent.Event) (agent.Task, error) {
	if id != f.task.Task || e.Attempt != f.task.Attempt || e.Lease != f.task.Lease {
		return agent.Task{}, agent.ErrConflict
	}
	f.calls = append(f.calls, e.Action)
	switch e.Action {
	case "unknown":
		f.task.State = "reconciling"
	case "found_completed":
		f.task.State = "completed"
	case "cancel":
		f.task.State = "cancelling"
	case "cancelled":
		f.task.State = "cancelled"
		f.task.Stop = "confirmed"
		f.task.Release = f.release
	default:
		return agent.Task{}, agent.ErrInvalid
	}
	return f.task, nil
}
func fixture() *synthetic {
	return &synthetic{task: agent.Task{Request: agent.Request{Task: "task", Deadline: time.Now().Add(time.Minute)}, Route: agent.Route{Source: "managed", Protocol: "responses"}, Attempt: "original", Lease: 3, State: "dispatched"}}
}
func TestUncertainSendOnlyLooksUpOriginal(t *testing.T) {
	f := fixture()
	step := func(fresh bool) error {
		_, err := advance(t.Context(), platform.Scope{}, f, f, f.task, fresh)
		return err
	}
	if !errors.Is(step(true), ErrPending) || step(false) != nil || step(false) != nil || !slices.Equal(f.calls, []string{"send:original", "unknown", "unknown", "lookup:original", "found_completed"}) {
		t.Fatal(f.calls)
	}
	f = fixture()
	f.task.Route = agent.Route{Source: "external", Protocol: "a2a_1.0"}
	if !errors.Is(step(true), ErrPending) || step(false) != nil || !slices.Equal(f.calls, []string{"send:original", "unknown", "unknown", "lookup:original", "found_completed"}) {
		t.Fatal(f.calls)
	}
	f = fixture()
	f.task.Route = agent.Route{Source: "external", Protocol: "bridge", Instance: "paired"}
	if !errors.Is(step(true), ErrPending) || !errors.Is(step(false), ErrPending) || len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
	f.task.State = "cancelling"
	if !errors.Is(step(false), proof.ErrBlocked) || len(f.calls) != 0 {
		t.Fatal(f.calls)
	}
}
func TestStopRequiresRelease(t *testing.T) {
	for _, release := range []string{"", "confirmed"} {
		f := fixture()
		f.release = release
		err := stopTask(t.Context(), platform.Scope{}, f, f, f.task)
		if (err == nil) != (release != "") || !slices.Equal(f.calls, []string{"cancel", "stop:original", "cancelled"}) {
			t.Fatal(f.calls, err)
		}
	}
}

func TestBindAfterTransition(t *testing.T) {
	f := fixture()
	f.task.Route = agent.Route{Source: "external", Protocol: "a2a_1.0"}
	var states []string
	w := Worker{Bind: func(_ context.Context, _ platform.Scope, task agent.Task, send bool) (agent.Executor, error) {
		if send != (task.State == "dispatched") {
			t.Fatal("send permission")
		}
		states = append(states, task.State)
		return f, nil
	}}
	if _, err := w.advance(t.Context(), platform.Scope{}, f, f.task, true); !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
	if _, err := w.advance(t.Context(), platform.Scope{}, f, f.task, false); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(states, []string{"dispatched", "reconciling"}) {
		t.Fatal(states)
	}
}

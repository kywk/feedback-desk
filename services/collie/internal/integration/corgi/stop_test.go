package corgi

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	sdk "github.com/kywk/corgi/sdks/go"
)

func TestStopLookup(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	task := f.task
	x := f.bind(t, task)
	sent, err := x.Send(ctx, task.Assignment())
	must(t, err)
	task.External, task.Context, task.State = sent.External, sent.Context, "cancelling"
	task.Deadline = time.Now().Add(-time.Hour)
	tick := time.Now().UnixMilli() - 5000
	expected := StopExpectation{AttemptID: "outbound", NodeID: "worker", DispatchedAtMs: tick - 1, EffectsRef: "checked-effects", SubtasksRef: "checked-children"}
	response := func(change func(object)) {
		stop := object{"taskId": "job", "attemptId": "outbound", "agentId": "worker", "canceledAtMs": tick, "stoppedAtMs": tick + 1, "releasedAtMs": tick + 2}
		if change != nil {
			change(stop)
		}
		data, err := json.Marshal(object{"id": "job", "contextId": "ctx", "status": object{"state": "TASK_STATE_CANCELED", "timestamp": time.UnixMilli(tick).UTC()}, "metadata": object{sdk.StopURI: stop}})
		must(t, err)
		f.mode.Store("stop:" + string(data))
	}
	response(nil)
	x, err = x.gateway.Bind(task, allow)
	must(t, err)
	if _, err = x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
		t.Fatal("missing independent evidence", err)
	}
	cfg := f.cfg
	cfg.ResolveStop = func(_ context.Context, _ pgx.Tx, s StopScope) (StopExpectation, error) {
		if s != (StopScope{Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Project: "child", Alias: "triage", Task: task.Task, Attempt: task.Attempt, Authorization: "grant", External: "job", Context: "ctx"}) {
			t.Fatal("scope")
		}
		return expected, nil
	}
	g, err := Restore(cfg)
	must(t, err)
	x, err = g.Bind(task, allow)
	must(t, err)
	if e, err := x.Cancel(ctx, task.Handle()); !errors.Is(err, ErrUnknown) || e.Proof != "" {
		t.Fatal("cancel response adopted")
	}
	for name, change := range map[string]func(object){
		"wrong task":      func(s object) { s["taskId"] = "foreign" },
		"local attempt":   func(s object) { s["attemptId"] = task.Attempt },
		"node ID only":    func(s object) { s["nodeId"] = s["agentId"]; delete(s, "agentId") },
		"wrong agent":     func(s object) { s["agentId"] = "other" },
		"exit only":       func(s object) { delete(s, "releasedAtMs") },
		"release only":    func(s object) { delete(s, "stoppedAtMs") },
		"reversed":        func(s object) { s["releasedAtMs"] = tick },
		"future":          func(s object) { s["releasedAtMs"] = tick + 60000 },
		"wrong timestamp": func(s object) { s["canceledAtMs"] = tick + 1 },
		"rounded":         func(s object) { s["releasedAtMs"] = json.Number(strconv.FormatInt(tick+2, 10) + ".000001") },
	} {
		response(change)
		if e, err := x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) || e.Action != "" {
			t.Fatal(name, err)
		}
	}
	response(nil)
	good := expected
	for _, change := range []func(){func() { expected.EffectsRef = "" }, func() { expected.SubtasksRef = "" }, func() { expected.DispatchedAtMs = tick + 1 }} {
		change()
		if _, err = x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
			t.Fatal("incomplete local reconciliation")
		}
		expected = good
	}
	matches, err := filepath.Glob(filepath.Join(cfg.Dir, "get-stop-*"))
	must(t, err)
	if len(matches) != 0 {
		t.Fatal("premature proof")
	}
	e, err := x.Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "cancelled" || e.Stop == "" || e.Release == "" || e.Stop == e.Release || e.OperationKey == task.Attempt || f.sends.Load() != 1 || f.cancels.Load() != 1 {
		t.Fatal("cancel event")
	}
	restored, err := Restore(cfg)
	must(t, err)
	f.mode.Store("denied")
	r, err := restored.Authenticate(ctx, nil, task, e.Proof)
	must(t, err)
	if !r.Reconciled || r.Proof != e.Proof || r.Stop != e.Stop || r.Release != e.Release || r.OperationKey != e.OperationKey {
		t.Fatal("offline receipt")
	}
	expected.EffectsRef = "changed"
	if _, err = restored.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("stale reconciliation")
	}
	expected = good
	other := task
	other.Context = "other"
	if _, err = restored.Authenticate(ctx, nil, other, e.Proof); err == nil {
		t.Fatal("foreign context")
	}
	other = task
	other.Input = json.RawMessage(`{"extra":"changed"}`)
	if _, err = restored.Authenticate(ctx, nil, other, e.Proof); err == nil {
		t.Fatal("intent of another input")
	}
	path := filepath.Join(cfg.Dir, "get-stop-"+e.Proof)
	data, err := os.ReadFile(path)
	must(t, err)
	var record stopRecord
	must(t, json.Unmarshal(data, &record))
	original := filepath.Join(cfg.Dir, "proof-"+record.RawRef)
	raw, err := os.ReadFile(original)
	must(t, err)
	must(t, os.WriteFile(original, append(raw, ' '), 0600))
	if _, err = restored.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("altered GetTask bytes")
	}
	must(t, os.WriteFile(original, raw, 0600))
	must(t, os.WriteFile(path, append(data, ' '), 0600))
	if _, err = restored.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("altered journal")
	}
}

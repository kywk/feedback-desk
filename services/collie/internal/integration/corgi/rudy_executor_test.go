package corgi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
)

func TestRudyDispatch(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	ctx := t.Context()
	snapshot, err := x.gateway.rudyCatalog(ctx)
	must(t, err)
	if len(snapshot.Targets) != 1 || snapshot.Targets[0].Alias != "triage" || !snapshot.Targets[0].Recovery || f.sends.Load() != 0 {
		t.Fatal("discovery")
	}
	f.mode.Store("rudy")
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	if e.Action != "started" || e.External != "job" || e.Context != "ctx" {
		t.Fatal("handle")
	}
	raw, err := os.ReadFile(filepath.Join(f.cfg.Dir, "send-"+id(f.task.Attempt)))
	must(t, err)
	var intent dispatchIntent
	must(t, json.Unmarshal(raw, &intent))
	if intent.Record.Status != rudy.StatusUnknown || intent.Record.Target.ProjectID != "child" || intent.RemainingTokens != 100 || intent.RemainingCost != 100 || intent.Instruction != "inst" || bytes.Contains(raw, []byte("synthetic")) {
		t.Fatal("intent")
	}
	if _, err = x.Send(ctx, f.task.Assignment()); !errors.Is(err, agent.ErrConflict) || f.sends.Load() != 1 {
		t.Fatal("duplicate", err)
	}
}

func TestRudyNoDetailsNoAdoption(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	f.mode.Store("no-context")
	if e, err := x.Send(t.Context(), f.task.Assignment()); !errors.Is(err, ErrUnknown) || e.Proof != "" || f.sends.Load() != 1 {
		t.Fatal("missing context adopted", err)
	}
	b, err := os.ReadFile(filepath.Join(f.cfg.Dir, "remote-"+x.record()))
	must(t, err)
	if string(b) != "job" {
		t.Fatal("lost accepted task")
	}
}

func TestRudyRecovery(t *testing.T) {
	f := setup(t)
	f.mode.Store("lost")
	x := &rudyExecutor{f.bind(t, f.task)}
	ctx := t.Context()
	if _, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	if f.sends.Load() != 1 {
		t.Fatal("send count")
	}
	files, _ := filepath.Glob(filepath.Join(f.cfg.Dir, "result-*"))
	if len(files) != 1 {
		t.Fatal("unknown result was not persisted")
	}
	task := f.task
	task.State = "reconciling"
	g, err := Restore(f.cfg)
	must(t, err)
	bound, err := g.Bind(task, allow)
	must(t, err)
	x = &rudyExecutor{bound}
	cards := f.cards.Load()
	f.mode.Store("unknown")
	if _, err = x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
		t.Fatal("missing treated as unaccepted")
	}
	f.mode.Store("disabled")
	e, err := x.Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "found" || e.External != "job" || f.lookups.Load() != 2 || f.sends.Load() != 1 || cards != f.cards.Load() {
		t.Fatal("recovery resolved or sent again")
	}
	if _, err = x.Lookup(ctx, task.Handle()); err != nil || f.lookups.Load() != 2 || cards != f.cards.Load() {
		t.Fatal("lost saved ID", err)
	}
}

func TestRudyPreflight(t *testing.T) {
	for _, mode := range []string{"pin", "expire", "revoked", "schema", "unsupported", "signature-card", "disabled"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			task := f.task
			if mode == "expire" {
				task.Until = time.Now().Add(500 * time.Millisecond)
			}
			x := &rudyExecutor{f.bind(t, task)}
			f.mode.Store(mode)
			switch mode {
			case "pin":
				// Online JWKS matches the actual signer, but not Collie's configured key.
				other, _, err := ed25519.GenerateKey(nil)
				must(t, err)
				cfg := f.cfg
				cfg.PublicKey = other
				g, err := Open(t.Context(), cfg)
				must(t, err)
				x.Executor, err = g.Bind(task, allow)
				must(t, err)
			case "revoked":
				calls := 0
				x.check = func(context.Context, agent.Task, string) error {
					calls++
					if calls == 2 {
						return agent.ErrDenied
					}
					return nil
				}
			case "schema":
				x.gateway.cfg.Approve = func(context.Context, Target, string, []string) bool { return false }
			}
			_, err := x.Send(t.Context(), task.Assignment())
			if err == nil || f.sends.Load() != 0 {
				t.Fatal("unsafe dispatch", err)
			}
			if mode == "expire" && f.cards.Load() != 2 {
				t.Fatal("deadline did not interrupt the second resolution")
			}
			if mode == "pin" && f.cards.Load() != 1 {
				t.Fatal("pinned verification not reached")
			}
		})
	}
}

func TestRudyEvidence(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	ctx := t.Context()
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	task := f.task
	task.State, task.External, task.Context = "running", e.External, e.Context
	x = &rudyExecutor{f.bind(t, task)}
	for _, mode := range []string{"tamper", "signature", "missing", "legacy", "foreign", "future", "role"} {
		f.mode.Store(mode)
		if event, err := x.Lookup(ctx, task.Handle()); err == nil || event.Proof != "" {
			t.Fatal(mode)
		}
	}
	f.mode.Store("completed")
	e, err = x.Lookup(ctx, task.Handle())
	must(t, err)
	if !bytes.Equal(e.Result, f.result) || e.Action != "completed" {
		t.Fatal("output altered")
	}
	path := filepath.Join(f.cfg.Dir, "proof-"+e.Proof)
	raw, err := os.ReadFile(path)
	must(t, err)
	o, err := readObservation(raw)
	must(t, err)
	if !bytes.Equal(o.Output, f.result) || len(o.Receipt) == 0 {
		t.Fatal("lost signed bytes")
	}
	g, err := Restore(f.cfg)
	must(t, err)
	f.mode.Store("denied")
	if _, err = g.Authenticate(ctx, nil, task, e.Proof); err != nil {
		t.Fatal("offline", err)
	}
	g.cfg.PublicKey = make(ed25519.PublicKey, ed25519.PublicKeySize)
	if _, err = g.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("untrusted receipt")
	}
	g.cfg.PublicKey = f.cfg.PublicKey
	o.Output = append(o.Output, ' ')
	b, err := json.Marshal(o)
	must(t, err)
	changed := append([]byte(evidencePrefix), b...)
	// Also copy the genuine key so failure cannot be explained by a missing key.
	key, err := os.ReadFile(filepath.Join(g.cfg.Dir, "key-"+e.Proof))
	must(t, err)
	must(t, g.publish("key-"+g.proof(task, changed), key, true))
	if _, err = g.verifyResponse(task, changed); err == nil {
		t.Fatal("tampered")
	}
	if f.sends.Load() != 1 {
		t.Fatal("resend")
	}
}

func TestRudyStop(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	tick := time.Now().Add(-time.Second).UnixMilli()
	stamp := time.UnixMilli(tick)
	f.cfg.ResolveStop = func(context.Context, pgx.Tx, StopScope) (StopExpectation, error) {
		return StopExpectation{AttemptID: "remote", NodeID: "worker", DispatchedAtMs: tick - 1, EffectsRef: "effects", SubtasksRef: "children"}, nil
	}
	x := &rudyExecutor{f.bind(t, f.task)}
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	task := f.task
	task.External, task.Context, task.State = e.External, e.Context, "cancelling"
	x = &rudyExecutor{f.bind(t, task)}
	stop := object{"taskId": "job", "attemptId": "remote", "agentId": "worker", "canceledAtMs": tick, "stoppedAtMs": tick + 1, "releasedAtMs": tick + 2}
	reply := func() {
		raw, err := json.Marshal(object{"id": "job", "contextId": "ctx", "status": object{"state": "TASK_STATE_CANCELED", "timestamp": stamp}, "metadata": object{sdk.StopURI: stop}})
		must(t, err)
		f.mode.Store("stop:" + string(raw))
	}
	reply()
	for range 2 {
		if ev, err := x.Cancel(ctx, task.Handle()); !errors.Is(err, ErrUnknown) || ev.Proof != "" {
			t.Fatal("cancel credited")
		}
	}
	if f.cancels.Load() != 1 {
		t.Fatal("cancel repeated")
	}
	for _, k := range []string{"agentId", "releasedAtMs", "attemptId", "canceledAtMs"} {
		old := stop[k]
		stop[k] = "foreign"
		reply()
		if ev, err := x.Lookup(ctx, task.Handle()); err == nil || ev.Proof != "" {
			t.Fatal("bad stop", k)
		}
		stop[k] = old
	}
	stop["releasedAtMs"] = json.Number(fmt.Sprintf("%d.000001", tick+2))
	reply()
	if _, err = x.Lookup(ctx, task.Handle()); err == nil {
		t.Fatal("rounded timestamp")
	}
	stop["releasedAtMs"] = tick + 2
	stamp = stamp.Add(time.Millisecond)
	reply()
	if _, err = x.Lookup(ctx, task.Handle()); err == nil {
		t.Fatal("status timestamp mismatch")
	}
	stamp = stamp.Add(-time.Millisecond)
	reply()
	e, err = x.Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "cancelled" || e.Stop == "" || e.Release == "" {
		t.Fatal("missing proof")
	}
	g, err := Restore(f.cfg)
	must(t, err)
	if _, err = g.Authenticate(ctx, nil, task, e.Proof); err != nil {
		t.Fatal("offline stop", err)
	}
}

func TestRudySendOnlyThenSeparateLookup(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	x.check = func(_ context.Context, _ agent.Task, op string) error {
		if op != "send" {
			return agent.ErrDenied
		}
		return nil
	}
	if e, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) || e.Proof != "" || f.reads.Load() != 0 {
		t.Fatal("read outside grant", err)
	}
	g, err := Restore(f.cfg)
	must(t, err)
	task := f.task
	task.State = "reconciling"
	var fields map[string]json.RawMessage
	must(t, json.Unmarshal(task.Input, &fields))
	task.Input, err = json.Marshal(fields)
	must(t, err)
	bound, err := g.Bind(task, func(_ context.Context, _ agent.Task, op string) error {
		if op != "lookup" {
			return agent.ErrDenied
		}
		return nil
	})
	must(t, err)
	e, err := (&rudyExecutor{bound}).Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "found" || f.reads.Load() != 1 || f.lookups.Load() != 0 || f.sends.Load() != 1 {
		t.Fatal("wrong recovery operation")
	}
}

func TestRudyReceiptKeysUnavailable(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	x := &rudyExecutor{f.bind(t, f.task)}
	_, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	f.mode.Store("keys-unavailable")
	if e, err := x.Lookup(ctx, f.task.Handle()); !errors.Is(err, ErrUnknown) || e.Proof != "" {
		t.Fatal("transient JWKS failure", err)
	}
	f.mode.Store("completed")
	e, err := x.Lookup(ctx, f.task.Handle())
	must(t, err)
	if e.Action != "completed" || f.sends.Load() != 1 {
		t.Fatal("reconciliation")
	}
}

func TestLegacyEvidenceAfterRudyUpgrade(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	old := &rudyExecutor{f.bind(t, f.task)}
	f.mode.Store("completed")
	must(t, old.gateway.publish("send-"+id(f.task.Attempt), []byte(old.record()+" "+old.gateway.agent(f.task.Route.Target).CardURL), false))
	req := httptest.NewRequest("GET", "/edge/v1/projects/child/agents/triage/http/v1/tasks/job", nil)
	req.Header.Set("Authorization", "Bearer synthetic")
	req.Header.Set("A2A-Version", "1.0")
	w := httptest.NewRecorder()
	f.serve(t, w, req)
	original := w.Body.Bytes()
	_, err := old.remember(original)
	must(t, err)
	ref := old.gateway.proof(f.task, original)
	key, err := json.Marshal(sdk.JWK{Kid: "key", Kty: "OKP", Crv: "Ed25519", X: b64.EncodeToString(f.cfg.PublicKey)})
	must(t, err)
	must(t, old.gateway.publish("key-"+ref, key, false))
	must(t, old.gateway.publish("proof-"+ref, original, false))
	path := filepath.Join(f.cfg.Dir, "proof-"+ref)
	g, err := Restore(f.cfg)
	must(t, err)
	f.mode.Store("denied")
	receipt, err := g.Authenticate(ctx, nil, f.task, ref)
	must(t, err)
	after, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(after, original) || !bytes.Equal(receipt.Result, f.result) {
		t.Fatal("legacy proof changed")
	}
}

func TestRudyDefiniteRejection(t *testing.T) {
	f := setup(t)
	f.mode.Store("forbidden")
	x := &rudyExecutor{f.bind(t, f.task)}
	if _, err := x.Send(t.Context(), f.task.Assignment()); err == nil || errors.Is(err, ErrUnknown) {
		t.Fatal("rejection", err)
	}
	task := f.task
	task.State = "reconciling"
	x = &rudyExecutor{f.bind(t, task)}
	if event, err := x.Lookup(t.Context(), task.Handle()); err != nil || event.Action != "unaccepted" || event.Proof == "" || f.lookups.Load() != 0 || f.reads.Load() != 0 || f.sends.Load() != 1 {
		t.Fatal("recovered rejected request", err)
	}
}

func TestRevokeDuringGet(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	sent, err := x.Send(t.Context(), f.task.Assignment())
	must(t, err)
	task := f.task
	task.State, task.External, task.Context = "reconciling", sent.External, sent.Context
	x = &rudyExecutor{f.bind(t, task)}
	before := f.reads.Load()
	x.check = func(_ context.Context, _ agent.Task, op string) error {
		if op != "lookup" || f.reads.Load() > before {
			return agent.ErrDenied
		}
		return nil
	}
	f.mode.Store("completed")
	e, err := x.Lookup(t.Context(), task.Handle())
	if !errors.Is(err, agent.ErrDenied) || e.Proof != "" || e.Result != nil || e.Action != "" || f.reads.Load() != before+1 {
		t.Fatal("result after revocation", err)
	}
}

func TestLegacyIntentUsesSavedID(t *testing.T) {
	f := setup(t)
	task := f.task
	task.State = "reconciling"
	x := &rudyExecutor{f.bind(t, task)}
	g := x.gateway
	must(t, g.publish("send-"+id(task.Attempt), []byte(x.record()+" "+g.agent(task.Route.Target).CardURL), false))
	h := task.Handle()
	h.External, h.Context = "job", "ctx"
	b, err := json.Marshal(h)
	must(t, err)
	must(t, g.publish("handle-"+x.record(), b, false))
	f.mode.Store("disabled")
	e, err := x.Lookup(t.Context(), task.Handle())
	must(t, err)
	if e.Action != "found" || e.External != "job" || e.Context != "ctx" || f.lookups.Load() != 0 || f.cards.Load() != 0 || f.sends.Load() != 0 {
		t.Fatal("wrong recovery")
	}
}

func TestCorgiEnvelope(t *testing.T) {
	for name, body := range map[string]string{
		"case":      `{"id":"job","contextId":"ctx","status":{"state":"TASK_STATE_CANCELED","STATE":"TASK_STATE_WORKING"}}`,
		"duplicate": `{"id":"job","contextId":"ctx","status":{"state":"TASK_STATE_CANCELED","state":"TASK_STATE_WORKING"}}`,
	} {
		for _, candidate := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-candidate-%v", name, candidate), func(t *testing.T) {
				f := setup(t)
				bind := func(task agent.Task) agent.Executor {
					x := f.bind(t, task)
					if candidate {
						t.Setenv("COLLIE_CORGI_DISPATCH", "rudy")
						return x
					}
					t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
					return x
				}
				task := f.task
				e, err := bind(task).Send(t.Context(), task.Assignment())
				must(t, err)
				task.State, task.External, task.Context = "reconciling", e.External, e.Context
				f.mode.Store("stop:" + body)
				if result, err := bind(task).Lookup(t.Context(), task.Handle()); err == nil || result.Proof != "" || result.Action != "" {
					t.Fatal("accepted ambiguous state", err)
				}
			})
		}
	}
}

func TestRudyAmbiguousBusinessOutput(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	e, err := x.Send(t.Context(), f.task.Assignment())
	must(t, err)
	task := f.task
	task.State, task.External, task.Context = "running", e.External, e.Context
	x = &rudyExecutor{f.bind(t, task)}
	f.result = append(json.RawMessage(`{"extra":{"value":0,"VALUE":1},`), f.result[1:]...)
	f.mode.Store("completed")
	if event, err := x.Lookup(t.Context(), task.Handle()); err == nil || event.Proof != "" || event.Result != nil {
		t.Fatal("ambiguous output adopted", err)
	}
}

func TestRudyAmbiguousSendRetainsID(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	f.mode.Store(`stop:{"task":{"id":"job","contextId":"ctx","status":{"state":"TASK_STATE_CANCELED","STATE":"TASK_STATE_WORKING"}}}`)
	if e, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) || e.Proof != "" || e.Action != "" {
		t.Fatal("ambiguous result adopted", err)
	}
	saved, err := os.ReadFile(filepath.Join(f.cfg.Dir, x.sendResultName()))
	must(t, err)
	var rec struct{ Task *rudy.TaskRecord }
	must(t, json.Unmarshal(saved, &rec))
	if rec.Task == nil || rec.Task.TaskID != "job" || rec.Task.MessageID != f.task.Attempt {
		t.Fatal("missing task record")
	}
	task := f.task
	task.State = "reconciling"
	g, err := Restore(f.cfg)
	must(t, err)
	bound, err := g.Bind(task, allow)
	must(t, err)
	f.mode.Store("disabled")
	e, err := (&rudyExecutor{bound}).Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "found" || e.External != "job" || e.Context != "ctx" || f.reads.Load() != 1 || f.lookups.Load() != 0 || f.sends.Load() != 1 {
		t.Fatal("expected one send and direct Get after restart")
	}
}

func TestRudyRecoveryOnlyTrustsUnambiguousID(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	f.mode.Store("lost")
	if _, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	task := f.task
	task.State = "reconciling"
	x = &rudyExecutor{f.bind(t, task)}
	for _, page := range []string{
		`{"tasks":[{"id":"job"}],"TASKS":[{"id":"job"}]}`,
		`{"tasks":[{"id":"other","id":"job"}]}`,
	} {
		f.mode.Store("page:" + page)
		if e, err := x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) || e.Proof != "" || f.reads.Load() != 0 {
			t.Fatal("ambiguous ID adopted", err)
		}
	}
	f.mode.Store(`page:{"tasks":[{"id":"job","contextId":"foreign","status":{"state":"bad","STATE":"bad"}}]}`)
	e, err := x.Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "found" || e.External != "job" || e.Context != "ctx" || f.lookups.Load() != 3 || f.reads.Load() == 0 || f.sends.Load() != 1 {
		t.Fatal("expected Get to determine state and context")
	}
}

func TestRudyGetResponseLimit(t *testing.T) {
	ctx, f := t.Context(), setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	task := f.task
	task.State, task.External, task.Context = "reconciling", e.External, e.Context
	x = &rudyExecutor{f.bind(t, task)}
	const body = `{"id":"job","contextId":"ctx","status":{"state":"TASK_STATE_WORKING"}}`
	padded := body + string(bytes.Repeat([]byte(" "), (4<<20)-len(body)))
	f.mode.Store("stop:" + padded)
	if event, err := x.Lookup(ctx, task.Handle()); err != nil || event.Action != "found" {
		t.Fatal("4 MiB rejected", err)
	}
	f.mode.Store("stop:" + padded + " ")
	if event, err := x.Lookup(ctx, task.Handle()); err == nil || event.Proof != "" || f.sends.Load() != 1 {
		t.Fatal("over limit accepted or resent")
	}
}

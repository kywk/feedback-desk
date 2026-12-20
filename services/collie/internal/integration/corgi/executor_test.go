package corgi

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collie/internal/agent"
)

type object = map[string]any
type fixture struct {
	cfg                   Config
	task                  agent.Task
	result                json.RawMessage
	signer                ed25519.PrivateKey
	mode                  atomic.Value
	sends, cancels, reads atomic.Int32
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func allow(context.Context, agent.Task, string) error { return nil }
func setup(t *testing.T) *fixture {
	f := new(fixture)
	f.mode.Store("")
	pub, key, err := ed25519.GenerateKey(nil)
	must(t, err)
	f.signer = key
	raw, err := os.ReadFile("../../../../../contracts/agents/examples.json")
	must(t, err)
	var samples map[string]struct{ Input, Output json.RawMessage }
	must(t, json.Unmarshal(raw, &samples))
	f.result, err = json.Marshal(samples["pm"].Output)
	must(t, err)
	f.task = agent.Task{Request: agent.Request{Task: "task_ref-pm", Authorization: "grant", Required: []string{"text"}, Input: samples["pm"].Input, Deadline: time.Now().Add(time.Hour), Currency: "TWD", MaxTokens: 100, MaxCost: 100}, Route: agent.Route{Source: "corgi", Protocol: "a2a_1.0", Provider: "provider", ProviderVersion: 1, Target: "triage", Instruction: "inst"}, Attempt: "attempt_ref-pm", State: "dispatched", Lease: 1, Until: time.Now().Add(time.Minute)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f.serve(t, w, r) }))
	t.Cleanup(server.Close)
	f.cfg = Config{Origin: server.URL, Parent: "root", Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Dir: t.TempDir(), PublicKey: pub, Key: func(context.Context) (string, error) { return "synthetic", nil }}
	return f
}
func (f *fixture) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	mode := f.mode.Load().(string)
	if r.Header.Get("Authorization") != "Bearer synthetic" || mode == "denied" {
		w.WriteHeader(403)
		return
	}
	enc := json.NewEncoder(w)
	op := r.Header.Get("Idempotency-Key")
	switch r.Method + " " + r.URL.Path {
	case "POST /v1/projects/root/children":
		var b map[string]string
		external := id("collie", "org", "ws")
		if json.NewDecoder(r.Body).Decode(&b) != nil || b["externalId"] != external || op != id("project", f.cfg.Origin, "root", external) || b["operationKey"] != op {
			t.Error("unstable project key")
		}
		if _, err := os.Stat(filepath.Join(f.cfg.Dir, "create-"+op)); err != nil {
			t.Error("missing intent")
		}
		parent := "root"
		if mode == "parent" {
			parent = "wrong"
		}
		enc.Encode(object{"id": "child", "externalId": external, "parentId": parent, "permissions": []string{"discover", "read", "send", "cancel"}})
		return
	case "GET /v1/projects/child/agents/triage":
		url := f.cfg.Origin + "/agent"
		if mode == "origin" {
			url += "%2f.."
		}
		ext := extension
		if mode == "extension" {
			ext = "other"
		}
		enc.Encode(object{"projectId": "child", "alias": "triage", "available": mode != "disabled", "a2aHttpUrl": url, "agentCard": object{"name": "triage", "version": "1", "roles": []string{"pm"}, "capabilitiesList": []string{"text"}, "inputSchema": "contracts/agents/input.schema.json", "resultSchema": "contracts/agents/result.schema.json", "capabilities": object{"extensions": []object{{"uri": ext}}}, "supportedInterfaces": []object{{"url": url, "protocolBinding": "HTTP+JSON", "protocolVersion": "1.0"}}}})
		return
	}
	if r.Header.Get("A2A-Version") != "1.0" || r.Header.Get("A2A-Extensions") != extension || r.Header.Get("Content-Type") != "application/a2a+json" {
		t.Error("headers")
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /agent/v1/message:send":
		f.sends.Add(1)
		var b struct {
			Message struct {
				MessageID, Role string
				Parts           []map[string]json.RawMessage
			}
		}
		expected, _ := json.Marshal(f.task.Input)
		if json.NewDecoder(r.Body).Decode(&b) != nil || op != f.task.Attempt || b.Message.MessageID != op || b.Message.Role != "ROLE_USER" || len(b.Message.Parts) != 1 || len(b.Message.Parts[0]) != 1 || string(b.Message.Parts[0]["data"]) != string(expected) {
			t.Error("message")
		}
		if mode == "lost" {
			w.WriteHeader(503)
			return
		}
	case "POST /agent/v1/tasks/job:cancel":
		f.cancels.Add(1)
		if op != cancelKey(f.task) {
			t.Error("cancel key")
		}
	case "GET /agent/v1/tasks/job":
		f.reads.Add(1)
	default:
		t.Error("unexpected request")
		w.WriteHeader(404)
		return
	}
	task := f.response(mode)
	if r.Method == "GET" {
		enc.Encode(task)
	} else {
		enc.Encode(object{"task": task})
	}
}

func (f *fixture) response(mode string) object {
	n := int64(2)
	c := claims{ProjectID: "child", Alias: "triage", AttemptID: f.task.Attempt, OperationKey: f.task.Attempt, TaskID: "job", ContextID: "ctx", State: "TASK_STATE_WORKING", Currency: "TWD", Tokens: &n, Cost: &n, ExpiresAt: time.Now().Add(time.Minute)}
	task := object{"id": "job", "contextId": "ctx"}
	switch mode {
	case "expired":
		c.ExpiresAt = time.Now().Add(-time.Second)
	case "foreign":
		c.AttemptID = "other"
	case "completed", "tamper", "role":
		c.State = "TASK_STATE_COMPLETED"
		result := f.result
		if mode == "role" {
			result = json.RawMessage(strings.Replace(string(result), `"pm"`, `"rd"`, 1))
		}
		c.ResultSHA256 = digest(result)
		if mode == "tamper" {
			c.ResultSHA256 = digest(append([]byte(" "), result...))
		}
		task["artifacts"] = []object{{"parts": []object{{"data": result}}}}
	case "cancelled", "partial", "failed":
		c.State = "TASK_STATE_CANCELED"
		c.OperationKey = cancelKey(f.task)
		c.StopRef = "stop"
		c.ReleaseRef = "release"
		if mode == "partial" {
			c.ReleaseRef = ""
		}
		if mode == "failed" {
			c.State = "TASK_STATE_FAILED"
			c.OperationKey = f.task.Attempt
		}
	}
	payload, _ := json.Marshal(c)
	sig := ed25519.Sign(f.signer, payload)
	if mode == "signature" {
		sig[0] ^= 1
	}
	task["status"] = object{"state": c.State}
	task["metadata"] = object{"receipt": object{"payload": payload, "signature": sig}}
	return task
}

func (f *fixture) bind(t *testing.T, task agent.Task) *Executor {
	g, err := Open(t.Context(), f.cfg)
	must(t, err)
	x, err := g.Bind(task, allow)
	must(t, err)
	return x
}
func TestAuthorization(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	for _, mode := range []string{"parent", "denied"} {
		f.mode.Store(mode)
		if _, err := Open(ctx, f.cfg); !errors.Is(err, agent.ErrDenied) {
			t.Fatal(mode, err)
		}
	}
	f.mode.Store("")
	x := f.bind(t, f.task)
	for _, mode := range []string{"disabled", "extension", "origin"} {
		f.mode.Store(mode)
		if _, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, agent.ErrDenied) {
			t.Fatal(mode, err)
		}
	}
	f.mode.Store("")
	stale := f.task
	stale.Until = time.Now()
	if _, err := f.bind(t, stale).Send(ctx, stale.Assignment()); err == nil {
		t.Fatal("expired lease")
	}
	x.check = func(context.Context, agent.Task, string) error { return agent.ErrDenied }
	if _, err := x.Send(ctx, f.task.Assignment()); err == nil || f.sends.Load() != 0 {
		t.Fatal("unauthorized send")
	}
}
func TestUnknown(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	f.mode.Store("lost")
	if _, err := f.bind(t, f.task).Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	x := f.bind(t, f.task)
	if _, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := x.Lookup(ctx, f.task.Handle()); !errors.Is(err, ErrUnknown) || f.sends.Load() != 1 {
		t.Fatal("replayed")
	}
}

func TestUnknownMessageRecovery(t *testing.T) {
	for _, state := range []string{"reconciling", "cancelling"} {
		t.Run(state, func(t *testing.T) {
			ctx, f := t.Context(), setup(t)
			f.mode.Store("lost")
			if _, err := f.bind(t, f.task).Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) {
				t.Fatal(err)
			}
			task := f.task
			task.State = state
			g, err := Restore(f.cfg)
			must(t, err)
			unconfigured, err := g.Bind(task, allow)
			must(t, err)
			if _, err := unconfigured.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
				t.Fatal("expected unresolved message", err)
			}
			cfg := f.cfg
			mode := ""
			cfg.LookupMessage = func(_ context.Context, q MessageQuery) ([]byte, error) {
				if q != (MessageQuery{"org", "ws", "provider", 1, "child", "triage", task.Attempt}) {
					t.Fatal("wrong message scope")
				}
				if mode == "" {
					return nil, nil
				}
				return json.Marshal(f.response(mode))
			}
			restore := func() *Executor {
				g, err := Restore(cfg)
				must(t, err)
				x, err := g.Bind(task, allow)
				must(t, err)
				return x
			}
			x := restore()
			h := task.Handle()
			for _, invalid := range []string{"", "signature", "foreign", "expired"} {
				mode = invalid
				if _, err := x.Lookup(ctx, h); err == nil {
					t.Fatal("accepted invalid lookup", invalid)
				}
			}
			mode = "running"
			event, err := x.Lookup(ctx, h)
			cfg.LookupMessage = nil
			restarted := restore()
			if state == "cancelling" {
				if !errors.Is(err, ErrUnknown) {
					t.Fatal("running acknowledged cancellation", err)
				}
				f.mode.Store("cancelled")
				event, err = restarted.Cancel(ctx, h)
				must(t, err)
				if event.Action != "cancelled" || f.cancels.Load() != 1 {
					t.Fatal("missing cancel")
				}
			} else {
				must(t, err)
				if event.Action != "found" || event.External != "job" || event.Context != "ctx" {
					t.Fatal("missing handle")
				}
				f.mode.Store("completed")
				event, err = restarted.Lookup(ctx, h)
				must(t, err)
				if event.Action != "found_completed" || f.reads.Load() != 1 {
					t.Fatal("missing completion")
				}
			}
			_, err = restarted.gateway.Authenticate(ctx, nil, task, event.Proof)
			must(t, err)
			if f.sends.Load() != 1 {
				t.Fatal("replayed send")
			}
		})
	}
}

func TestReceipts(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	x := f.bind(t, f.task)
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	if e.Action != "started" || e.External != "job" || e.Context != "ctx" {
		t.Fatal(e.Action)
	}
	task := f.task
	task.State = "reconciling"
	task.External = e.External
	task.Context = e.Context
	x = f.bind(t, task)
	other := f.cfg
	other.Key = func(context.Context) (string, error) { return "different-principal", nil }
	restored, err := Restore(other)
	must(t, err)
	stranger, err := restored.Bind(task, allow)
	must(t, err)
	if _, err = stranger.Lookup(ctx, task.Handle()); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("other principal", err)
	}
	for _, mode := range []string{"foreign", "expired", "signature", "tamper", "role", "denied"} {
		f.mode.Store(mode)
		if _, err = x.Lookup(ctx, task.Handle()); err == nil {
			t.Fatal(mode)
		}
	}
	f.mode.Store("completed")
	expired := task
	expired.Deadline = time.Now()
	if _, err = f.bind(t, expired).Lookup(ctx, expired.Handle()); !errors.Is(err, agent.ErrConflict) {
		t.Fatal("expired result", err)
	}
	e, err = x.Lookup(ctx, task.Handle())
	must(t, err)
	r, err := x.gateway.Authenticate(ctx, nil, task, e.Proof)
	must(t, err)
	if e.Action != "found_completed" || string(r.Result) != string(f.result) || r.Tokens != 2 {
		t.Fatal("receipt")
	}
	must(t, os.WriteFile(filepath.Join(f.cfg.Dir, "proof-"+e.Proof), []byte("{}"), 0600))
	if _, err = x.gateway.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("modified evidence")
	}
	f.mode.Store("failed")
	e, err = x.Lookup(ctx, task.Handle())
	must(t, err)
	if e.Action != "found_failed" || e.Release != "release" {
		t.Fatal(e.Action)
	}
}

func TestRestart(t *testing.T) {
	if phase := os.Getenv("T16_CHILD"); phase != "" {
		var task agent.Task
		must(t, json.Unmarshal([]byte(os.Getenv("T16_TASK")), &task))
		pub, err := base64.StdEncoding.DecodeString(os.Getenv("T16_PUBLIC"))
		must(t, err)
		origin := os.Getenv("T16_LOOPBACK")
		if !strings.HasPrefix(origin, "http://127.0.0.1:") {
			t.Fatal("loopback only")
		}
		f := fixture{cfg: Config{Origin: origin, Parent: "root", Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Dir: os.Getenv("T16_DIR"), PublicKey: pub, Key: func(context.Context) (string, error) { return "synthetic", nil }}}
		g, err := Restore(f.cfg)
		must(t, err)
		x, err := g.Bind(task, allow)
		must(t, err)
		e, err := x.Lookup(t.Context(), task.Handle())
		must(t, err)
		if e.Action != phase || e.External != "job" || phase == "cancelled" && (e.Stop != "stop" || e.Release != "release" || e.OperationKey != cancelKey(task)) {
			t.Fatal(e.Action)
		}
		return
	}
	f := setup(t)
	ctx := t.Context()
	x := f.bind(t, f.task)
	e, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	task := f.task
	task.State = "reconciling"
	restart := func(phase string) {
		raw, err := json.Marshal(task)
		must(t, err)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRestart$")
		cmd.Env = []string{"T16_CHILD=" + phase, "T16_TASK=" + string(raw), "T16_PUBLIC=" + base64.StdEncoding.EncodeToString(f.cfg.PublicKey), "T16_DIR=" + f.cfg.Dir, "T16_LOOPBACK=" + f.cfg.Origin}
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
	}
	restart("found")
	task.External = e.External
	task.Context = e.Context
	task.State = "cancelling"
	task.Deadline = time.Now().Add(-time.Second)
	x = f.bind(t, task)
	f.mode.Store("partial")
	if _, err = x.Cancel(ctx, task.Handle()); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	f.mode.Store("completed")
	if _, err = x.Lookup(ctx, task.Handle()); !errors.Is(err, agent.ErrConflict) {
		t.Fatal(err)
	}
	f.mode.Store("cancelled")
	restart("cancelled")
	if f.sends.Load() != 1 || f.cancels.Load() != 1 || f.reads.Load() != 3 {
		t.Fatal("unexpected remote calls")
	}
}

func TestRecoveryIsolation(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	x := f.bind(t, f.task)
	_, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	other := f.cfg
	other.Workspace = "other"
	if _, err = Restore(other); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("workspace")
	}
	other = f.cfg
	other.Version++
	if _, err = Restore(other); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("version")
	}
	g, err := Restore(f.cfg)
	must(t, err)
	x, err = g.Bind(f.task, allow)
	must(t, err)
	if _, err = x.Send(ctx, f.task.Assignment()); err == nil {
		t.Fatal("recovery sent message")
	}
	h := f.task.Handle()
	h.External = "other"
	if _, err = x.Lookup(ctx, h); err == nil || f.reads.Load() != 0 {
		t.Fatal("foreign handle")
	}
	task := f.task
	task.State = "cancelling"
	x, err = g.Bind(task, allow)
	must(t, err)
	if _, err = x.Cancel(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
		t.Fatal("pending cancellation", err)
	}
	f.mode.Store("cancelled")
	e, err := x.Cancel(ctx, task.Handle())
	must(t, err)
	if e.Action != "cancelled" || f.cancels.Load() != 2 || f.sends.Load() != 1 {
		t.Fatal("cancel retry")
	}
}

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
	sdk "github.com/kywk/corgi/sdks/go"
)

type object = map[string]any
type fixture struct {
	cfg                                    Config
	task                                   agent.Task
	result                                 json.RawMessage
	signer                                 ed25519.PrivateKey
	mode                                   atomic.Value
	creates, cached, sends, cancels, reads atomic.Int32
	preflight, cards, lookups              atomic.Int32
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
	f.result = json.RawMessage(strings.Replace(string(f.result), "需", `\u9700`, 1))
	f.cfg = Config{Origin: server.URL + "/edge/v1", Approve: func(_ context.Context, v Target, role string, req []string) bool {
		return role == "pm" && string(v.BusinessContractSchema) == `{"type":"object"}` && len(req) == 1 && req[0] == v.Capabilities[0]
	}, Parent: "root", Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Dir: t.TempDir(), PublicKey: pub, Key: func(context.Context) (string, error) { return "synthetic", nil }}
	return f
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
	for _, mode := range []string{"disabled", "extension", "origin", "signature-card", "wrong-key", "removed", "wrong-interface", "wrong-project"} {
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
func TestLegacyPausedTargetCanBeRediscovered(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
	ctx, f := t.Context(), setup(t)
	x := f.bind(t, f.task)
	f.mode.Store("disabled")
	snapshot, err := x.gateway.Catalog(ctx)
	must(t, err)
	if len(snapshot.Targets) != 1 || snapshot.Targets[0].Alias != f.task.Route.Target || snapshot.Targets[0].Status != "paused" {
		t.Fatal("paused target disappeared from the catalog")
	}
	if _, err := x.Send(ctx, f.task.Assignment()); !errors.Is(err, agent.ErrDenied) || f.sends.Load() != 0 {
		t.Fatal("paused target accepted a dispatch")
	}
	// A cached list must not hide a change in the individual agent's status.
	f.mode.Store("")
	event, err := x.Send(ctx, f.task.Assignment())
	must(t, err)
	if event.Action != "started" || f.cached.Load() == 0 || f.sends.Load() != 1 {
		t.Fatal("available target was not rediscovered")
	}
}

func TestLegacyBudgetRejectionDoesNotResend(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
	ctx, f := t.Context(), setup(t)
	f.mode.Store("rejected")
	if _, err := f.bind(t, f.task).Send(ctx, f.task.Assignment()); !errors.Is(err, ErrUnknown) {
		t.Fatal("an internal error cannot identify the reason for rejection", err)
	}
	task := f.task
	task.State = "reconciling"
	g, err := Restore(f.cfg)
	must(t, err)
	x, err := g.Bind(task, allow)
	must(t, err)
	if event, err := x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) || event.Action != "" || f.reads.Load() != 1 {
		t.Fatal("rejected task must stay pending reconciliation", err)
	}
	if _, err := f.bind(t, f.task).Send(ctx, f.task.Assignment()); !errors.Is(err, agent.ErrConflict) || f.sends.Load() != 1 {
		t.Fatal("replayed rejected message after restart", err)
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

func TestLegacyUnknownMessageRecovery(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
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
			recovering, err := g.Bind(task, allow)
			must(t, err)
			for _, mode := range []string{"unsupported", "unknown", "denied", "signature-card", "wrong-context"} {
				f.mode.Store(mode)
				if _, err := recovering.Lookup(ctx, task.Handle()); err == nil {
					t.Fatal(mode)
				}
			}
			f.mode.Store("running")
			h := task.Handle()
			event, err := recovering.Lookup(ctx, h)
			restored, e := Restore(f.cfg)
			must(t, e)
			restarted, e := restored.Bind(task, allow)
			must(t, e)
			if state == "cancelling" {
				if !errors.Is(err, ErrUnknown) {
					t.Fatal("running acknowledged cancellation", err)
				}
				f.mode.Store("cancelled")
				event, err = restarted.Cancel(ctx, h)
				if !errors.Is(err, ErrUnknown) || f.cancels.Load() != 1 {
					t.Fatal("missing cancel")
				}
			} else {
				must(t, err)
				if event.Action != "found" || event.External != "job" || event.Context != "ctx" {
					t.Fatal("missing handle")
				}
				f.mode.Store("completed")
				f.reads.Store(0)
				event, err = restarted.Lookup(ctx, h)
				must(t, err)
				if event.Action != "found_completed" || f.reads.Load() != 1 {
					t.Fatal("missing completion")
				}
			}
			if state != "cancelling" {
				_, err = restarted.gateway.Authenticate(ctx, nil, task, event.Proof)
				must(t, err)
			}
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
	for _, mode := range []string{"foreign", "future", "signature", "tamper", "role", "legacy", "missing", "denied"} {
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
	if e.Action != "found_completed" || string(r.Result) != string(f.result) || r.Tokens != task.Tokens {
		t.Fatal("receipt")
	}
	must(t, os.WriteFile(filepath.Join(f.cfg.Dir, "proof-"+e.Proof), []byte("{}"), 0600))
	if _, err = x.gateway.Authenticate(ctx, nil, task, e.Proof); err == nil {
		t.Fatal("modified evidence")
	}
	f.mode.Store("failed")
	e, err = x.Lookup(ctx, task.Handle())
	if !errors.Is(err, ErrUnknown) || e.Action != "" {
		t.Fatal(e.Action)
	}
}

func TestRestart(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "rudy")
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
		if phase == "cancelled" {
			if !errors.Is(err, ErrUnknown) || e.Action != "" {
				t.Fatal("false cancellation")
			}
			return
		}
		must(t, err)
		if e.Action != phase || e.External != "job" {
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
	if _, err = x.Cancel(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	f.mode.Store("completed")
	if _, err = x.Lookup(ctx, task.Handle()); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	f.mode.Store("cancelled")
	restart("cancelled")
	if f.sends.Load() != 1 || f.cancels.Load() != 1 || f.reads.Load() != 4 {
		t.Fatal("unexpected remote calls")
	}
}

func TestLegacyRecoveryIsolation(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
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
	if !errors.Is(err, ErrUnknown) || e.Action != "" || f.cancels.Load() != 1 || f.sends.Load() != 1 {
		t.Fatal("duplicate cancellation")
	}
}

func encoded(v any) string              { b, _ := json.Marshal(v); return b64.EncodeToString(b) }
func (f *fixture) sign(s string) string { return b64.EncodeToString(ed25519.Sign(f.signer, []byte(s))) }

func (f *fixture) serve(t *testing.T, w http.ResponseWriter, r *http.Request) {
	mode := f.mode.Load().(string)
	if mode == "denied" || (r.Header.Get("Authorization") != "Bearer synthetic" && r.Header.Get("Authorization") != "Bearer rotated") {
		w.WriteHeader(403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	const root = "/edge/v1/projects/root/subprojects"
	const agents = "/edge/v1/projects/child/agents"
	const alias = agents + "/triage"
	const api = alias + "/http/v1"
	const recovery = "https://corgi.internal/ext/recovery/v1"
	base := "http://" + r.Host + alias
	child := object{"id": "child", "externalProjectId": id("collie", "org", "ws"), "parentProjectId": "root", "status": "AVAILABLE", "permissions": object{"access": true}}
	if mode == "parent" || mode == "foreign-create" {
		child["parentProjectId"] = "foreign"
	}
	cardURL := base + "/.well-known/agent-card.json"
	item := object{"alias": "triage", "cardUrl": cardURL, "status": "available", "a2aHttpUrl": base + "/http", "businessContractSchema": object{"type": "object"}}
	if mode == "origin" {
		item["cardUrl"] = "https://other.invalid"
	}
	if mode == "wrong-project" {
		item["projectId"] = "foreign"
	}
	if mode == "disabled" {
		item["status"] = "paused"
	}
	if strings.HasPrefix(r.URL.Path, api) && r.Header.Get("A2A-Version") != "1.0" {
		t.Error("version")
	}
	if f.cards.Load() >= 1 && (r.URL.Path == alias || r.URL.Path == "/edge/v1/.well-known/jwks.json" || r.URL.Path == alias+"/.well-known/agent-card.json") {
		f.preflight.Add(1)
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /edge/v1/projects/root/agents":
		enc.Encode(object{"items": []object{}})
		return
	case "GET " + root:
		if mode == "lost-create" && f.creates.Load() > 0 {
			w.WriteHeader(503)
			return
		}
		if r.URL.Query().Get("externalProjectId") != child["externalProjectId"] {
			t.Error("external ID")
		}
		items := []object{}
		if f.creates.Load() > 0 || mode == "parent" {
			items = append(items, child)
		}
		enc.Encode(object{"subprojects": items})
		return
	case "POST " + root:
		var body object
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["externalProjectId"] != child["externalProjectId"] || body["name"] == nil || r.Header.Get("Idempotency-Key") == "" {
			t.Error("creation")
		}
		f.creates.Add(1)
		if mode == "lost-create" || mode == "recover-create" {
			w.WriteHeader(503)
			return
		}
		enc.Encode(child)
		return
	case "GET " + root + "/child":
		enc.Encode(child)
		return
	case "GET /edge/v1/.well-known/jwks.json":
		if mode == "keys-unavailable" {
			w.WriteHeader(503)
			return
		}
		kid := "key"
		if mode == "wrong-key" {
			kid = "other"
		}
		enc.Encode(sdk.JWKS{Keys: []sdk.JWK{{Kid: kid, Kty: "OKP", Crv: "Ed25519", X: b64.EncodeToString(f.cfg.PublicKey)}}})
		return
	case "GET " + agents:
		cursor := r.URL.Query().Get("cursor")
		tag := "\"page" + cursor + "\""
		if mode == "removed" {
			enc.Encode(object{"items": []object{}})
			return
		}
		w.Header().Set("ETag", tag)
		if r.Header.Get("If-None-Match") == tag {
			f.cached.Add(1)
			w.WriteHeader(304)
			return
		}
		if cursor == "" {
			enc.Encode(object{"items": []object{}, "nextCursor": "next"})
			return
		}
		enc.Encode(object{"items": []object{item}})
		return
	case "GET " + alias:
		enc.Encode(item)
		return
	case "GET " + alias + "/.well-known/agent-card.json":
		count := f.cards.Add(1)
		if mode == "expire" && count == 2 {
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
				t.Error("expired query not cancelled")
			}
			return
		}
		exts := []object{{"uri": sdk.ReceiptURI}}
		if mode != "unsupported" {
			exts = append(exts, object{"uri": recovery, "params": object{"lookupByMessageId": true, "retention": "taskLifetime"}})
		}
		if mode == "extension" {
			exts = append(exts, object{"uri": "unknown", "required": true})
		}
		if mode == "wrong-interface" {
			base += "/other"
		}
		doc := object{"name": "triage", "version": "1", "defaultInputModes": []string{"application/json"}, "defaultOutputModes": []string{"application/json"}, "skills": []object{{"id": "triage", "tags": []string{"text"}}}, "supportedInterfaces": []object{{"url": base + "/http/v1", "protocolBinding": "HTTP+JSON", "protocolVersion": "1.0"}}, "capabilities": object{"extensions": exts}}
		doc["securitySchemes"] = object{"bearer": object{"httpAuthSecurityScheme": object{"scheme": "bearer"}}}
		doc["securityRequirements"] = []object{{"schemes": object{"bearer": object{}}}}
		header := encoded(object{"alg": "EdDSA", "kid": "key", "typ": "JOSE"})
		doc["signatures"] = []object{{"protected": header, "signature": f.sign(header + "." + encoded(doc))}}
		if mode == "signature-card" {
			doc["version"] = "2"
		}
		enc.Encode(doc)
		return
	case "POST " + api + "/message:send":
		f.sends.Add(1)
		if mode == "forbidden" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if mode == "rudy" {
			var payload map[string]json.RawMessage
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["metadata"] != nil {
				t.Error("local policy sent")
			}
			var message map[string]json.RawMessage
			if json.Unmarshal(payload["message"], &message) != nil || message["metadata"] != nil {
				t.Error("unexpected message metadata")
			}
			var parts []map[string]json.RawMessage
			if json.Unmarshal(message["parts"], &parts) != nil || len(parts) != 1 || len(parts[0]) != 1 || parts[0]["data"] == nil {
				t.Error("expected one data part")
			}
			break
		}
		var body struct {
			Message struct {
				MessageID, Role string
				Parts           []map[string]json.RawMessage
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Message.MessageID != f.task.Attempt || body.Message.Role != "ROLE_USER" || len(body.Message.Parts) != 1 || body.Message.Parts[0]["data"] == nil || r.Header.Get("A2A-Extensions") != sdk.ReceiptURI+", "+sdk.ResourcesURI+", "+sdk.UsageURI {
			t.Error("send")
		}
		if mode == "lost" {
			w.WriteHeader(503)
			return
		}
		if mode == "rejected" {
			w.WriteHeader(http.StatusInternalServerError)
			enc.Encode(object{"message": "Internal error"})
			return
		}
	case "GET " + api + "/tasks":
		f.lookups.Add(1)
		if r.Header.Get("Corgi-Message-Id") != b64.EncodeToString([]byte(f.task.Attempt)) || r.Header.Get("A2A-Extensions") != recovery {
			t.Error("lookup")
		}
		w.Header().Set("A2A-Extensions", recovery)
		if mode == "unknown" {
			w.Header().Set("Corgi-Lookup", "unknown")
			enc.Encode(object{"tasks": []object{}})
			return
		}
		w.Header().Set("Corgi-Lookup", "found")
		if page, ok := strings.CutPrefix(mode, "page:"); ok {
			w.Write([]byte(page))
			return
		}
		ctx := "ctx"
		if mode == "wrong-context" {
			ctx = "foreign"
		}
		enc.Encode(object{"tasks": []object{{"id": "job", "contextId": ctx}}})
		return
	case "GET " + api + "/tasks/job":
		f.reads.Add(1)
	case "POST " + api + "/tasks/job:cancel":
		f.cancels.Add(1)
		if mode == "lost-cancel" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	default:
		t.Error("unexpected path", r.URL.Path)
		w.WriteHeader(404)
		return
	}
	if body, ok := strings.CutPrefix(mode, "stop:"); ok {
		w.Write([]byte(body))
		return
	}
	state := "TASK_STATE_WORKING"
	task := object{"id": "job", "contextId": "ctx"}
	if mode == "no-context" {
		delete(task, "contextId")
	}
	switch mode {
	case "partial", "cancelled":
		state = "TASK_STATE_CANCELED"
	case "failed":
		state = "TASK_STATE_FAILED"
	case "rejected":
		state = "TASK_STATE_REJECTED"
	case "completed", "keys-unavailable", "tamper", "future", "foreign", "role", "signature", "legacy", "missing":
		state = "TASK_STATE_COMPLETED"
		result := f.result
		if mode == "role" {
			result = json.RawMessage(strings.Replace(string(result), "\"pm\"", "\"rd\"", 1))
		}
		issued := time.Now()
		if mode == "future" {
			issued = issued.Add(time.Hour)
		}
		receipt := object{"receiptId": "receipt", "taskId": "job", "agentId": "node", "attemptId": "remote", "issuedAt": issued.UTC().Format(time.RFC3339Nano), "outputSha256": digest(result)}
		if mode == "legacy" {
			receipt["nodeId"] = receipt["agentId"]
			delete(receipt, "agentId")
		}
		if mode == "foreign" {
			receipt["taskId"] = "other"
		}
		if mode == "tamper" {
			receipt["outputSha256"] = digest([]byte("other"))
		}
		input := encoded(object{"alg": "EdDSA", "kid": "key"}) + "." + encoded(receipt)
		receipt["jws"] = input + "." + f.sign(input)
		if mode == "signature" {
			receipt["jws"] = input + "." + f.sign("other")
		}
		if mode != "missing" {
			task["metadata"] = object{sdk.ReceiptURI: receipt}
		}
		task["artifacts"] = []object{{"parts": []object{{"data": result}}}}
	}
	task["status"] = object{"state": state}
	if r.URL.Path == api+"/message:send" {
		enc.Encode(object{"task": task})
	} else {
		enc.Encode(task)
	}
}

func TestForeignCreateStaysUnconfirmed(t *testing.T) {
	f := setup(t)
	f.mode.Store("foreign-create")
	if _, err := Open(t.Context(), f.cfg); !errors.Is(err, ErrUnknown) || f.creates.Load() != 1 {
		t.Fatal("unconfirmed creation", err)
	}
	if _, err := Restore(f.cfg); err == nil {
		t.Fatal("foreign binding")
	}
}

func TestRecoverCreate(t *testing.T) {
	f := setup(t)
	f.mode.Store("recover-create")
	g, err := Open(t.Context(), f.cfg)
	must(t, err)
	if g.ProjectID() != "child" || f.creates.Load() != 1 || f.sends.Load() != 0 {
		t.Fatal("expected one recovered creation and no dispatch")
	}
}

func TestLegacyActivationAndCatalog(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
	f := setup(t)
	ctx := t.Context()
	f.mode.Store("lost-create")
	if _, err := Open(ctx, f.cfg); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	f.mode.Store("")
	done := make(chan error, 8)
	for i := range 8 {
		cfg := f.cfg
		cfg.Version += int64(i % 2)
		go func() { _, err := Open(ctx, cfg); done <- err }()
	}
	for range 8 {
		must(t, <-done)
	}
	g, err := Open(ctx, f.cfg)
	must(t, err)
	for range 2 {
		snapshot, err := g.Catalog(ctx)
		must(t, err)
		if snapshot.ProjectID != "child" || snapshot.SyncedAt.IsZero() || len(snapshot.Targets) != 1 || !snapshot.Targets[0].Recovery {
			t.Fatal("snapshot")
		}
	}
	if f.cached.Load() != 2 || f.creates.Load() != 1 || f.sends.Load() != 0 {
		t.Fatal("unexpected counts")
	}
	f.mode.Store("removed")
	if _, err = g.Discover(ctx, "triage", "pm", []string{"text"}); err == nil {
		t.Fatal("stale")
	}
}

func TestProbeAndRotation(t *testing.T) {
	f := setup(t)
	ctx := t.Context()
	snapshot, err := Probe(ctx, f.cfg)
	must(t, err)
	if snapshot.ProjectID != "root" || f.creates.Load() != 0 || f.sends.Load() != 0 {
		t.Fatal("probe side effects")
	}
	if _, err = Restore(f.cfg); err == nil {
		t.Fatal("probe bound a project")
	}
	done := make(chan error, 6)
	for range 6 {
		go func() { _, e := Open(ctx, f.cfg); done <- e }()
	}
	for range 6 {
		must(t, <-done)
	}
	cfg := f.cfg
	cfg.Key = func(context.Context) (string, error) { return "rotated", nil }
	if _, err = Open(ctx, cfg); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("same-version drift", err)
	}
	cfg.Version++
	cfg.Approve = nil
	g, err := Open(ctx, cfg)
	must(t, err)
	if _, err = g.Discover(ctx, "triage", "pm", []string{"text"}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("implicit role")
	}
	if g.ProjectID() != "child" || f.creates.Load() != 1 {
		t.Fatal("recreated project")
	}
	cfg.Project = "foreign"
	if _, err = Open(ctx, cfg); err == nil {
		t.Fatal("mismatched binding")
	}
}

func TestAmbiguousJSON(t *testing.T) {
	for _, s := range []string{`{"id":"a","id":"b"}`, `{"task":{"contextId":"a","ContextId":"b"}}`, `{}{}`} {
		if uniqueJSON([]byte(s)) {
			t.Fatal("ambiguous response")
		}
	}
}

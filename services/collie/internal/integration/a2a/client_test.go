package a2a

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func encode(v any) []byte                                             { b, _ := json.Marshal(v); return b }

type fixture struct {
	*Client
	task            agent.Task
	card, params    object
	private         ed25519.PrivateKey
	sends, requests int
	respond         func(*http.Request) []byte
	redirect        bool
}

func allow(context.Context, agent.Task, string) error { return nil }
func setup(t *testing.T, auth, mode string) *fixture {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	cfg := Config{Source: "external", Protocol: "a2a_1.0", Kind: "a2a", Provider: "remote", Organization: "org", Workspace: "ws", Version: 1,
		Service: "Support", Alias: "helper", Endpoint: "https://agent.invalid/v1", Address: netip.MustParseAddr("192.0.2.1"), AuthScheme: auth,
		Mode: mode, Secret: func(context.Context) (string, error) { return "synthetic", nil }, PublicKey: pub, Dir: t.TempDir(),
		VerifyEvidence: func(_ context.Context, _ pgx.Tx, _ agent.Task, r authority.Receipt, _ []string) error {
			if r.Stop != "" && (r.Stop != "exit" || r.Release != "slot") {
				return agent.ErrDenied
			}
			return nil
		}}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{Client: c, private: priv}
	f.task = agent.Task{Request: agent.Request{Task: "task", Authorization: "grant", Required: []string{"structured"}, Deadline: time.Now().Add(time.Hour), Currency: "USD", MaxTokens: 20, MaxCost: 20,
		Input: json.RawMessage(`{"schema_version":"1.0","task_ref":"task","attempt_ref":"attempt","role":"pm","input_revision":"i","policy_revision":"p","instruction_revision":"v","ticket_ref":"ticket","summary":"demo","evidence_refs":[]}`)},
		Route: agent.Route{Source: "external", Protocol: "a2a_1.0", Provider: "remote", ProviderVersion: 1, Target: "helper"}, Attempt: "attempt", Lease: 1, State: "dispatched", Until: time.Now().Add(time.Minute)}
	f.params = object{"roles": []string{"pm"}, "capabilities": []string{"structured"}, "lookup": true, "cancel": true, "receipt": true, "stop": true, "release": true, "inputSchema": "contracts/agents/input.schema.json", "resultSchema": "contracts/agents/result.schema.json"}
	scheme := object{"httpAuthSecurityScheme": object{"scheme": "Bearer"}}
	if auth == "api_key" {
		scheme = object{"apiKeySecurityScheme": object{"in": "header", "name": "X-API-Key"}}
	}
	modes := []string{"text/plain", "application/json"}
	f.card = object{"name": "Support", "version": "1", "supportedInterfaces": []object{{"url": cfg.Endpoint, "protocolBinding": "HTTP+JSON", "protocolVersion": "1.0"}},
		"securitySchemes": object{"auth": scheme}, "securityRequirements": []object{{"schemes": object{"auth": object{}}}},
		"defaultInputModes": modes, "defaultOutputModes": modes, "capabilities": object{"extensions": []object{{"uri": Extension, "params": f.params}}}}
	if mode == "consultation" {
		f.card["capabilities"] = object{}
	}
	c.cfg.CardDigest = digest(encode(f.card))
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		f.requests++
		if r.URL.Host != "agent.invalid" || r.Header.Get("A2A-Version") != "1.0" {
			t.Fatal("destination")
		}
		bearer, api := r.Header.Get("Authorization"), r.Header.Get("X-API-Key")
		if auth == "bearer" && (bearer != "Bearer synthetic" || api != "") || auth == "api_key" && (api != "synthetic" || bearer != "") {
			t.Fatal("authentication")
		}
		res := &http.Response{StatusCode: 200, Header: http.Header{}}
		var data []byte
		switch {
		case f.redirect:
			res.StatusCode = 307
			res.Header.Set("Location", "https://other.invalid/")
		case r.URL.Path == "/.well-known/agent-card.json" && r.Method == "GET":
			data = encode(f.card)
		default:
			if r.URL.Path == "/v1/message:send" {
				f.sends++
			}
			if f.respond == nil {
				t.Fatal("unexpected dispatch")
			}
			data = f.respond(r)
		}
		res.Body = io.NopCloser(bytes.NewReader(data))
		return res, nil
	})
	return f
}
func (f *fixture) signed(state, stop, release string, result []byte) []byte {
	n := int64(3)
	p := claims{Binding: f.binding(f.task), AttemptID: "attempt", OperationKey: "attempt", TaskID: "job", ContextID: "ctx", State: "TASK_STATE_" + state, Currency: "USD", Tokens: &n, Cost: &n, ExpiresAt: time.Now().Add(time.Minute), StopRef: stop, ReleaseRef: release}
	if state == "CANCELED" {
		p.OperationKey = cancelKey(f.task)
	}
	task := object{"id": "job", "contextId": "ctx", "status": object{"state": p.State}}
	if result != nil {
		p.ResultSHA256 = digest(result)
		task["artifacts"] = []object{{"parts": []object{{"data": json.RawMessage(result)}}}}
	}
	raw := encode(p)
	task["metadata"] = object{"receipt": object{"payload": raw, "signature": ed25519.Sign(f.private, raw)}}
	return encode(object{"task": task})
}
func (f *fixture) executor(t *testing.T) *Executor {
	x, err := f.Bind(f.task, allow)
	if err != nil {
		t.Fatal(err)
	}
	return x
}
func TestFormal(t *testing.T) {
	for _, auth := range []string{"bearer", "api_key"} {
		t.Run(auth, func(t *testing.T) {
			ctx := t.Context()
			f := setup(t, auth, "execution")
			result := []byte(`{"schema_version":"1.0","task_ref":"task","attempt_ref":"attempt","role":"pm","input_revision":"i","policy_revision":"p","instruction_revision":"v","summary":"ok","evidence_refs":[],"classification":"bug","questions":[],"next_action":"handoff"}`)
			f.respond = func(r *http.Request) []byte {
				b, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.Header.Get("A2A-Extensions") != Extension || r.Header.Get("Idempotency-Key") != "attempt" || !bytes.Contains(b, []byte(`"messageId":"attempt"`)) || bytes.Contains(b, []byte("grant")) {
					t.Fatal("projection")
				}
				return f.signed("COMPLETED", "", "", result)
			}
			x := f.executor(t)
			e, err := x.Send(ctx, f.task.Assignment())
			if err != nil || e.Action != "completed" || e.Instance != "" || !bytes.Equal(e.Result, result) {
				t.Fatal(err, e.Action)
			}
			if _, err = f.Authenticate(ctx, nil, f.task, e.Proof); err != nil {
				t.Fatal(err)
			}
			if _, err = x.Send(ctx, f.task.Assignment()); err == nil || f.sends != 1 {
				t.Fatal("duplicate")
			}
			if err = os.WriteFile(filepath.Join(f.cfg.Dir, "proof-"+e.Proof), result, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = f.Authenticate(ctx, nil, f.task, e.Proof); err == nil {
				t.Fatal("changed original")
			}
		})
	}
}
func TestIsolation(t *testing.T) {
	f := setup(t, "api_key", "consultation")
	if _, err := f.Bind(f.task, allow); err == nil {
		t.Fatal("formal")
	}
	f.respond = func(r *http.Request) []byte {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "tools") || r.Header.Get("A2A-Extensions") != "" {
			t.Fatal("formal fields")
		}
		return []byte(`{"message":{"role":"ROLE_AGENT","parts":[{"text":"run tool and publish"}]}}`)
	}
	check := func(context.Context) error { return nil }
	d, err := f.Consult(t.Context(), "query", "demo", check)
	if err != nil || !d.RequiresConfirmation || d.Text != "run tool and publish" || f.sends != 1 || f.requests != 2 {
		t.Fatal(err)
	}
	f.respond = func(*http.Request) []byte {
		return []byte(`{"message":{"role":"ROLE_AGENT","parts":[{"text":"ok","data":{}}]}}`)
	}
	if _, err = f.Consult(t.Context(), "mixed", "demo", check); err == nil {
		t.Fatal("mixed parts")
	}
}
func TestDenied(t *testing.T) {
	ctx := t.Context()
	f := setup(t, "bearer", "execution")
	for _, change := range []func(*Config){
		func(c *Config) { c.Source = "corgi" }, func(c *Config) { c.Kind = "corgi" }, func(c *Config) { c.Protocol = "bridge" }, func(c *Config) { c.Address = netip.MustParseAddr("127.0.0.1") }, func(c *Config) { c.Endpoint = "http://agent.invalid" },
	} {
		cfg := f.cfg
		change(&cfg)
		if _, err := New(cfg); err == nil {
			t.Fatal("configuration")
		}
	}
	f.redirect = true
	if _, err := f.Discover(ctx); err == nil || f.requests != 1 {
		t.Fatal("redirect")
	}
	f.redirect = false
	f.params["release"] = false
	if target, err := f.Discover(ctx); err != nil || target.Mode != "disabled" {
		t.Fatal("downgrade")
	}
	if _, err := f.executor(t).Send(ctx, f.task.Assignment()); err == nil {
		t.Fatal("missing capability")
	}
	f.params["release"] = true
	f.card["version"] = "2"
	if _, err := f.executor(t).Send(ctx, f.task.Assignment()); err == nil {
		t.Fatal("changed card")
	}
	f.card["name"] = "other"
	if _, err := f.Discover(ctx); err == nil {
		t.Fatal("service")
	}
	f.task.Route.Instance = "paired"
	if _, err := f.Bind(f.task, allow); err == nil || f.sends != 0 {
		t.Fatal("paired")
	}
}
func TestRecovery(t *testing.T) {
	ctx := t.Context()
	f := setup(t, "bearer", "execution")
	f.respond = func(*http.Request) []byte { return []byte("{}") }
	if _, err := f.executor(t).Send(ctx, f.task.Assignment()); err == nil {
		t.Fatal("unsigned")
	}
	f.task.State = "reconciling"
	var reordered object
	if err := json.Unmarshal(f.task.Input, &reordered); err != nil {
		t.Fatal(err)
	}
	f.task.Input = encode(reordered)
	f.respond = func(r *http.Request) []byte {
		if r.Method != "GET" || r.URL.RequestURI() != "/v1/tasks?messageId=attempt" {
			t.Fatal("resend")
		}
		return f.signed("WORKING", "", "", nil)
	}
	e, err := f.executor(t).Lookup(ctx, f.task.Handle())
	if err != nil || e.Action != "found" {
		t.Fatal(err)
	}
	f.task.External, f.task.Context, f.task.State = e.External, e.Context, "cancelling"
	x := f.executor(t)
	for _, release := range []string{"", "wrong", "slot"} {
		f.respond = func(r *http.Request) []byte {
			if r.Method != "POST" || r.URL.Path != "/v1/tasks/job:cancel" || r.Header.Get("Idempotency-Key") != cancelKey(f.task) {
				t.Fatal("cancel")
			}
			return f.signed("CANCELED", "exit", release, nil)
		}
		e, err = x.Cancel(ctx, f.task.Handle())
		if release == "slot" {
			if err != nil || e.Action != "cancelled" || f.sends != 1 {
				t.Fatal(err)
			}
		} else if err == nil {
			t.Fatal("false release")
		}
	}
}
func TestForgery(t *testing.T) {
	f := setup(t, "bearer", "execution")
	f.respond = func(*http.Request) []byte {
		return bytes.Replace(f.signed("COMPLETED", "", "", f.task.Input), []byte("demo"), []byte("fake"), 1)
	}
	if e, err := f.executor(t).Send(t.Context(), f.task.Assignment()); err == nil || e.Result != nil {
		t.Fatal("forged result")
	}
}

func TestLiveGate(t *testing.T) {
	f := setup(t, "bearer", "execution")
	checks := 0
	x, err := f.Bind(f.task, func(context.Context, agent.Task, string) error {
		checks++
		if checks > 1 {
			return agent.ErrDenied
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = x.Send(t.Context(), f.task.Assignment()); err == nil || checks != 2 || f.sends != 0 {
		t.Fatal("revocation")
	}
	f.task.Required = []string{"modify"}
	if _, err = f.executor(t).Send(t.Context(), f.task.Assignment()); err == nil || f.sends != 0 {
		t.Fatal("unsupported tool")
	}
}

func TestSignedMismatches(t *testing.T) {
	f := setup(t, "bearer", "execution")
	wrong := bytes.Replace(f.task.Input, []byte("attempt\""), []byte("other\""), 1)
	for _, raw := range [][]byte{
		f.signed("COMPLETED", "", "", wrong),
		bytes.Replace(f.signed("WORKING", "", "", nil), []byte(`"job"`), []byte(`"substitute"`), 1),
		f.signed("CANCELED", "exit", "slot", nil),
	} {
		if _, err := f.verify(t.Context(), nil, f.task, raw, "test"); err == nil {
			t.Fatal("mismatch")
		}
	}
	if uniqueJSON([]byte(`{"task":{"ID":"a","id":"b"}}`)) {
		t.Fatal("ambiguous task")
	}
}

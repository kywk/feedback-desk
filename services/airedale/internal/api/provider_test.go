package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kywk/rudy"
	rt "github.com/kywk/rudy/rudytest"
)

func TestProviderBoundary(t *testing.T) {
	reject := func(status int, f func()) {
		t.Helper()
		defer func() {
			v, ok := recover().(failure)
			if !ok || statusOf(v.err) != status {
				t.Fatalf("expected %d", status)
			}
		}()
		f()
	}
	reject(422, func() { bindingInput(object{"enabled": true, "parentRef": "other"}, "managed", "") })
	reject(409, func() { bindingInput(object{"enabled": true, "parentRef": "other"}, "corgi", "old") })
	reject(400, func() { bindingInput(object{"enabled": true, "endpoint": "invalid"}, "external", "") })
	if ok, p := bindingInput(object{"enabled": true, "parentRef": "other", "confirmParentChange": true}, "corgi", "old"); !ok || p != "other" {
		t.Fatal("confirmed parent")
	}
	reject(422, func() { trialInput(object{"confirmed": false, "sampleId": "synthetic_basic", "definitionId": id()}) })
	reject(422, func() {
		trialInput(object{"confirmed": true, "sampleId": "synthetic_basic", "definitionId": id(), "ticketId": id()})
	})
	reject(400, func() { trialInput(object{"confirmed": true, "sampleId": "custom", "definitionId": id()}) })
}

// Only an explicitly isolated, empty local database and a loopback model.
func TestProviderPostgres(t *testing.T) {
	if os.Getenv("AIREDALE_PROVIDER_EMPTY_DB") != "1" || !strings.HasPrefix(os.Getenv("PGHOST"), "/") {
		t.Skip("requires isolated provider fixture")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, "user=airedale_app")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	admin := Account{Login: "admin", DisplayName: "Admin", Password: token()}
	reporter := Account{Login: "reporter", DisplayName: "Reporter", Password: token()}
	init, err := bootstrap(ctx, pool, Setup{Organization: "Synthetic", Project: "Provider", Slug: "provider", KeyPrefix: "P", Admin: admin, Members: []Account{reporter}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	var fail atomic.Bool
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"alpha","object":"model"},{"id":"beta","object":"model"}]}`)
		case "/v1/chat/completions":
			calls.Add(1)
			b, _ := io.ReadAll(r.Body)
			if !bytes.Contains(b, []byte("範例")) || bytes.Contains(b, []byte("tools")) {
				t.Error("unexpected trial input")
			}
			io.WriteString(w, `{"model":"alpha","choices":[{"message":{"role":"assistant","content":"{\"kind\":\"operation\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":4,"total_tokens":7}}`)
		default:
			t.Error("unexpected model route")
			w.WriteHeader(404)
		}
	}))
	defer model.Close()
	grant := id()
	cfg, _ := json.Marshal([]object{{"organizationId": init["organizationId"], "workspaceId": init["workspaceId"], "grantId": grant, "kind": "managed", "protocol": "chat_completions", "endpoint": model.URL + "/v1", "authType": "bearer", "secret": token(), "version": 1, "approved": true, "trialTokens": 8192}})
	t.Setenv("AIREDALE_GATEWAY_CONFIG", string(cfg))
	h := handler(pool)
	var tag, auth string
	call := func(want int, method, path, key, match string, body object) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			json.NewEncoder(&b).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		if key == "" {
			key = id()
		}
		r.Header.Set("Idempotency-Key", key)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		tag = w.Header().Get("ETag")
		var m object
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &m) != nil {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		return m
	}
	signIn := func(admin Account) {
		auth = ""
		auth = call(200, "POST", "/auth/local", "", "", object{"login": admin.Login, "password": admin.Password})["accessToken"].(string)
		call(200, "GET", "/auth/session", "", "", nil)
		auth = call(200, "POST", "/auth/session/workspace", "", tag, object{"workspaceId": init["workspaceId"]})["accessToken"].(string)
	}
	ws := "/workspaces/" + init["workspaceId"].(string)
	base := ws + "/agent-providers"
	registration := object{"kind": "managed", "protocol": "chat_completions", "grantId": grant}
	signIn(reporter)
	call(403, "POST", base, "", "", registration)
	signIn(admin)
	call(403, "POST", base, "", "", object{"kind": "managed", "protocol": "responses", "grantId": grant})
	path := base + "/" + call(200, "POST", base, "", "", registration)["resourceId"].(string)
	call(200, "GET", path, "", "", nil)
	key, match := id(), tag
	enable := object{"enabled": true}
	call(412, "POST", path+"/binding", "", `"stale"`, enable)
	if call(200, "POST", path+"/binding", key, match, enable)["state"] != "active" {
		t.Fatal("binding failed")
	}
	call(200, "POST", path+"/binding", key, match, enable)
	page := call(200, "GET", path+"/catalog?limit=1", "", "", nil)
	call(200, "GET", path+"/catalog?cursor="+page["nextCursor"].(string), "", "", nil)
	def := call(200, "POST", ws+"/agents", "", "", object{"providerId": strings.TrimPrefix(path, base+"/"), "role": "pm", "targetAlias": "alpha", "instructionRevision": 1, "capabilities": []string{"text"}})["resourceId"].(string)
	current := call(200, "GET", path, "", "", nil)
	call(200, "POST", path+"/sync", "", tag, object{"version": current["version"]})
	call(400, "GET", path+"/catalog?cursor="+page["nextCursor"].(string), "", "", nil)
	call(200, "GET", ws+"/agents/"+def, "", "", nil)
	trial := object{"definitionId": def, "confirmed": true, "sampleId": "synthetic_basic"}
	key, match = id(), tag
	result := call(200, "POST", ws+"/agent-trials", key, match, trial)
	call(200, "POST", ws+"/agent-trials", key, match, trial)
	if calls.Load() != 1 || result["reason"] != "synthetic_completed" {
		t.Fatal("trial", calls.Load(), result)
	}
	fixture, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer fixture.Close()
	var isolated bool
	if err = fixture.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM tickets) AND NOT EXISTS(SELECT FROM tasks)
 AND (SELECT count(*) FROM agent_trials WHERE status='completed' AND tokens=7)=1`).Scan(&isolated); err != nil || !isolated {
		t.Fatal("trial isolation", err)
	}
	fail.Store(true)
	p := call(200, "GET", path, "", "", nil)
	sync := call(200, "POST", path+"/sync", "", tag, object{"version": p["version"]})
	if sync["state"] != "stale" || sync["lastSuccessAt"] == nil {
		t.Fatal("lost snapshot")
	}
	items := call(200, "GET", path+"/catalog", "", "", nil)["items"].([]any)
	if len(items) != 2 || items[0].(object)["state"] != "stale" || len(items[0].(object)["definitions"].([]any)) != 0 {
		t.Fatal("stale catalog")
	}
	call(403, "POST", ws+"/agent-trials", "", match, trial)
	fail.Store(false)
	t.Setenv("AIREDALE_GATEWAY_CONFIG", strings.Replace(string(cfg), `"version":1`, `"version":2`, 1))
	call(403, "GET", path+"/catalog", "", "", nil)
	p = call(200, "GET", path, "", "", nil)
	call(200, "POST", path+"/sync", "", tag, object{"version": p["version"]})
	call(403, "POST", ws+"/agent-trials", "", match, trial)
	t.Setenv("AIREDALE_GATEWAY_CONFIG", "[]")
	call(403, "GET", path+"/catalog", "", "", nil)
	call(200, "GET", path, "", "", nil)
	call(200, "POST", path+"/binding", "", tag, object{"enabled": false})

	external := rt.NewAgent(t, rudy.A2AHTTPJSON)
	corgi := rt.NewCorgi(t)
	for kind, source := range map[string]rudy.Source{"external": external.Source(), "corgi": corgi.Source()} {
		secret, err := source.Runtime.Credentials.Resolve(ctx, source.CredentialRef)
		if err != nil {
			t.Fatal("synthetic credential")
		}
		grant = id()
		entry := object{"organizationId": init["organizationId"], "workspaceId": init["workspaceId"], "grantId": grant, "kind": kind, "protocol": "a2a_1.0", "endpoint": source.Endpoint, "authType": "bearer", "secret": secret, "version": 1, "approved": true, "trialTokens": 8192}
		binding := object{"enabled": true}
		if kind == "corgi" {
			entry["parentRef"] = source.Corgi.ProjectID
			binding["parentRef"] = source.Corgi.ProjectID
		}
		cfg, _ = json.Marshal([]object{entry})
		t.Setenv("AIREDALE_GATEWAY_CONFIG", string(cfg))
		rid := call(200, "POST", base, "", "", object{"grantId": grant, "kind": kind, "protocol": "a2a_1.0"})["resourceId"].(string)
		path = base + "/" + rid
		call(200, "GET", path, "", "", nil)
		if call(200, "POST", path+"/binding", "", tag, binding)["state"] != "active" {
			t.Fatal(kind)
		}
		items = call(200, "GET", path+"/catalog", "", "", nil)["items"].([]any)
		if len(items) == 0 || items[0].(object)["validFrom"] != nil {
			t.Fatal("bad catalog", kind)
		}
		if kind == "external" {
			if items[0].(object)["mode"] != "consultation" {
				t.Fatal("external escalation")
			}
		} else {
			call(200, "GET", path, "", "", nil)
			call(200, "POST", path+"/binding", "", tag, object{"enabled": false})
			call(200, "GET", path, "", "", nil)
			call(200, "POST", path+"/binding", "", tag, binding)
			if len(corgi.Subprojects()) != 1 {
				t.Fatal("duplicate subproject")
			}
		}
		alias := "agent"
		want := "consultation"
		if kind == "external" {
			external.Reply(rt.TaskReply{Message: "synthetic"})
		} else {
			alias = source.Corgi.Alias
			want = "execution"
			corgi.Reply(rt.CorgiReply{TaskReply: rt.TaskReply{Data: json.RawMessage(`{"kind":"operation","summary":"範例"}`)}, Usage: &rt.CorgiUsage{InputTokens: new(int64(3)), OutputTokens: new(int64(4)), EstimatedCost: "0.01", Currency: "USD", ModelProfile: "test"}})
		}
		def = call(200, "POST", ws+"/agents", "", "", object{"providerId": rid, "role": "pm", "targetAlias": alias, "instructionRevision": 1, "capabilities": []string{"text"}})["resourceId"].(string)
		call(200, "GET", ws+"/agents/"+def, "", "", nil)
		result = call(200, "POST", ws+"/agent-trials", "", tag, object{"definitionId": def, "confirmed": true, "sampleId": "synthetic_deep"})
		if result["mode"] != want || len(result) != 2 {
			t.Fatal(kind, result)
		}
	}
	if err = fixture.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM tickets) AND NOT EXISTS(SELECT FROM tasks)
 AND (SELECT count(*) FROM agent_trials)=3`).Scan(&isolated); err != nil || !isolated {
		t.Fatal("trial isolation", err)
	}
}

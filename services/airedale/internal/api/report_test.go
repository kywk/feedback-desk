package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReportPostgres(t *testing.T) {
	dsn := os.Getenv("AIREDALE_REPORT_EMPTY_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a dedicated empty U3 PostgreSQL fixture")
	}
	p, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal("pool")
	}
	defer p.Close()
	admin := Account{Login: "admin", DisplayName: "Admin", Password: token()}
	alice := Account{Login: "alice", DisplayName: "Alice", Password: token()}
	init, err := bootstrap(t.Context(), p, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "U", PublicReporting: true, Admin: admin, Members: []Account{alice}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	h := handler(p)
	var tag string
	call := func(want int, method, path, auth, key, match string, body object) object {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		if path != "/mcp" {
			path = "/api/v1" + path
		}
		r := httptest.NewRequest(method, path, &buf)
		if key == "" {
			key = id()
		}
		r.Header.Set("Idempotency-Key", key)
		if path == "/mcp" {
			r.Header.Del("Idempotency-Key")
		}
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		var out object
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("invalid response")
		}
		return out
	}
	wsID := init["workspaceId"].(string)
	ws := "/workspaces/" + wsID
	login := func(a Account) string {
		auth := call(200, "POST", "/auth/local", "", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
		call(200, "GET", "/auth/session", auth, "", "", nil)
		return call(200, "POST", "/auth/session/workspace", auth, "", tag, object{"workspaceId": wsID})["accessToken"].(string)
	}
	a, b := login(admin), login(alice)
	policyPath := ws + "/analysis-policy"
	call(403, "GET", policyPath, b, "", "", nil)
	initial := call(200, "GET", policyPath, a, "", "", nil)
	policyTag := tag
	policy := initial["policy"].(object)
	if initial["policyRevision"] != "0" || policy["enabled"] != true || policy["mode"] != "collaborative" || policyTag == "" {
		t.Fatal("unexpected default analysis policy")
	}
	policy["enabled"] = false
	call(428, "PUT", policyPath, a, "", "", policy)
	call(412, "PUT", policyPath, a, "", `"stale"`, policy)
	for range 2 {
		saved := call(200, "PUT", policyPath, a, "policy", policyTag, policy)
		if saved["policyRevision"] != "1" || tag == "" || tag == policyTag || saved["policy"].(object)["enabled"] != false {
			t.Fatal("policy replay or ETag")
		}
	}
	policy["enabled"] = true
	call(409, "PUT", policyPath, a, "policy", policyTag, policy)
	call(412, "PUT", policyPath, a, "", policyTag, policy)
	call(404, "POST", ws+"/public/sessions", "", "", "", nil)
	call(200, "GET", ws, a, "", "", nil)
	product := id()
	call(200, "PUT", ws, a, "", tag, object{"name": "Synthetic", "state": "active", "defaultProductId": product})
	pub := call(200, "POST", ws+"/public/sessions", "", "start", "", nil)["accessToken"].(string)
	call(409, "POST", ws+"/public/sessions", "", "start", "", nil)
	report := object{"summary": "original", "description": "synthetic", "sourceSystem": "jira", "externalRef": "X"}
	send := func(want int, key string, m object) object {
		return call(want, "POST", ws+"/public/tickets", pub, key, "", m)
	}
	send(403, "wrong", object{"summary": "x", "description": "x", "productId": id()})
	receipt := send(202, "one", report)
	single := receipt["ticketToken"].(string)
	replay := send(202, "one", report)
	if replay["ticketToken"] != nil || replay["operationId"] != receipt["operationId"] {
		t.Fatal("unsafe replay")
	}
	send(409, "two", report)
	send(409, "one", object{"summary": "changed", "description": "x"})
	path := ws + "/tickets/" + receipt["ticketId"].(string)
	op := ws + "/operations/" + receipt["operationId"].(string)
	call(403, "GET", ws+"/tickets", single, "", "", nil)
	call(404, "GET", op, b, "", "", nil)
	call(200, "GET", op, single, "", "", nil)
	call(403, "GET", path, a, "", "", nil)
	call(404, "GET", path, b, "", "", nil)
	call(403, "GET", path+"/analysis", single, "", "", nil)
	m := call(200, "GET", path, single, "", "", nil)
	if len(m) != 4 || m["publicProgress"].(object)["stage"] != "received" || m["ticketId"] != receipt["ticketId"] {
		t.Fatal("unexpected detail")
	}
	edit := object{"summary": "edited", "description": "synthetic"}
	old := tag
	call(428, "PATCH", path, single, "", "", edit)
	call(200, "PATCH", path, single, "edit", old, edit)
	call(200, "PATCH", path, single, "edit", old, edit)
	call(412, "PATCH", path, single, "stale", old, edit)
	m = call(200, "GET", path, single, "", "", nil)
	if len(m) != 4 || m["publicProgress"] == nil || tag == old {
		t.Fatal("unsafe edit projection")
	}
	call(202, "POST", path+"/messages", single, "", tag, object{"body": "hello", "visibility": "public"})
	call(200, "GET", path, single, "", "", nil)
	call(409, "POST", path+"/acceptance", single, "", tag, object{"outcome": "resolved"})
	for _, key := range []string{"a", "b", "a"} {
		call(202, "POST", ws+"/tickets", b, key, "", report)
	}
	page := ws + "/tickets?reportedByMe=true&overdue=false&criticalOrOverdue=false&awaitingHuman=false&limit=1"
	first := call(200, "GET", page, b, "", "", nil)
	cursor := first["nextCursor"].(string)
	second := call(200, "GET", page+"&cursor="+cursor, b, "", "", nil)
	if second["nextCursor"] != nil || len(second["items"].([]any)) != 1 {
		t.Fatal("pagination")
	}
	call(400, "GET", page+"&unread=true&cursor="+cursor, b, "", "", nil)
	user := call(200, "GET", "/me", b, "", "", nil)["userId"]
	api := call(200, "POST", ws+"/tokens", b, "", "", object{"kind": "api", "userId": user, "scopes": []string{"tickets:read", "tickets:write", "mcp"}, "expiresAt": time.Now().Add(time.Hour)})["accessToken"].(string)
	call(200, "GET", ws+"/tickets", api, "", "", nil)

	tool := func(name string, args object) object {
		t.Helper()
		args["workspaceId"] = wsID
		out := call(200, "POST", "/mcp", api, "", "", object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": name, "arguments": args}})
		var result object
		if json.Unmarshal([]byte(out["result"].(object)["content"].([]any)[0].(object)["text"].(string)), &result) != nil {
			t.Fatal("tool response")
		}
		return result
	}
	created := tool("create_ticket", object{"report": report, "idempotencyKey": "mcp"})
	ticketID := created["ticketId"]
	current := tool("read_ticket", object{"ticketId": ticketID})
	if len(current) != 5 || current["publicProgress"] == nil || current["etag"] == nil {
		t.Fatal("reporting MCP projection")
	}
	tool("post_message", object{"ticketId": ticketID, "body": "test", "ifMatch": current["etag"], "idempotencyKey": "message"})
	if len(tool("list_messages", object{"ticketId": ticketID})["items"].([]any)) != 1 {
		t.Fatal("missing message")
	}
	// A closed source cannot be used to replay a prior success. Filters
	// run before pagination, even when several predicates match one row.
	fixture := &request{ctx: t.Context(), org: init["organizationId"].(string), ws: wsID}
	// Verify source ownership and retained text inside the synthetic fixture.
	if err := transaction(fixture, p, func() {
		fixture.scope(user.(string))
		detail := fixture.one(ticketDetail, "", false, true, receipt["ticketId"])
		if detail["sourceKind"] != "builtin" || detail["productId"] != product || len(detail["tasks"].([]any)) != 0 ||
			detail["original"].(object)["summary"] != "original" || detail["latest"].(object)["summary"] != "edited" || detail["inputRevision"] != "i2" {
			t.Error("lost original or unexpected dispatch")
		}
	}); err != nil {
		t.Fatal(err)
	}
	change := func(sql string, args ...any) {
		t.Helper()
		if err := transaction(fixture, p, func() { fixture.scope(user.(string)); fixture.exec(sql, args...) }); err != nil {
			t.Fatal(err)
		}
	}
	change("UPDATE tickets SET severity='S1',due_at=now()-interval '1 hour' WHERE id=$1", ticketID)
	for _, filter := range []string{"overdue=true", "criticalOrOverdue=true", "status=open&keyword=original&overdue=true"} {
		rows := call(200, "GET", ws+"/tickets?"+filter, b, "", "", nil)["items"].([]any)
		if len(rows) != 1 || rows[0].(object)["ticketId"] != ticketID {
			t.Fatal(filter)
		}
	}
	current = tool("read_ticket", object{"ticketId": ticketID})
	args := object{"ticketId": ticketID, "body": "new evidence", "ifMatch": current["etag"], "idempotencyKey": "supplement"}
	supplement := tool("supplement_ticket", args)
	if supplement["inputRevision"] != "i2" || tool("supplement_ticket", args)["receiptId"] != supplement["receiptId"] {
		t.Fatal("supplement replay")
	}
	call(412, "POST", ws+"/tickets/"+ticketID.(string)+"/supplements", api, "", current["etag"].(string), object{"body": "stale"})
	change("UPDATE source_bindings SET enabled=false WHERE kind='native'")
	call(404, "GET", ws+"/operations/"+created["operationId"].(string), api, "", "", nil)
	call(404, "POST", ws+"/tickets", api, "mcp", "", report)
	call(404, "POST", ws+"/public/sessions", "", "", "", nil)
	change("UPDATE source_bindings SET enabled=true WHERE kind='native'")
	concurrentCreate(t, h, ws+"/tickets", b)
	member := ws + "/members/" + user.(string)
	call(200, "GET", member, a, "", "", nil)
	call(200, "PUT", member, a, "", tag, object{"roles": []string{"viewer"}})
	call(401, "GET", ws+"/tickets", api, "", "", nil)
	call(404, "GET", ws+"/operations/"+created["operationId"].(string), b, "", "", nil)
	call(200, "GET", ws, a, "", "", nil)
	call(200, "PUT", ws, a, "", tag, object{"name": "Synthetic", "state": "active", "publicReporting": false})
	call(404, "GET", op, single, "", "", nil)
}

// Four simultaneous retries of one operation key must share one receipt.
func concurrentCreate(t *testing.T, h http.Handler, list, auth string) {
	t.Helper()
	key := id()
	results := make(chan string, 4)
	for range 4 {
		go func() {
			r := httptest.NewRequest("POST", "/api/v1"+list, bytes.NewBufferString(`{"summary":"parallel","description":"synthetic"}`))
			r.Header.Set("Authorization", "Bearer "+auth)
			r.Header.Set("Idempotency-Key", key)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var receipt struct{ OperationId string }
			if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil {
				results <- ""
				return
			}
			results <- receipt.OperationId
		}()
	}
	first := <-results
	for range 3 {
		if other := <-results; other == "" || other != first {
			t.Error("concurrent retry diverged")
		}
	}
}

func TestTicketControlFilter(t *testing.T) {
	v := url.Values{"control": {"awaiting_human"}, "awaitingHuman": {"false"}}
	got := ticketFilters(v)
	if got["control"] != "awaiting_human" || got["awaitingHuman"] != "false" {
		t.Fatal("lost independent filter")
	}
}

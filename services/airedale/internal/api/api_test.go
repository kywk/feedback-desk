package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestV07(t *testing.T) {
	if os.Getenv("AIREDALE_V07") != "1" {
		t.Skip("run sh internal/api/test.sh")
	}
	p, err := pgxpool.New(t.Context(), "host=127.0.0.1 user=airedale_app sslmode=disable dbname=airedale")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	account := func(name string) Account { return Account{Login: name, Password: token(), DisplayName: name} }
	a, b, c := account("admin"), account("alice"), account("bob")
	setup := Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "T", PublicReporting: true, Admin: a, Members: []Account{b, c, {DisplayName: "source", Service: true}}}
	init, err := Bootstrap(t.Context(), p, setup)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Bootstrap(t.Context(), p, setup); err == nil {
		t.Fatal("bootstrap repeated")
	}
	localStorage(t)
	handler, err := New(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	var tag string
	call := func(want int, method, path, auth, key, match string, body object) object {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		url := server.URL + "/api/v1" + path
		if path == "/mcp" {
			url = server.URL + path
		}
		r, err := http.NewRequest(method, url, &buf)
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if key == "" {
			key = id()
		}
		if method != "GET" && path != "/mcp" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		res, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		tag = res.Header.Get("ETag")
		if res.StatusCode != want || res.Header.Get("Cache-Control") != "no-store" || method == "GET" && want == 200 && tag == "" {
			t.Fatalf("%s %s got %d want %d", method, path, res.StatusCode, want)
		}
		if path == "/mcp" && want == 202 {
			if res.ContentLength != 0 {
				t.Fatal("notification body")
			}
			return nil
		}
		var out object
		if err = json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	get := func(path, auth string) object { t.Helper(); return call(200, "GET", path, auth, "", "", nil) }
	post := func(path, auth string, body object) object {
		t.Helper()
		return call(200, "POST", path, auth, "", "", body)
	}
	sign := func(x Account) string {
		return post("/auth/local", "", object{"login": x.Login, "password": x.Password})["accessToken"].(string)
	}
	admin, alice, bob := sign(a), sign(b), sign(c)
	w := "/workspaces/" + init["workspaceId"].(string)
	get("/workspaces", alice)
	get(w, admin)
	list := w + "/tickets"
	input := object{"summary": "synthetic", "description": "first", "labels": []string{"test"}}
	start := post(w+"/public/sessions", "", nil)["accessToken"].(string)
	pub := post(w+"/public/tickets", start, input)
	single := pub["ticketToken"].(string)
	path := list + "/" + pub["ticketId"].(string)
	get(path, single)
	call(409, "POST", w+"/public/tickets", start, "", "", input)
	call(401, "GET", list, single, "", "", nil)
	call(404, "GET", path, alice, "", "", nil)
	call(401, "PATCH", path, single, "", "", input)
	t.Log("public session consumed, single-ticket restriction")
	key := id()
	receipt := call(202, "POST", list, alice, key, "", input)
	if call(202, "POST", list, alice, key, "", input)["operationId"] != receipt["operationId"] {
		t.Fatal("receipt changed")
	}
	updated := object{"summary": "edited", "description": "second"}
	call(409, "POST", list, alice, key, "", updated)
	mine := list + "/" + receipt["resourceId"].(string)
	call(404, "GET", mine, bob, "", "", nil)
	call(401, "GET", mine, single, "", "", nil)
	if len(get(list+"?status=open&keyword=synthetic&unread=false", alice)["items"].([]any)) != 1 {
		t.Fatal("visibility")
	}
	page := get(list+"?limit=1", admin)
	get(list+"?cursor="+page["nextCursor"].(string), admin)
	old := get(mine, alice)
	etag := tag
	call(428, "PATCH", mine, alice, "", "", updated)
	key = id()
	call(200, "PATCH", mine, alice, key, etag, updated)
	call(200, "PATCH", mine, alice, key, etag, updated)
	call(412, "PATCH", mine, alice, "", etag, input)
	now := get(mine, alice)
	if now["version"] != "2" || now["latestActivityAt"] != old["latestActivityAt"] || now["description"] != "second" {
		t.Fatal("revision")
	}
	call(403, "DELETE", mine, alice, "", tag, nil)
	inspect := &request{ctx: t.Context(), org: init["organizationId"].(string), ws: init["workspaceId"].(string)}
	if err := transaction(inspect, p, func() {
		inspect.scope(id())
		original := inspect.one("SELECT payload FROM report_events WHERE report_id=$1 AND kind='ticket.created'", receipt["resourceId"])
		require(original["description"] == "first", 409)
	}); err != nil {
		t.Fatal("original lost", err)
	}
	t.Log("authenticated CRUD, isolation, pagination, replay and ETag")
	members := get(w+"/members", admin)["items"].([]any)
	byName := map[string]string{}
	for _, v := range members {
		m := v.(object)
		byName[m["displayName"].(string)] = m["memberId"].(string)
	}
	set := func(name, role, state string, want int) {
		t.Helper()
		path := w + "/members/" + byName[name]
		get(path, admin)
		call(want, "PUT", path, admin, "", tag, object{"roles": []string{role}, "state": state})
	}
	set("admin", "viewer", "active", 409)
	user := get("/auth/session", alice)["userId"]
	memberPath := w + "/members/" + byName["alice"]
	get(memberPath, admin)
	call(200, "PUT", memberPath, admin, "", tag, object{"roles": []string{"reporter", "developer"}, "state": "active"})
	if get(mine, alice)["reporterRef"] != user || get(mine, admin)["reporterRef"] != byName["alice"] {
		t.Fatal("session reporter identity")
	}
	for _, item := range get(list, alice)["items"].([]any) {
		row := item.(object)
		if (row["ticketId"] == receipt["resourceId"]) != (row["reporterRef"] == user) {
			t.Fatal("mixed role list ownership")
		}
	}
	call(403, "POST", path+"/acceptance", alice, "", "", object{"outcome": "resolved"})
	set("alice", "reporter", "active", 200)
	set("source", "viewer", "active", 200)
	grant := object{"memberId": byName["source"], "kind": "service", "scopes": []string{"changes:read", "tickets:read", "messages:write"}, "expiresAt": time.Now().Add(time.Hour)}
	key = id()
	issued := call(200, "POST", w+"/tokens", admin, key, "", grant)
	call(409, "POST", w+"/tokens", admin, key, "", grant)
	source := issued["accessToken"].(string)
	get(mine, source)
	call(403, "GET", w+"/changes", admin, "", "", nil)
	stream := get(w+"/changes", source)
	if len(stream["changes"].([]any)) != 3 {
		t.Fatal("stream")
	}
	get(mine, admin)
	etag = tag
	key = id()
	call(200, "DELETE", mine, admin, key, etag, nil)
	call(200, "DELETE", mine, admin, key, etag, nil)
	call(404, "GET", mine, admin, "", "", nil)
	delta := get(w+"/changes?cursor="+stream["nextCursor"].(string), source)
	if delta["changes"].([]any)[0].(object)["kind"] != "ticket.deleted" {
		t.Fatal("tombstone")
	}
	testConversation(t, server, &tag, call, w, path, admin, single, source, alice)
	testWorkflow(t, &tag, call, w, path, admin, single, source, alice, byName)
	direct := list + "/" + call(202, "POST", list, alice, "", "", input)["resourceId"].(string)
	get(direct, admin)
	call(202, "POST", direct+"/messages", admin, "", tag, object{"visibility": "public", "body": "reply"})
	unread := get(direct, alice)
	stale := tag
	call(200, "PUT", direct+"/read-position", alice, "", stale, object{"through": unread["latestActivityAt"]})
	if unread["unread"] != true || get(direct, alice)["unread"] != false || stale == tag {
		t.Fatal("read position must change strong version")
	}
	fresh := tag
	message := object{"visibility": "public", "body": "thanks"}
	call(412, "POST", direct+"/messages", alice, "", stale, message)
	call(202, "POST", direct+"/messages", alice, "", fresh, message)
	for _, outcome := range []string{"help", "unresolved", "resolved"} {
		get(direct, alice)
		want := 409
		if outcome == "resolved" {
			want = 202
		}
		call(want, "POST", direct+"/acceptance", alice, "", tag, object{"outcome": outcome})
	}
	if get(direct, alice)["status"] != "resolved" {
		t.Fatal("direct completion")
	}
	call(409, "POST", direct+"/acceptance", alice, "", tag, object{"outcome": "resolved"})
	get(w+"/tokens", admin)
	tok := w + "/tokens/" + issued["tokenId"].(string)
	get(tok, admin)
	call(200, "DELETE", tok, admin, "", tag, nil)
	call(401, "GET", path+"/messages", source, "", "", nil)
	call(401, "GET", path+"/attachments", source, "", "", nil)
	call(401, "GET", w+"/changes", source, "", "", nil)
	t.Log("last admin, service scope, cursor, tombstone and revocation")
	project := object{"name": "Second", "keyPrefix": "S", "slug": "second", "state": "active", "publicReporting": false}
	org := "/organizations/" + init["organizationId"].(string) + "/workspaces"
	key = id()
	second := call(200, "POST", org, admin, key, "", project)
	call(200, "POST", org, admin, key, "", project)
	other := "/workspaces/" + second["workspaceId"].(string)
	call(404, "GET", other, alice, "", "", nil)
	call(404, "POST", other+"/public/sessions", "", "", "", nil)
	get(other, admin)
	call(200, "PUT", other, admin, "", tag, project)
	candidate := other + "/members/" + init["memberIds"].([]string)[1]
	get(candidate, admin)
	call(200, "PUT", candidate, admin, "", tag, object{"roles": []string{"reporter"}, "state": "active"})
	get(other, alice)
	call(404, "GET", other+"/tickets/"+pub["ticketId"].(string), alice, "", "", nil)
	readOnly := post(w+"/tokens", alice, object{"kind": "cli", "scopes": []string{"tickets:read"}, "expiresAt": time.Now().Add(time.Hour)})["accessToken"].(string)
	get(list, readOnly)
	call(403, "POST", list, readOnly, "", "", input)
	call(401, "GET", other+"/tickets", readOnly, "", "", nil)
	call(401, "GET", w+"/tokens", readOnly, "", "", nil)
	concurrentCreate(t, handler, list, alice)
	set("alice", "reporter", "disabled", 200)
	call(401, "GET", list, readOnly, "", "", nil)
	t.Log("organization member grant, scoped CLI, concurrent replay and immediate revocation")
	call(404, "GET", list, alice, "", "", nil)
	get("/auth/session", bob)
	call(200, "DELETE", "/auth/session", bob, "", tag, nil)
	call(401, "GET", "/auth/session", bob, "", "", nil)
}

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

package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestNotificationWebhook(t *testing.T) {
	for _, raw := range []string{"http://example.invalid", "file:///etc", "https://user@example.invalid", "http://127.0.0.1.example.invalid"} {
		if validWebhookURL(raw) {
			t.Fatal("unsafe URL")
		}
	}
	key := token()
	t.Setenv("AIREDALE_WEBHOOK_KEY_fixture", key)
	var redirected atomic.Bool
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			redirected.Store(true)
			return
		}
		stamp := r.Header.Get("X-Timestamp")
		ts, err := time.Parse(time.RFC3339Nano, stamp)
		body, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write(append([]byte(stamp+"."), body...))
		if err != nil || time.Since(ts).Abs() > 5*time.Minute || r.Method != "POST" || !hmac.Equal([]byte(r.Header.Get("X-Signature")), []byte("sha256="+hex.EncodeToString(mac.Sum(nil)))) {
			t.Error("invalid signature")
		}
		if string(body) == "redirect" {
			http.Redirect(w, r, "/other", 307)
			return
		}
		w.WriteHeader(204)
	}))
	defer peer.Close()
	if !sendNotification(t.Context(), peer.URL, "fixture", []byte("{}")) || sendNotification(t.Context(), peer.URL, "fixture", []byte("redirect")) || redirected.Load() {
		t.Fatal("webhook delivery")
	}
}

// Both connections must point to the same disposable local fixture. Only the
// fixture owner provisions endpoints and advances the synthetic retry clock.
func TestNotificationPostgres(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("AIREDALE_NOTIFICATION_EMPTY_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated empty notification fixture")
	}
	pool := func(url string) *pgxpool.Pool {
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil || url == "" || cfg.ConnConfig.Host == "" || cfg.ConnConfig.Host[0] != '/' {
			t.Fatal("expected local PostgreSQL socket")
		}
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal("fixture pool")
		}
		t.Cleanup(p.Close)
		return p
	}
	p := pool(dsn)
	owner := pool(os.Getenv("AIREDALE_NOTIFICATION_FIXTURE_URL"))
	appDB, fixtureDB := p.Config().ConnConfig, owner.Config().ConnConfig
	if appDB.Host != fixtureDB.Host || appDB.Port != fixtureDB.Port || appDB.Database != fixtureDB.Database {
		t.Fatal("fixture mismatch")
	}
	alice := Account{Login: "alice", DisplayName: "Alice", Password: token()}
	bob := Account{Login: "bob", DisplayName: "Bob", Password: token()}
	init, err := bootstrap(ctx, p, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "U", Admin: Account{Login: "admin", DisplayName: "Admin", Password: token()}, Members: []Account{alice, bob}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	org, ws := init["organizationId"].(string), init["workspaceId"].(string)
	h := handler(p)
	var tag string
	call := func(want int, method, path, auth, key, match string, body object) object {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &buf)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		if key == "" {
			key = id()
		}
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		var out object
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("invalid response")
		}
		return out
	}
	login := func(a Account) string {
		auth := call(200, "POST", "/auth/local", "", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
		call(200, "GET", "/auth/session", auth, "", "", nil)
		return call(200, "POST", "/auth/session/workspace", auth, "", tag, object{"workspaceId": ws})["accessToken"].(string)
	}
	a, b := login(alice), login(bob)
	var hits, processed atomic.Int32
	var seen sync.Map
	bodies := make(chan string, 10)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var event object
		if json.Unmarshal(body, &event) != nil {
			t.Error("invalid webhook JSON")
			w.WriteHeader(400)
			return
		}
		if previous, exists := seen.LoadOrStore(event["eventId"], string(body)); !exists {
			processed.Add(1)
		} else if previous != string(body) {
			w.WriteHeader(409)
			return
		}
		bodies <- string(body)
		if hits.Add(1) <= 3 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer peer.Close()
	t.Setenv("AIREDALE_WEBHOOK_KEY_fixture", token())
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	ref := id()
	exec(`INSERT INTO notification_endpoints(organization_id,workspace_id,id,member_id,url,secret_ref,approved)
 SELECT w.organization_id,w.workspace_id,$1,w.id,$2,'fixture',true FROM workspace_members w
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id WHERE u.login='alice'`, ref, peer.URL)
	root := "/workspaces/" + ws
	base := root + "/subscriptions"
	input := object{"endpointRef": ref}
	call(404, "POST", base, a, "", "", input)
	exec("UPDATE notification_endpoints SET verified=true WHERE id=$1", ref)
	call(404, "POST", base, b, "", "", input)
	sub := call(202, "POST", base, a, "create", "", input)
	if call(202, "POST", base, a, "create", "", input)["subscriptionId"] != sub["subscriptionId"] {
		t.Fatal("duplicate subscription")
	}
	path := base + "/" + sub["subscriptionId"].(string)
	call(404, "GET", path, b, "", "", nil)
	list := path + "/notifications"
	ticket := func(auth, key string) string {
		return call(202, "POST", root+"/tickets", auth, key, "", object{"summary": "private", "description": "synthetic"})["ticketId"].(string)
	}
	ticket(b, "other")
	tid := ticket(a, "same")
	ticket(a, "same")
	q := &request{ctx: ctx, org: org, ws: ws}
	if err := transaction(q, p, func() {
		q.scope(id())
		q.enqueueNotifications(tid, 1, "ticket.created")
		q.enqueueNotifications(tid, 2, "draft.created")
	}); err != nil {
		t.Fatal(err)
	}
	items := func() []any { return call(200, "GET", list, a, "", "", nil)["items"].([]any) }
	rows := items()
	if len(rows) != 1 {
		t.Fatal("expected one visible event")
	}
	sources := asList(rows[0].(object)["sourceEventIds"])
	if len(sources) != 1 || !uuid7.MatchString(sources[0].(string)) {
		t.Fatal("missing source event")
	}
	eid := rows[0].(object)["eventId"].(string)
	stale := tag
	run := func() {
		t.Helper()
		if err := dispatchNotifications(ctx, p, org, ws); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		exec("UPDATE notifications SET next_attempt_at=now() WHERE id=$1", eid)
		run()
	}
	if items()[0].(object)["state"] != "quarantined" {
		t.Fatal("retry limit")
	}
	version := tag
	replay := list + "/" + eid + "/replay"
	reason := object{"reason": "synthetic"}
	call(412, "POST", replay, a, "retry", stale, reason)
	receipt := call(202, "POST", replay, a, "retry", version, reason)
	if call(202, "POST", replay, a, "retry", version, reason)["operationId"] != receipt["operationId"] {
		t.Fatal("duplicate replay")
	}
	call(409, "POST", replay, a, "retry", version, object{"reason": "changed"})
	op := root + "/operations/" + receipt["operationId"].(string)
	call(200, "GET", op, a, "", "", nil)
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- dispatchNotifications(ctx, p, org, ws) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	run()
	if hits.Load() != 4 || processed.Load() != 1 || items()[0].(object)["state"] != "delivered" {
		t.Fatal("unexpected delivery count")
	}
	first := <-bodies
	for range 3 {
		if <-bodies != first {
			t.Fatal("replay changed event")
		}
	}
	var payload object
	if json.Unmarshal([]byte(first), &payload) != nil || len(payload) != 5 || payload["eventId"] != eid || payload["ticketId"] != tid || payload["visibleRevision"] != "1" || payload["displayKey"] == nil || payload["occurredAt"] == nil {
		t.Fatal("invalid notification")
	}
	ticket(a, "endpoint")
	page := call(200, "GET", list+"?limit=1", a, "", "", nil)
	validator := tag
	last := call(200, "GET", list+"?cursor="+page["nextCursor"].(string), a, "", "", nil)
	if tag != validator || last["nextCursor"] != nil || len(last["items"].([]any)) != 1 {
		t.Fatal("invalid page validator")
	}
	exec("UPDATE notification_endpoints SET approved=false WHERE id=$1", ref)
	run()
	call(404, "GET", op, a, "", "", nil)
	exec("UPDATE notification_endpoints SET approved=true WHERE id=$1", ref)
	ticket(a, "source")
	exec("UPDATE source_bindings SET enabled=false WHERE workspace_id=$1", ws)
	run()
	exec("UPDATE source_bindings SET enabled=true WHERE workspace_id=$1", ws)
	ticket(a, "subscription")
	call(200, "GET", path, a, "", "", nil)
	revoked := call(202, "DELETE", path, a, "", tag, nil)
	run()
	call(200, "GET", root+"/operations/"+revoked["operationId"].(string), a, "", "", nil)
	call(404, "POST", replay, a, "retry", version, reason)
	user := call(200, "GET", "/auth/session", a, "", "", nil)["userId"]
	issued := call(200, "POST", root+"/tokens", a, "", "", object{"kind": "api", "scopes": []string{"tickets:read"}, "userId": user, "expiresAt": time.Now().Add(time.Hour)})
	raw := issued["accessToken"].(string)
	bound := call(202, "POST", base, raw, "", "", input)
	ticket(a, "token")
	boundList := base + "/" + bound["subscriptionId"].(string) + "/notifications"
	if len(call(200, "GET", boundList, raw, "", "", nil)["items"].([]any)) != 1 {
		t.Fatal("token subscription not queued")
	}
	exec("UPDATE api_tokens SET revoked_at=now() WHERE id=$1", issued["metadata"].(object)["tokenId"])
	run()
	call(401, "GET", boundList, raw, "", "", nil)
	call(404, "GET", boundList, a, "", "", nil)
	boundPath := base + "/" + bound["subscriptionId"].(string)
	call(200, "GET", boundPath, a, "", "", nil)
	call(202, "DELETE", boundPath, a, "", tag, nil)
	old := call(202, "POST", base, a, "", "", input)
	ticket(a, "membership")
	for _, state := range []string{"disabled", "active"} {
		exec("UPDATE workspace_members SET state=$1 WHERE id=(SELECT member_id FROM notification_endpoints WHERE id=$2)", state, ref)
	}
	run()
	a = login(alice)
	call(404, "GET", base+"/"+old["subscriptionId"].(string)+"/notifications", a, "", "", nil)
	if hits.Load() != 4 {
		t.Fatal("delivered after revocation")
	}
}

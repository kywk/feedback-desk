package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
)

const binding = "01940000-0000-7000-8000-000000000002"

var route = Route{binding, "gitlab", "https://site.invalid", "7", "worker", "ref", "synthetic", "pull", "ops"}

const issue = `{"object_kind":"issue","project":{"id":7},"object_attributes":{"id":101,"iid":1,"action":"open","updated_at":"2026-01-01T00:00:00Z","title":"private"}}`

func TestVerify(t *testing.T) {
	h := http.Header{}
	h.Set("X-Gitlab-Event", "Issue Hook")
	h.Set("X-Gitlab-Token", "wrong")
	if _, _, err := route.verify(h, []byte(issue)); err != unauth {
		t.Fatal("invalid GitLab token accepted")
	}
	h.Set("X-Gitlab-Token", route.Secret)
	for _, badBody := range []string{strings.Replace(issue, "7", "8", 1), strings.Replace(issue, "7", "7,\"id\":7", 1), strings.Replace(issue, "open", "push", 1)} {
		if _, _, e := route.verify(h, []byte(badBody)); e == nil {
			t.Fatal("invalid issue")
		}
	}
	h.Add("X-Gitlab-Token", route.Secret)
	if single(h) {
		t.Fatal("duplicate")
	}
	h.Set("X-Gitlab-Token", route.Secret)
	h.Set("X-Gitlab-Event", "Note Hook")
	note := `{"object_kind":"note","project":{"id":7},"object_attributes":{"id":2,"noteable_type":"Issue","updated_at":"2026-01-01T00:00:00Z"},"issue":{"id":1,"iid":3}}`
	if _, n, e := route.verify(h, []byte(note)); e != nil || n.Comment != "2" {
		t.Fatal(e)
	}
	if _, _, e := route.verify(h, []byte(strings.Replace(note, "Issue", "MergeRequest", 1))); e == nil {
		t.Fatal("MR")
	}
	r := route
	r.Provider = "jira"
	b := []byte(`{"webhookEvent":"comment_created","timestamp":1767225600000,"issue":{"id":"1","fields":{"project":{"id":7}}},"comment":{"id":4}}`)
	mac := hmac.New(sha256.New, []byte(r.Secret))
	mac.Write(b)
	h.Set("X-Hub-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	if _, n, e := r.verify(h, b); e != nil || n.Comment != "4" {
		t.Fatal(e)
	}
	if _, _, e := r.verify(h, append(b, ' ')); e != unauth {
		t.Fatal("raw signature")
	}
}
func TestFreshRelay(t *testing.T) {
	if len(os.Getenv("T13_FRESH")) != 64 {
		t.Skip("test-relay.sh")
	}
	t.Setenv("DB_MANIFEST", "../../db/manifest.json")
	ctx := t.Context()
	var handler http.Handler
	jira := Route{"01940000-0000-7000-8000-000000000004", "jira", route.Endpoint, "7", "jira-worker", "jira-ref", "jira-synthetic", "jira-pull", "jira-ops"}
	restart := func() {
		pool, e := pgxpool.New(ctx, "host=127.0.0.1 dbname=receiver user=receiver_app sslmode=disable port="+os.Getenv("T13_PORT"))
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(pool.Close)
		if e = platform.CheckSchema(ctx, pool); e != nil {
			t.Fatal(e)
		}
		handler, e = New(pool, []Route{route, jira})
		if e != nil {
			t.Fatal(e)
		}
	}
	restart()
	call := func(path, token, body, key, tag string, status int) (string, string) {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "https://test.invalid"+path, strings.NewReader(body))
		if strings.HasPrefix(path, "/webhooks/jira/") {
			mac := hmac.New(sha256.New, []byte(jira.Secret))
			mac.Write([]byte(token))
			req.Header.Set("X-Hub-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
			req.Header.Set("X-Atlassian-Webhook-Identifier", "event")
		} else if token == "" {
			req.Header.Set("X-Gitlab-Token", route.Secret)
			req.Header.Set("X-Gitlab-Event", "Issue Hook")
			req.Header.Set("X-Gitlab-Event-UUID", "event")
		} else {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		if tag != "" {
			req.Header.Set("If-Match", tag)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Header().Get("Cache-Control") != "no-store" || status == 200 && !strongTag.MatchString(w.Header().Get("ETag")) {
			t.Fatal("response headers")
		}
		if status >= 400 {
			var failure struct{ Code, Message, RequestID string }
			want := map[int]string{400: "bad_request", 401: "unauthenticated", 404: "hidden", 409: "conflict", 412: "stale", 413: "too_large", 422: "invalid", 428: "precondition_required"}[status]
			if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil {
				t.Fatal(err)
			}
			if status == 409 && failure.Code == "lease_lost" {
				want = "lease_lost"
			}
			if failure.Code != want || failure.Message == "" || !uuid(failure.RequestID) {
				t.Fatalf("want %s got %s", want, w.Body)
			}
		}
		if w.Code != status || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("want %d got %d %s", status, w.Code, w.Body)
		}
		return w.Body.String(), w.Header().Get("ETag")
	}
	hook := "/webhooks/gitlab/" + binding
	call(hook, "", strings.Repeat("x", limit+1), "", "", 413)
	call(hook, "", strings.Replace(issue, "open", "unknown", 1), "", "", 422)
	first, _ := call(hook, "", issue, "", "", 202)
	if second, _ := call(hook, "", issue, "", "", 202); first != second {
		t.Fatal("duplicate")
	}
	call(hook, "", issue+" ", "", "", 409)
	var receipt map[string]string
	json.Unmarshal([]byte(first), &receipt)
	list := "/api/v1/connections/" + binding + "/deliveries"
	one := list + "/" + receipt["resourceId"]
	call(one, "pull", "", "", "", 401)
	// The same event ID on another route must be independent and invisible here.
	jiraHook := "/webhooks/jira/" + jira.Binding
	signed := `{"webhookEvent":"comment_created","timestamp":1767225600000,"issue":{"id":"1","fields":{"project":{"id":7}}},"comment":{"id":4,"body":"private"}}`
	call(jiraHook, signed, signed+" ", "", "", 401)
	jiraResult, _ := call(jiraHook, signed, signed, "", "", 202)
	if jiraResult == first {
		t.Fatal("cross-route deduplication")
	}
	jiraList := strings.Replace(list, binding, jira.Binding, 1)
	call(jiraList, route.PullToken, "", "", "", 401)
	call(jiraList+"/"+receipt["resourceId"], jira.OpsToken, "", "", "", 404)
	if b, _ := call(jiraList, jira.PullToken, "", "", "", 200); !strings.Contains(b, `"commentId":"4"`) || strings.Contains(b, receipt["resourceId"]) {
		t.Fatal("route isolation")
	}
	call(list+"?limit=30", "pull", "", "", "", 400)
	_, tag := call(one, "ops", "", "", "", 200)
	q := `{"reason":"invalid_hint"}`
	call(one+"/quarantine", "ops", q, "q", "", 428)
	call(one+"/quarantine", "ops", q, "q", "W/"+tag, 400)
	for _, k := range []string{"", "bad key", strings.Repeat("x", 129)} {
		call(one+"/quarantine", "ops", q, k, tag, 400)
	}
	op, _ := call(one+"/quarantine", "ops", q, "q", tag, 202)
	restart()
	if saved, _ := call(one+"/quarantine", "ops", q, "q", tag, 202); op != saved {
		t.Fatal("operation replay")
	}
	if body, _ := call(list, "pull", "", "", "", 200); !strings.Contains(body, `"items":[]`) {
		t.Fatal("quarantine")
	}
	replay := `{"reason":"reviewed"}`
	call(one+"/replay", "ops", replay, "r", tag, 412)
	_, tag = call(one, "ops", "", "", "", 200)
	call(one+"/replay", "ops", replay, "r", tag, 202)
	req := httptest.NewRequest("GET", "https://test.invalid"+list, nil)
	h, _ := handler.(*http.ServeMux).Handler(req)
	h.(*server).lease = 300 * time.Millisecond
	body, _ := call(list, "pull", "", "", "", 200)
	getToken := func(body string) string {
		var list struct{ Items []struct{ LeaseToken string } }
		if json.Unmarshal([]byte(body), &list) != nil || len(list.Items) != 1 {
			t.Fatal("missing lease")
		}
		return list.Items[0].LeaseToken
	}
	token := getToken(body)
	if token == "" || !strings.Contains(body, receipt["resourceId"]) || !strings.Contains(body, `"eventId":"event"`) {
		t.Fatal("replay identity")
	}
	_, tag = call(one, "ops", "", "", "", 200)
	call(one+"/quarantine", "ops", q, "active", tag, 409)
	time.Sleep(330 * time.Millisecond)
	ack := `{"receiptId":"` + platform.NewID().String() + `","leaseToken":"` + token + `"}`
	if b, _ := call(one+"/ack", "pull", ack, "old", "", 409); !strings.Contains(b, `"code":"lease_lost"`) {
		t.Fatal("stale lease not rejected")
	}
	restart()
	body, _ = call(list, "pull", "", "", "", 200)
	if getToken(body) == token {
		t.Fatal("lease token reused")
	}
	if b, _ := call(one+"/ack", "pull", ack, "old", "", 409); !strings.Contains(b, `"code":"lease_lost"`) {
		t.Fatal("stale lease not rejected")
	}
	next := strings.Replace(ack, token, getToken(body), 1)
	a, _ := call(one+"/ack", "pull", next, "new", "", 202)
	restart()
	if b, _ := call(one+"/ack", "pull", next, "new", "", 202); a != b {
		t.Fatal("receipt")
	}
	call(one+"/ack", "ops", next, "new", "", 401)
	if b, _ := call(one+"/ack", "pull", ack, "new", "", 409); !strings.Contains(b, `"code":"conflict"`) {
		t.Fatal("operation key conflict")
	}
	if b, _ := call(list, "pull", "", "", "", 200); !strings.Contains(b, `"items":[]`) {
		t.Fatal("redelivery after ACK")
	}
}

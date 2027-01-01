package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestThreadPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	// The initial developer session predates the fixture's second workspace.
	f.dev = f.renew(f.dev, f.ws)
	card := f.add("Synthetic thread")
	path := card + "/thread"
	var org string
	if err := f.owner.QueryRow(t.Context(), "SELECT organization_id FROM workspaces WHERE id=$1", f.ws).Scan(&org); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	h := handlerWithClock(f.app, nil, func() time.Time { return now })
	var tag string
	requestV2 := func(want int, auth, url, key, match, last string, body object) *httptest.ResponseRecorder {
		t.Helper()
		var b bytes.Buffer
		method := "GET"
		if body != nil {
			method = "POST"
			if err := json.NewEncoder(&b).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "/api/v2"+url, &b)
		r.Header.Set("Authorization", "Bearer "+auth)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		if last != "" {
			r.Header.Set("Last-Event-ID", last)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d want %d", method, url, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		return w
	}
	call := func(want int, auth, url, key, match string, body object) object {
		t.Helper()
		w := requestV2(want, auth, url, key, match, "", body)
		var out object
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	events := "/organizations/" + org + "/me/events"
	stream := func(last string) (string, string) {
		t.Helper()
		w := requestV2(200, f.dev, events, "", "", last, nil)
		data := w.Body.String()
		if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || w.Header().Get("X-Accel-Buffering") != "no" || strings.Contains(data, "private-note") || strings.Contains(data, f.user) || strings.Contains(data, f.ws) {
			t.Fatal("unsafe event response")
		}
		var cursor string
		for _, line := range strings.Split(data, "\n") {
			if v, ok := strings.CutPrefix(line, "id: "); ok {
				cursor = v
			}
		}
		if cursor == "" {
			t.Fatal("missing cursor")
		}
		return cursor, data
	}
	call(403, f.reporter, path, "", "", nil)
	call(403, f.other, path, "", "", nil)
	head := call(200, f.dev, path, "", "", nil)
	initial := tag
	if len(head["entries"].([]any)) != 0 || !strongTag.MatchString(initial) {
		t.Fatal("initial thread")
	}
	before, _ := stream("")
	body := object{"visitId": head["visitId"], "body": "private-note", "includeThread": true}
	post := path + "/messages"
	call(403, f.viewer, post, "first", initial, body)
	call(428, f.dev, post, "first", "", body)
	body["visibility"] = "public"
	call(400, f.dev, post, "first", initial, body)
	delete(body, "visibility")
	ref := object{"annotationId": id(), "revision": 1, "artifactId": id(), "artifactRevision": 1}
	body["annotationRefs"] = []any{ref, ref}
	call(400, f.dev, post, "first", initial, body)
	delete(body, "annotationRefs")
	body["visitId"] = id()
	call(412, f.dev, post, "first", initial, body)
	body["visitId"] = head["visitId"]
	body["replyTo"] = id()
	call(422, f.dev, post, "first", initial, body)
	delete(body, "replyTo")
	baseline := f.counts()
	f.interruptOutbox()
	call(503, f.dev, post, "first", initial, body)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if f.counts() != baseline {
		t.Fatal("partial commit")
	}
	first := call(201, f.dev, post, "first", initial, body)
	if len(first["thread"].(object)["entries"].([]any)) != 1 {
		t.Fatal("missing thread")
	}
	counts := f.counts()
	if counts != [5]int{baseline[0], baseline[1], baseline[2] + 1, baseline[3] + 1, baseline[4] + 1} {
		t.Fatal("unexpected effects")
	}
	after, data := stream(before)
	if !strings.Contains(data, "event: invalidate") || !strings.Contains(data, `"resource":"thread"`) {
		t.Fatal("missing invalidation")
	}
	if _, data = stream(after); strings.Contains(data, "event: invalidate") {
		t.Fatal("duplicate invalidation")
	}
	requestV2(409, f.viewer, events, "", "", after, nil)
	requestV2(400, f.dev, events+"?access_token=invalid", "", "", "", nil)
	now = now.Add(25 * time.Hour)
	requestV2(410, f.dev, events, "", "", after, nil)
	now = now.Add(-25 * time.Hour)
	receipt := first["receipt"].(object)
	follow := f.path + "/operations/" + receipt["operationId"].(string) + "/follow-up"
	got := call(200, f.dev, follow, "", "", nil)
	if got["receiptId"] != receipt["receiptId"] || got["routeState"] != "recorded" || got["acceptanceReceiptId"] != nil || !strongTag.MatchString(tag) {
		t.Fatal("false acceptance")
	}
	call(404, f.viewer, follow, "", "", nil)
	reply := object{"visitId": head["visitId"], "body": "reply", "replyTo": first["entryId"]}
	call(409, f.dev, post, "first", initial, reply)
	call(412, f.dev, post, "second", initial, reply)
	call(200, f.dev, path, "", "", nil)
	second := call(201, f.dev, post, "second", tag, reply)
	latest := call(200, f.dev, path+"?limit=1", "", "", nil)
	current := tag
	if latest["entries"].([]any)[0].(object)["entryId"] != second["entryId"] {
		t.Fatal("wrong tail")
	}
	history := path + "?before=" + latest["nextCursor"].(string)
	call(400, f.viewer, history, "", "", nil)
	older := call(200, f.dev, history, "", "", nil)
	if older["nextCursor"] != nil || older["entries"].([]any)[0].(object)["entryId"] != first["entryId"] {
		t.Fatal("wrong history")
	}
	call(412, f.dev, post, "third", tag, reply)
	call(201, f.dev, post, "third", current, reply)
	if hash(call(200, f.dev, history, "", "", nil)) != hash(older) {
		t.Fatal("history shifted")
	}
	counts = f.counts()
	replay := call(201, f.dev, post, "first", initial, body)
	if f.counts() != counts || hash(replay["receipt"]) != hash(receipt) || len(replay["thread"].(object)["entries"].([]any)) != 3 {
		t.Fatal("replay did not use live projection")
	}
	f.sql("UPDATE source_bindings SET enabled=false WHERE workspace_id=$1 AND kind='native'", f.ws)
	requestV2(409, f.dev, events, "", "", after, nil)
	call(404, f.dev, path, "", "", nil)
	call(404, f.dev, follow, "", "", nil)
	call(404, f.dev, post, "first", initial, body)
}

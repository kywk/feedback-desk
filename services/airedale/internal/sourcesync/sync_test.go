package sourcesync

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"airedale/internal/tracker"
)

func TestSourceSyncBoundary(t *testing.T) {
	start := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	mark := start.Add(time.Hour)
	if boundary(start, nil, false) != start || boundary(start, &mark, true) != start || boundary(start, &mark, false) != mark.Add(-5*time.Minute) {
		t.Fatal("invalid resume boundary")
	}
	early := start.Add(time.Second)
	if boundary(start, &early, false) != start {
		t.Fatal("overlap crossed activation")
	}
}

func TestSourceSyncReplay(t *testing.T) {
	now := time.Now().UTC()
	i := tracker.Issue{ID: "42", Title: "synthetic", UpdatedAt: now, Messages: []tracker.Message{{ID: "3", Body: "synthetic", UpdatedAt: now}}}
	s := summarize(i, nil)
	data, err := json.Marshal(s)
	var restart snapshot
	if err != nil || json.Unmarshal(data, &restart) != nil || len(differences(restart, s, false, false)) != 0 {
		t.Fatal("replay changed input")
	}
	i.Messages = append(i.Messages, tracker.Message{ID: "4", Body: "synthetic echo"})
	i.UpdatedAt = now.Add(time.Second)
	if got := summarize(i, map[string]bool{"4": true}); got.Input != restart.Input {
		t.Fatal("echo changed input")
	}
	i.Messages[0].Body = "edited"
	changed := summarize(i, nil)
	if !slices.Equal(differences(s, changed, false, false), []change{{"ticket.updated", ""}, {"comment.updated", "3"}, {"comment.created", "4"}}) {
		t.Fatal("comment diff")
	}
	if !slices.Contains(differences(changed, s, true, false), change{"comment.deleted", "4"}) {
		t.Fatal("missing deletion")
	}
	if differences(s, s, true, false)[0].kind != "ticket.closed" || differences(s, s, false, true)[0].kind != "ticket.reopened" {
		t.Fatal("source lifecycle")
	}
}

func TestSourceSyncCommand(t *testing.T) {
	var cfg settings
	cfg.Trigger.Kind, cfg.Trigger.Value = "command", "/analyze"
	i := tracker.Issue{Messages: []tracker.Message{{ID: "1", Body: "/analyze"}}}
	changes := []change{{"comment.created", "1"}}
	if !cfg.triggers(i, changes) || cfg.triggers(i, []change{{"ticket.updated", ""}}) {
		t.Fatal("command must be new")
	}
	i.Messages[0].Formatted = true
	if cfg.triggers(i, changes) {
		t.Fatal("quoted command")
	}
	cfg.Trigger.Kind = "automatic"
	i.Closed = true
	if cfg.triggers(i, changes) {
		t.Fatal("closed issue")
	}
}

func TestSourceSyncHints(t *testing.T) {
	now := time.Now().UTC()
	i := tracker.Issue{ID: "12", CreatedAt: now.Add(-time.Minute), UpdatedAt: now}
	h := hint{ExternalID: "12", Kind: "issue", ChangeRef: "ticket.closed", OccurredAt: now}
	if h.matches("gitlab", i) {
		t.Fatal("fabricated close")
	}
	h.OccurredAt = i.CreatedAt
	if !h.matches("gitlab", i) {
		t.Fatal("older close must reconcile latest")
	}
	h.ChangeRef = "created-" + i.CreatedAt.Format(time.RFC3339Nano)
	if !h.matches("jira", i) {
		t.Fatal("jira create")
	}
	h.ExternalID = "13"
	if h.matches("jira", i) {
		t.Fatal("wrong issue")
	}
}

func TestSourceSyncACK(t *testing.T) {
	rid := id()
	d := delivery{DeliveryID: id(), LeaseToken: "first", LeaseUntil: time.Now().Add(time.Minute)}
	var keys, bodies []string
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer synthetic" || r.Method != "POST" || r.URL.Path != "/"+d.DeliveryID+"/ack" {
			t.Error("wrong target")
		}
		data, _ := io.ReadAll(r.Body)
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		bodies = append(bodies, string(data))
		if len(keys) == 1 {
			w.Header().Set("Content-Length", "12")
			w.WriteHeader(202)
			return
		}
		w.WriteHeader(202)
	}))
	defer server.Close()
	r := receiver{server.Client(), server.URL, "synthetic"}
	if err := r.ack(t.Context(), d, rid); err != nil {
		t.Fatal(err)
	}
	d.LeaseToken = "second"
	if err := r.ack(t.Context(), d, rid); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[2] == keys[0] || bodies[0] != bodies[1] {
		t.Fatal("unsafe retry")
	}
	for _, body := range bodies {
		var m map[string]string
		if json.Unmarshal([]byte(body), &m) != nil || m["receiptId"] != rid || len(m) != 2 {
			t.Fatal("unstable receipt")
		}
	}
}

package jira

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"collie/internal/intake"
	"collie/internal/source"
	"collie/internal/source/native"
)

const (
	bindingID = "01900000-0000-7000-8000-000000000001"
	secretID  = "01900000-0000-7000-8000-000000000002"
	op        = "01900000-0000-7000-8000-000000000003"
)

type fixture struct {
	sync.Mutex
	*Adapter
	grant  Grant
	now    string
	mode   string
	writes []string
	saved  json.RawMessage
}

func setup(t *testing.T, deployment string) *fixture {
	t.Helper()
	f := &fixture{now: revision(time.Now().UTC().Add(-time.Second).Truncate(time.Millisecond))}
	server := httptest.NewTLSServer(f)
	t.Cleanup(server.Close)
	r := native.Route{Binding: bindingID, Provider: "jira", Deployment: deployment, Endpoint: server.URL + "/jira", Project: "DEMO", VerifySecretRef: secretID}
	ref := source.Reference{Kind: "jira", Connection: "synthetic", Project: r.Project, Endpoint: r.Endpoint, Actor: "agent", ExternalID: "101"}
	f.grant = Grant{Binding: source.Binding{Reference: ref, Trigger: "label", Value: "ai", Epoch: 1, Staff: true}, Authorization: "Bearer synthetic", ServiceActor: "bot", Permissions: Permissions{Level: "read"}, DoneStatuses: []string{"9"}}
	var e error
	f.Adapter, e = New(server.Client(), r, Policy{
		Access: func(_ context.Context, id string, ref source.Reference, action string) (Grant, error) {
			g := f.grant
			g.Binding.ExternalID = ref.ExternalID
			if id != bindingID || ref != g.Binding.Reference {
				return Grant{}, source.Hidden
			}
			return g, nil
		},
		Secret: func(context.Context, native.Route) ([]byte, error) { return []byte("synthetic"), nil },
		Trigger: func(_ context.Context, _ source.Binding, c source.Change, actor string) (bool, error) {
			return actor == "user" && c.CommentID != "666", nil
		},
		Release: func(_ context.Context, _ source.Binding, m Mutation) error {
			if m.Body != "approved" && m.Field == "" && m.Transition == "" {
				return source.Hidden
			}
			return nil
		},
	})
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func (f *fixture) set(mode string) { f.Lock(); defer f.Unlock(); f.mode = mode }
func (f *fixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.Lock()
	defer f.Unlock()
	cloud := f.route.Deployment == Cloud
	prefix, search := "/jira/rest/api/2", "/search"
	if cloud {
		prefix, search = "/jira/rest/api/3", "/search/jql"
	}
	if !strings.HasPrefix(r.URL.Path, prefix) || r.Header.Get("Authorization") != "Bearer synthetic" {
		http.Error(w, "", 403)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if r.Method != "GET" {
		raw, _ := io.ReadAll(r.Body)
		f.writes = append(f.writes, r.Method+" "+path+" "+string(raw))
		if path == "/issue/101/comment" {
			var payload struct{ Body json.RawMessage }
			json.Unmarshal(raw, &payload)
			f.saved = payload.Body
			if f.mode == "disconnect" {
				panic(http.ErrAbortHandler)
			}
			fmt.Fprint(w, `{"id":"88"}`)
			return
		}
		w.WriteHeader(204)
		return
	}
	switch path {
	case "/myself":
		if f.mode == "offline" {
			http.Error(w, "synthetic", 503)
			return
		}
		fmt.Fprint(w, `{"accountId":"agent","key":"agent","active":true}`)
	case search:
		q := r.URL.Query().Get("jql")
		if !strings.Contains(q, `project = "DEMO"`) {
			w.WriteHeader(400)
			return
		}
		if f.mode == "miss" && strings.Contains(q, "priority = High") {
			fmt.Fprint(w, `{"issues":[],"startAt":0,"total":0,"isLast":true}`)
			return
		}
		if r.URL.Query().Get("fields") == "project,updated" {
			if q != `project = "DEMO" AND id = 101 AND (priority = High) ORDER BY id ASC` {
				w.WriteHeader(400)
				return
			}
			id, project, updated := "101", "DEMO", f.now
			switch f.mode {
			case "wrong-id":
				id = "102"
			case "wrong-project":
				project = "OTHER"
			case "stale-index":
				updated = "2025-01-02T00:00:00Z"
			case "missing-proof":
				updated = ""
			case "warning":
				fmt.Fprint(w, `{"issues":[],"startAt":0,"total":0,"isLast":true,"warningMessages":["invalid"]}`)
				return
			}
			fmt.Fprintf(w, `{"issues":[{"id":%q,"fields":{"project":{"key":%q},"updated":%q}}],"startAt":0,"total":1,"isLast":true}`, id, project, updated)
			return
		}
		fmt.Fprint(w, `{"issues":[{"id":"101"}],"startAt":0,"total":1,"isLast":true}`)
	case "/issue/101":
		project, status := "DEMO", "new"
		if f.mode == "moved" {
			project = "OTHER"
		}
		if f.mode == "closed" {
			status = "done"
		}
		updated := f.now
		if f.mode == "changed" {
			updated = revision(date(f.now).Add(time.Second))
		}
		history := "[]"
		if f.mode == "reopened" || f.mode == "closed" {
			history = fmt.Sprintf(`[{"id":"55","created":%q,"author":{"key":"user","accountId":"user"},"items":[{"field":"status","from":"9","to":"1"}]}]`, f.now)
		}
		fmt.Fprintf(w, `{"id":"101","key":"NEW-11","fields":{"project":{"key":%q},"summary":"Example","description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ok"}]}]},"created":"2025-01-01T00:00:00.000+0000","updated":%q,"creator":{"accountId":"user","key":"user"},"reporter":{"accountId":"user","key":"user"},"status":{"name":"Ready","statusCategory":{"key":%q}},"labels":["ai"],"components":[{"name":"backend"}]},"changelog":{"histories":%s}}`, project, updated, status, history)
	case "/issue/101/comment":
		actor := "user"
		if f.mode == "echo" {
			actor = "bot"
		}
		if f.mode == "denied" {
			actor = "outsider"
		}
		if f.mode == "restricted" {
			fmt.Fprint(w, `{"startAt":0,"total":1,"comments":[{"id":"103","visibility":{"type":"role"}}]}`)
			return
		}
		body := `"/analyze"`
		if f.mode == "extra" {
			body = `"/analyze extra"`
		}
		if f.saved != nil {
			fmt.Fprintf(w, `{"startAt":0,"total":1,"comments":[{"id":"88","author":{"accountId":"agent","key":"agent"},"created":%q,"updated":%q,"body":%s}]}`, f.now, f.now, f.saved)
			return
		}
		fmt.Fprintf(w, `{"startAt":0,"total":1,"comments":[{"id":"103","author":{"accountId":%q,"key":%q},"created":%q,"updated":%q,"body":%s}]}`, actor, actor, f.now, f.now, body)
	case "/issue/101/transitions":
		fmt.Fprint(w, `{"transitions":[{"id":"7"}]}`)
	case "/issue/101/editmeta":
		fmt.Fprint(w, `{"fields":{"summary":{"operations":["set"]},"comment":{"operations":["set"]}}}`)
	case "/mypermissions":
		fmt.Fprintf(w, `{"permissions":{"BROWSE_PROJECTS":{"havePermission":true},"ADD_COMMENTS":{"havePermission":%t},"EDIT_ISSUES":{"havePermission":true},"TRANSITION_ISSUES":{"havePermission":true}}}`, f.mode != "revoked")
	default:
		http.NotFound(w, r)
	}
}

func signed(raw []byte) http.Header {
	mac := hmac.New(sha256.New, []byte("synthetic"))
	mac.Write(raw)
	h := http.Header{}
	h.Set("X-Hub-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	h.Set("X-Atlassian-Webhook-Identifier", "cloud-id")
	return h
}
func TestV11(t *testing.T) {
	for _, deployment := range []string{Cloud, DataCenter} {
		t.Run(deployment, func(t *testing.T) {
			f := setup(t, deployment)
			ctx := t.Context()
			raw := fmt.Appendf(nil, `{"webhookEvent":"comment_created","issue":{"id":101},"comment":{"id":"103","updated":%q}}`, f.now)
			h := signed(raw)
			id, hint, e := f.Verify(ctx, f.route, h, raw)
			if e != nil || (deployment == Cloud) != (id == "cloud-id") {
				t.Fatal(id, e)
			}
			b := f.grant.Binding
			data, yes, e := f.Resolve(ctx, b, id, hint)
			change, err := intake.Notification(data, bindingID)
			if e != nil || err != nil || !yes || change.EventID != id || change.CommentID != "103" {
				t.Fatal(change, yes, e, err)
			}
			ref := b.Reference
			ref.ExternalID = ""
			events, cursor, e := f.Poll(ctx, ref, "")
			if e != nil || len(events) != 2 || events[0].Authorized || !events[1].Authorized || events[1].Change.SourceRevision != change.SourceRevision || cursor == "" {
				t.Fatal(events, e)
			}
			p, e := f.Changes(ctx, ref, cursor)
			if e != nil || len(p.Changes) != 1 || p.Changes[0] != events[1].Change || p.NextCursor == cursor {
				t.Fatal(p, e)
			}
			if _, _, e = f.Verify(ctx, f.route, h, append(raw, ' ')); e == nil {
				t.Fatal("tampered")
			}
			h.Add("X-Hub-Signature", "duplicate")
			if _, _, e = f.Verify(ctx, f.route, h, raw); e == nil {
				t.Fatal("duplicate")
			}
			route := f.route
			route.Binding = secretID
			if _, _, e = f.Verify(ctx, route, signed(raw), raw); e == nil {
				t.Fatal("wrong binding")
			}
			dup := append([]byte(`{"issue":{},`), raw[1:]...)
			if _, _, e = f.Verify(ctx, f.route, signed(dup), dup); e == nil {
				t.Fatal("duplicate JSON")
			}
			hint.OccurredAt = hint.OccurredAt.Add(-time.Second)
			hint.ChangeRef = "created-" + revision(hint.OccurredAt)
			if _, _, e = f.Resolve(ctx, b, id, hint); e == nil {
				t.Fatal("rebound")
			}
			for _, mode := range []string{"offline", "moved"} {
				f.set(mode)
				if page, e := f.Changes(ctx, ref, cursor); e == nil || page.NextCursor != "" {
					t.Fatal(mode, page, e)
				}
			}
		})
	}
}

func TestV12Triggers(t *testing.T) {
	for _, deployment := range []string{Cloud, DataCenter} {
		t.Run(deployment, func(t *testing.T) {
			f := setup(t, deployment)
			ctx := t.Context()
			b := &f.grant.Binding
			hint := native.Hint{ExternalID: "101", Kind: "comment", CommentID: "103", OccurredAt: date(f.now), ChangeRef: "created-" + f.now}
			for _, tc := range []struct {
				trigger, mode string
				want          bool
			}{
				{"command", "", true}, {"command", "extra", false}, {"command", "denied", false}, {"automatic", "echo", false}, {"manual", "", false}, {"automatic", "", true}, {"automatic", "closed", false}, {"automatic", "miss", false}, {"automatic", "history", false}, {"automatic", "filtered", false},
			} {
				b.Trigger = tc.trigger
				b.Value = "/analyze"
				b.Filters = nil
				b.Enabled = time.Time{}
				f.set(tc.mode)
				switch tc.mode {
				case "miss":
					b.Filters = map[string]any{"query": "priority = High"}
				case "filtered":
					b.Filters = map[string]any{"components": []any{"mobile"}}
				case "history":
					b.Enabled = time.Now()
				}
				data, ok, e := f.Resolve(ctx, *b, "event", hint)
				c, err := intake.Notification(data, bindingID)
				if e != nil || err != nil || ok != tc.want || (c.Kind == "analysis.requested") != (tc.want && tc.trigger == "command") {
					t.Fatal(tc, c, ok, e, err)
				}
			}
			f.set("restricted")
			if _, _, e := f.Resolve(ctx, *b, "event", hint); e == nil {
				t.Fatal("restricted")
			}
			b.Filters = nil
			hint.Kind = "issue"
			hint.CommentID = ""
			hint.ChangeRef = "updated-" + f.now
			for mode, want := range map[string]string{"reopened": "ticket.reopened", "closed": "ticket.closed"} {
				f.set(mode)
				raw, _, e := f.Resolve(ctx, *b, "issue", hint)
				c, err := intake.Notification(raw, bindingID)
				if e != nil || err != nil || c.Kind != want {
					t.Fatal(c, e, err)
				}
			}
		})
	}
}

func TestV12Writes(t *testing.T) {
	for _, deployment := range []string{Cloud, DataCenter} {
		t.Run(deployment, func(t *testing.T) {
			f := setup(t, deployment)
			ctx := t.Context()
			m := source.Comment{Reference: f.grant.Binding.Reference, Staff: true, Operation: op, Body: "approved", Version: f.now}
			field := m
			field.Body = ""
			val := json.RawMessage(`"safe"`)
			for i, l := range []string{"read", "comment", "update", "transition"} {
				f.grant.Permissions = Permissions{l, []string{"summary", "comment", "missing"}, []string{"7", "8"}}
				h, e := f.Probe(ctx, m.Reference)
				if e != nil || h.Effective.Level != l {
					t.Fatal(h, e)
				}
				id, e := f.Post(ctx, m)
				if (e == nil) != (i >= 1) || i >= 1 && id != "88" {
					t.Fatal(l, id, e)
				}
				if e = f.Update(ctx, field, "summary", val); (e == nil) != (i >= 2) {
					t.Fatal(l, e)
				}
				if e = f.Transition(ctx, field, "7"); (e == nil) != (i == 3) {
					t.Fatal(l, e)
				}
				if f.Update(ctx, field, "comment", val) == nil || f.Update(ctx, field, "missing", val) == nil || f.Transition(ctx, field, "8") == nil {
					t.Fatal("cap exceeded")
				}
			}
			for _, mode := range []string{"revoked", "closed", "stale", "private"} {
				f.set(mode)
				bad := m
				if mode == "stale" {
					bad.Version = "old"
				}
				if mode == "private" {
					bad.Body = "internal"
				}
				if _, e := f.Post(ctx, bad); !errors.Is(e, source.Hidden) {
					t.Fatal(mode, e)
				}
			}
			f.set("disconnect")
			if _, e := f.Post(ctx, m); !errors.Is(e, source.Unknown) {
				t.Fatal(e)
			}
			if id, e := f.Lookup(ctx, m); e != nil || id != "88" {
				t.Fatal(id, e)
			}
			f.Lock()
			defer f.Unlock()
			if len(f.writes) != 7 || !strings.Contains(f.writes[0], marker) || strings.Contains(f.writes[0], `"type":"doc"`) != (deployment == Cloud) || !strings.Contains(f.writes[2], `PUT /issue/101 {"fields":{"summary":"safe"}}`) || !strings.Contains(f.writes[5], `{"transition":{"id":"7"}}`) {
				t.Fatal(f.writes)
			}
		})
	}
}

func TestWebhookKinds(t *testing.T) {
	f := setup(t, Cloud)
	for _, kind := range []string{"jira:issue_created", "jira:issue_updated", "jira:issue_deleted", "comment_created", "comment_updated", "comment_deleted", "other"} {
		raw := fmt.Appendf(nil, `{"webhookEvent":%q,"issue":{"id":"101"},"timestamp":1767225600000,"comment":{"id":103}}`, kind)
		headers := signed(raw)
		headers.Del("X-Atlassian-Webhook-Identifier")
		id, h, e := f.Verify(t.Context(), f.route, headers, raw)
		if kind == "other" {
			if e == nil {
				t.Fatal(kind)
			}
			continue
		}
		if e != nil || id == "" || h.ExternalID != "101" || h.OccurredAt.UnixMilli() != 1767225600000 || strings.HasPrefix(kind, "comment") != (h.CommentID == "103") {
			t.Fatal(kind, id, h, e)
		}
		if strings.HasSuffix(kind, "deleted") {
			if _, _, e = f.Resolve(t.Context(), f.grant.Binding, id, h); e == nil {
				t.Fatal("unverified deletion")
			}
		}
	}
}

func TestReadAndFence(t *testing.T) {
	f := setup(t, DataCenter)
	ref := f.grant.Binding.Reference
	snapshot, e := f.Read(t.Context(), ref)
	if e != nil || snapshot.TicketID != "101" || snapshot.Description != "ok" || !snapshot.Writable() {
		t.Fatal(snapshot, e)
	}
	f.grant.Permissions = Permissions{Level: "comment"}
	access := f.policy.Access
	calls := 0
	f.policy.Access = func(ctx context.Context, id string, ref source.Reference, action string) (Grant, error) {
		calls++
		if calls == 2 {
			f.grant.Binding.Epoch++
		}
		return access(ctx, id, ref, action)
	}
	if _, e = f.Post(t.Context(), source.Comment{Reference: ref, Staff: true, Operation: op, Version: f.now, Body: "approved"}); !errors.Is(e, source.Hidden) {
		t.Fatal(e)
	}
	f.Lock()
	defer f.Unlock()
	if len(f.writes) > 0 {
		t.Fatal("epoch fence")
	}
}

func TestExactCommand(t *testing.T) {
	for _, kind := range []string{"paragraph", "blockquote", "codeBlock"} {
		raw := fmt.Appendf(nil, `{"type":"doc","content":[{"type":%q,"content":[{"type":"text","text":"/run"}]}]}`, kind)
		if (commandText(raw) == "/run") != (kind == "paragraph") {
			t.Fatal(kind)
		}
	}
}

func TestMatchesQuery(t *testing.T) {
	for _, deployment := range []string{Cloud, DataCenter} {
		t.Run(deployment, func(t *testing.T) {
			f := setup(t, deployment)
			ctx := t.Context()
			const query = "priority = High"
			f.grant.Binding.Filters = map[string]any{"query": query}
			b := f.grant.Binding
			snapshot, err := f.Read(ctx, b.Reference)
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []string{"", "miss", "wrong-id", "wrong-project", "stale-index", "missing-proof", "changed", "moved", "warning", "offline"} {
				f.set(mode)
				ok, err := f.MatchesQuery(ctx, b, snapshot, query)
				if ok != (mode == "") || (err == nil) != (mode == "" || mode == "miss") {
					t.Fatalf("mode %q matched %v err %v", mode, ok, err)
				}
			}
			f.set("")
			deny := func(b source.Binding, r source.Snapshot, q string) {
				t.Helper()
				if ok, err := f.MatchesQuery(ctx, b, r, q); ok || err == nil {
					t.Fatal("accepted unproven query", q)
				}
			}
			deny(b, snapshot, "priority = Low")
			deny(b, source.Snapshot{TicketID: "102", Version: snapshot.Version}, query)
			deny(b, source.Snapshot{TicketID: "101", Version: "old"}, query)
			other := b
			other.Endpoint += "/other"
			deny(other, snapshot, query)
			other = b
			other.Actor = "unknown"
			deny(other, snapshot, query)
			other = b
			other.Epoch++
			deny(other, snapshot, query)
			access := f.policy.Access
			calls := 0
			f.policy.Access = func(ctx context.Context, id string, r source.Reference, action string) (Grant, error) {
				calls++
				if calls == 2 {
					return Grant{}, source.Hidden
				}
				return access(ctx, id, r, action)
			}
			deny(b, snapshot, query)
			if calls != 2 {
				t.Fatal("missing recheck")
			}
		})
	}
}

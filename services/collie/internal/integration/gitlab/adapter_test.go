package gitlab

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"collie/internal/intake"
	"collie/internal/source"
	"collie/internal/source/native"
)

const bindingID = "01900000-0000-7000-8000-000000000015"
const when = "2026-01-01T00:00:00Z"
const issueHook = `{"object_kind":"issue","project":{"id":7},"object_attributes":{"id":"101","iid":1,"action":"reopen","updated_at":"` + when + `"}}`
const noteHook = `{"object_kind":"note","project":{"id":"7"},"issue":{"id":101,"iid":1},"object_attributes":{"id":103,"noteable_type":"Issue","updated_at":"` + when + `"}}`

type fixture struct {
	*Adapter
	Session
	Decision
	srv                                   *httptest.Server
	internal, confidential, lost, blocked bool
	denyRead                              bool
	hitOverride                           map[string]any
	body, author, state                   string
	writes                                int
}

func (f *fixture) Secret(context.Context, native.Route) (string, error) { return "synthetic", nil }
func (f *fixture) Resolve(_ context.Context, _ native.Route, r source.Reference) (Session, error) {
	s := f.Session
	s.Binding.ExternalID = r.ExternalID
	return s, nil
}
func (f *fixture) Check(_ context.Context, _ source.Binding, c Check) (Decision, error) {
	if f.denyRead || f.blocked && c.Action != "read" {
		return Decision{}, source.Hidden
	}
	return f.Decision, nil
}

type local struct {
	base *url.URL
	rt   http.RoundTripper
}

func (l local) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.URL.Host = l.base.Host
	r.Host = l.base.Host
	return l.rt.RoundTrip(r)
}
func setup(t *testing.T, cloud bool) *fixture {
	f := &fixture{author: "8", body: "/analyze", state: "opened"}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	client := f.srv.Client()
	u, _ := url.Parse(f.srv.URL)
	client.Transport = local{u, client.Transport}
	r := native.Route{Provider: "gitlab", Project: "7", Endpoint: f.srv.URL, Deployment: "gitlab_self_managed", Binding: bindingID, VerifySecretRef: "01900000-0000-7000-8000-000000000016"}
	if cloud {
		r.Endpoint = "https://gitlab.com"
		r.Deployment = "gitlab_com"
	}
	rights := Capabilities{"transition", []string{"title"}, []string{"close", "reopen"}}
	f.Session = Session{Binding: source.Binding{Reference: source.Reference{Kind: "gitlab", Connection: "01900000-0000-7000-8000-000000000017", Actor: "9", Endpoint: r.Endpoint, Project: "7", ExternalID: "101"}, Staff: true, Trigger: "label", Value: "ai", Enabled: time.Unix(1, 0)}, Token: "fixture", ServiceID: "9", Rights: rights}
	f.Decision = Decision{Editor: "8", Trigger: true, Rights: rights}
	a, e := New(client, r, f)
	if e != nil {
		t.Fatal(e)
	}
	f.Adapter = a
	return f
}
func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("PRIVATE-TOKEN") != "fixture" {
		w.WriteHeader(401)
		return
	}
	i := map[string]any{"id": 101, "iid": 1, "project_id": 7, "title": "demo", "state": f.state, "author": map[string]int{"id": 8}, "confidential": f.confidential, "labels": []string{"ai"}, "updated_at": when, "created_at": "2025-12-01T00:00:00Z"}
	n := map[string]any{"id": 103, "noteable_id": 101, "noteable_type": "Issue", "internal": f.internal, "system": false, "author": map[string]string{"id": f.author}, "body": f.body, "updated_at": when, "created_at": when}
	enc := json.NewEncoder(w)
	switch r.URL.Path {
	case "/api/v4/user":
		fmt.Fprint(w, `{"id":9,"state":"active"}`)
	case "/api/v4/projects/7":
		fmt.Fprint(w, `{"id":7,"issues_access_level":"enabled","archived":false,"permissions":{"project_access":{"access_level":30}}}`)
	case "/api/v4/projects/7/issues":
		q := r.URL.Query()
		if q.Has("search") {
			if q.Get("iids[]") != "1" || q.Get("scope") != "all" || len(q["scope"]) != 1 || len(q["iids[]"]) != 1 || q.Get("search") != f.Binding.Filters["query"] {
				w.WriteHeader(400)
				return
			}
			for k, v := range f.hitOverride {
				i[k] = v
			}
		}
		if q.Get("search") == "missing" {
			fmt.Fprint(w, "[]")
			return
		}
		enc.Encode([]any{i})
	case "/api/v4/issues/101", "/api/v4/projects/7/issues/1":
		if r.Method == "PUT" {
			var patch map[string]string
			if json.NewDecoder(r.Body).Decode(&patch) != nil || len(patch) != 1 {
				w.WriteHeader(400)
				return
			}
			f.writes++
			if patch["state_event"] == "close" {
				i["state"] = "closed"
			} else if patch["state_event"] == "reopen" {
				i["state"] = "opened"
			} else {
				i["title"] = patch["title"]
			}
			i["updated_at"] = "2026-01-02T00:00:00Z"
		}
		enc.Encode(i)
	case "/api/v4/projects/7/issues/1/notes":
		if r.Method == "POST" {
			var payload map[string]string
			json.NewDecoder(r.Body).Decode(&payload)
			f.writes++
			f.body = payload["body"]
			f.author = "9"
			if f.lost {
				w.WriteHeader(503)
				return
			}
			n["body"] = f.body
			n["author"] = map[string]int{"id": 9}
			enc.Encode(n)
			return
		}
		enc.Encode([]any{n})
	default:
		w.WriteHeader(404)
	}
}
func (f *fixture) verify(t *testing.T, event, raw string) (string, native.Hint) {
	t.Helper()
	id, h, e := f.Verify(t.Context(), f.route, http.Header{"X-Gitlab-Token": {"synthetic"}, "X-Gitlab-Event": {event}}, []byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	return id, h
}
func TestV11(t *testing.T) {
	ctx := t.Context()
	var last string
	for _, cloud := range []bool{false, true} {
		f := setup(t, cloud)
		id, h := f.verify(t, "Issue Hook", issueHook)
		if id == last {
			t.Fatal("cross-site collision")
		}
		last = id
		raw, ok, e := f.Adapter.Resolve(ctx, f.Binding, id, h)
		if e != nil || !ok {
			t.Fatal(e, ok)
		}
		c, e := intake.Notification(raw, bindingID)
		if e != nil || c.Kind != "ticket.reopened" {
			t.Fatal(c, e)
		}
		ref := f.Binding.Reference
		ref.ExternalID = ""
		events, next, e := f.Poll(ctx, ref, "")
		if e != nil || next == "" || len(events) != 2 || events[0].Change.SourceRevision != c.SourceRevision || !events[0].Authorized {
			t.Fatal(events, e)
		}
		if _, e = f.Changes(ctx, ref, "bad"); e == nil {
			t.Fatal("cursor")
		}
		h.OccurredAt = h.OccurredAt.Add(-time.Second)
		if _, _, e = f.Adapter.Resolve(ctx, f.Binding, id, h); e == nil {
			t.Fatal("stale")
		}
		f.srv.Close()
		if p, e := f.Changes(ctx, ref, next); !errors.Is(e, Unavailable) || p.NextCursor != "" {
			t.Fatal(p, e)
		}
	}
}
func TestReject(t *testing.T) {
	f := setup(t, false)
	for _, raw := range []string{strings.Replace(issueHook, "7", "8", 1), strings.Replace(issueHook, "open", "move", 1), strings.Replace(issueHook, `"id":7`, `"id":7,"id":7`, 1), noteHook, issueHook + "{}"} {
		if _, _, e := f.Verify(t.Context(), f.route, http.Header{"X-Gitlab-Token": {"synthetic"}, "X-Gitlab-Event": {"Issue Hook"}}, []byte(raw)); e == nil {
			t.Fatal(raw)
		}
	}
	for _, tokens := range [][]string{{"wrong"}, {"synthetic", "synthetic"}} {
		if _, _, e := f.Verify(t.Context(), f.route, http.Header{"X-Gitlab-Token": tokens, "X-Gitlab-Event": {"Issue Hook"}}, []byte(issueHook)); e == nil {
			t.Fatal("token")
		}
	}
}
func TestV12(t *testing.T) {
	f := setup(t, true)
	id, h := f.verify(t, "Note Hook", noteHook)
	for _, tt := range []struct {
		mode, val string
		want      bool
	}{{"automatic", "", true}, {"label", "ai", true}, {"manual", "", false}, {"label", "other", false}, {"command", "/analyze ", false}, {"command", "/analyze", true}} {
		f.Binding.Trigger = tt.mode
		f.Binding.Value = tt.val
		raw, ok, e := f.Adapter.Resolve(t.Context(), f.Binding, id, h)
		if e != nil || ok != tt.want {
			t.Fatal(tt, e, ok)
		}
		c, e := intake.Notification(raw, bindingID)
		if e != nil || (c.Kind == "analysis.requested") != (tt.mode == "command" && tt.want) {
			t.Fatal(c, e)
		}
	}
	for _, key := range []string{"trigger", "filter", "query", "receipt", "service", "internal", "confidential"} {
		f.Decision.Trigger = key != "trigger"
		f.Echo = key == "receipt"
		f.Binding.Filters = nil
		if key == "filter" {
			f.Binding.Filters = map[string]any{"labels": []any{"missing"}}
		}
		if key == "query" {
			f.Binding.Filters = map[string]any{"query": "missing"}
		}
		if key == "service" {
			f.author = "9"
			f.Editor = "9"
		}
		f.internal = key == "internal"
		f.confidential = key == "confidential"
		_, ok, e := f.Adapter.Resolve(t.Context(), f.Binding, id, h)
		if ok || (e != nil) != (f.internal || f.confidential) {
			t.Fatal(key, e)
		}
	}
}
func TestWrite(t *testing.T) {
	ctx := t.Context()
	f := setup(t, false)
	m := source.Comment{Reference: f.Binding.Reference, Version: when, Operation: "01900000-0000-7000-8000-000000000018", Body: "demo", Staff: true}
	deny := func(_ string, e error) {
		t.Helper()
		if e != source.Hidden {
			t.Fatal(e)
		}
	}
	pass := func(id string, e error) {
		t.Helper()
		if e != nil || id == "" {
			t.Fatal(id, e)
		}
	}
	f.Decision.Rights.Level = "read"
	deny(f.Post(ctx, m))
	f.Decision.Rights.Level = "comment"
	deny(f.Update(ctx, m, "title"))
	m.Body = "ok\n /close"
	deny(f.Post(ctx, m))
	m.Body = "close"
	deny(f.Transition(ctx, m))
	f.Decision.Rights.Level = "update"
	deny(f.Transition(ctx, m))
	deny(f.Update(ctx, m, "description"))
	deny(f.Update(ctx, m, "state_event"))
	pass(f.Update(ctx, m, "title"))
	f.Decision.Rights.Level = "transition"
	pass(f.Transition(ctx, m))
	f.state = "closed"
	deny(f.Post(ctx, m))
	m.Body = "reopen"
	pass(f.Transition(ctx, m))
	f.state = "opened"
	f.blocked = true
	deny(f.Post(ctx, m))
	f.blocked = false
	f.lost = true
	if _, e := f.Post(ctx, m); e != source.Unknown {
		t.Fatal(e)
	}
	pass(f.Lookup(ctx, m))
	if f.writes != 4 || !strings.HasPrefix(f.body, "[AI]") {
		t.Fatal(f.writes)
	}
}

func TestBindingAndReceipt(t *testing.T) {
	ctx := t.Context()
	f := setup(t, true)
	r := f.Binding.Reference
	if rights, e := f.Probe(ctx, r); e != nil || rights.Level != "transition" {
		t.Fatal(rights, e)
	}
	for _, change := range []func(*source.Reference){
		func(v *source.Reference) { v.Endpoint = f.srv.URL },
		func(v *source.Reference) { v.Project = "8" },
		func(v *source.Reference) { v.Actor = "7" },
		func(v *source.Reference) { v.Connection = bindingID },
	} {
		other := r
		change(&other)
		if _, e := f.Read(ctx, other); e != source.Hidden {
			t.Fatal("foreign reference")
		}
	}
	m := source.Comment{Reference: r, Operation: "01900000-0000-7000-8000-000000000019", Body: "demo", Staff: true, Version: "old"}
	if _, e := f.Post(ctx, m); e != source.Hidden {
		t.Fatal("stale version")
	}
	m.Version = when
	for i := 0; i < 2; i++ {
		if id, e := f.Post(ctx, m); e != nil || id != "103" {
			t.Fatal(id, e)
		}
	}
	if f.writes != 1 {
		t.Fatal("duplicate write")
	}
	m.Body = "other"
	if _, e := f.Lookup(ctx, m); e != source.Unknown {
		t.Fatal("wrong content")
	}
}

func TestPollOverlap(t *testing.T) {
	f := setup(t, false)
	ref := f.Binding.Reference
	ref.ExternalID = ""
	cursor := f.key(native.Hint{ExternalID: bindingID, ChangeRef: ref.Connection}) + "|2026-01-01T00:01:00Z"
	p, e := f.Changes(t.Context(), ref, base64.RawURLEncoding.EncodeToString([]byte(cursor)))
	if e != nil || len(p.Changes) != 2 {
		t.Fatal(p, e)
	}
	id, _ := f.verify(t, "Note Hook", noteHook)
	if id != p.Changes[1].EventID {
		t.Fatal("unstable id")
	}
	f.blocked = true
	if p, e = f.Changes(t.Context(), ref, ""); e == nil || p.NextCursor != "" || len(p.Changes) != 0 {
		t.Fatal("advanced without authorization")
	}
}

func TestHookBoundary(t *testing.T) {
	f := setup(t, false)
	headers := http.Header{"X-Gitlab-Token": {"synthetic"}, "X-Gitlab-Event": {"Note Hook"}}
	for _, raw := range []string{strings.Replace(noteHook, "Issue", "MergeRequest", 1), strings.Replace(noteHook, "Issue", "Commit", 1), strings.Replace(noteHook, when, "", 1)} {
		if _, _, e := f.Verify(t.Context(), f.route, headers, []byte(raw)); e == nil {
			t.Fatal("unexpected hook")
		}
	}
	route := f.route
	route.Binding = route.VerifySecretRef
	if _, _, e := f.Verify(t.Context(), route, headers, []byte(noteHook)); e == nil {
		t.Fatal("foreign binding")
	}
	route.Endpoint = "http://localhost"
	if _, e := New(f.srv.Client(), route, f); e == nil {
		t.Fatal("cleartext endpoint")
	}
}

func TestMatchesQuery(t *testing.T) {
	ctx := t.Context()
	for _, cloud := range []bool{false, true} {
		f := setup(t, cloud)
		const q = "demo &scope=created_by_me&iids[]=99"
		f.Binding.Filters = map[string]any{"query": q}
		snap, err := f.Read(ctx, f.Binding.Reference)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := f.MatchesQuery(ctx, f.Binding, snap, q)
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		reject := func(b source.Binding, s source.Snapshot, query string) {
			t.Helper()
			if ok, err := f.MatchesQuery(ctx, b, s, query); ok || err == nil {
				t.Fatal("missing proof accepted", ok, err)
			}
		}
		reject(f.Binding, snap, "other")
		b := f.Binding
		b.Epoch++
		reject(b, snap, q)
		b = f.Binding
		b.Project = "8"
		reject(b, snap, q)
		b = f.Binding
		b.Endpoint = "https://foreign.invalid"
		reject(b, snap, q)
		b = f.Binding
		b.Actor = "8"
		reject(b, snap, q)
		old := snap
		old.Version = "old"
		reject(f.Binding, old, q)
		old = snap
		old.TicketID = "102"
		reject(f.Binding, old, q)
		f.denyRead = true
		reject(f.Binding, snap, q)
		f.denyRead = false
		for k, v := range map[string]any{"id": 102, "project_id": 8, "iid": 2, "updated_at": "2026-01-02T00:00:00Z", "confidential": true} {
			f.hitOverride = map[string]any{k: v}
			reject(f.Binding, snap, q)
		}
		ref := f.Binding.Reference
		ref.ExternalID = ""
		if events, cursor, err := f.Poll(ctx, ref, ""); err == nil || cursor != "" || len(events) != 0 {
			t.Fatal("unverified result advanced cursor")
		}
		f.hitOverride = nil
		f.Binding.Filters["query"] = "missing"
		if ok, err := f.MatchesQuery(ctx, f.Binding, snap, "missing"); ok || err != nil {
			t.Fatal(ok, err)
		}
	}
}

func TestDelegatedNoteIssueEcho(t *testing.T) {
	for _, cloud := range []bool{false, true} {
		f := setup(t, cloud)
		f.Binding.Trigger = "automatic"
		f.body = content(source.Comment{Body: "reply", Operation: bindingID})
		id, h := f.verify(t, "Issue Hook", strings.Replace(issueHook, "reopen", "update", 1))
		raw, trigger, err := f.Adapter.Resolve(t.Context(), f.Binding, id, h)
		if err != nil || trigger || len(raw) == 0 {
			t.Fatalf("issue echo must sync without analysis: trigger=%v err=%v", trigger, err)
		}
		ref := f.Binding.Reference
		ref.ExternalID = ""
		events, _, err := f.Poll(t.Context(), ref, "")
		if err != nil || len(events) != 2 || events[0].Authorized || events[1].Authorized {
			t.Fatalf("poll echo: %+v err=%v", events, err)
		}
		f.body = "ordinary note"
		if _, trigger, err = f.Adapter.Resolve(t.Context(), f.Binding, id, h); err != nil || !trigger {
			t.Fatalf("ordinary update: trigger=%v err=%v", trigger, err)
		}
	}
}

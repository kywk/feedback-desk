package native

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collie/internal/integration/gitlab"
	"collie/internal/integration/jira"
	"collie/internal/objectstore"
	"collie/internal/source"
	route "collie/internal/source/native"
)

type attachmentAccess struct {
	binding source.Binding
	revoked atomic.Bool
}

func (p *attachmentAccess) Resolve(context.Context, route.Route, source.Reference) (gitlab.Session, error) {
	if p.revoked.Load() {
		return gitlab.Session{}, source.Hidden
	}
	return gitlab.Session{Binding: p.binding, Token: "fixture", ServiceID: "9", Rights: gitlab.Capabilities{Level: "read"}}, nil
}
func (*attachmentAccess) Secret(context.Context, route.Route) (string, error) {
	return "", source.Hidden
}
func (p *attachmentAccess) Check(context.Context, source.Binding, gitlab.Check) (gitlab.Decision, error) {
	if p.revoked.Load() {
		return gitlab.Decision{}, source.Hidden
	}
	return gitlab.Decision{}, nil
}
func (p *attachmentAccess) jira(context.Context, string, source.Reference, string) (jira.Grant, error) {
	if p.revoked.Load() {
		return jira.Grant{}, source.Hidden
	}
	return jira.Grant{Binding: p.binding, Authorization: "fixture", ServiceActor: "9", Permissions: jira.Permissions{Level: "read"}}, nil
}

func TestNativeAttachment(t *testing.T) {
	for _, kind := range []string{"jira", "gitlab"} {
		for _, scenario := range strings.Fields("ok actor service denied revoked issue ticket file revision missing digest changed redirect url traversal oversized excess") {
			t.Run(kind+"/"+scenario, func(t *testing.T) {
				const rev = "2026-01-01T00:00:00Z"
				const id = "01940000-0000-7000-8000-000000000001"
				p := new(attachmentAccess)
				var downloads atomic.Int32
				deployment, header, content := "jira_cloud", "Authorization", "/rest/api/3/attachment/content/42?redirect=false"
				if kind == "gitlab" {
					deployment, header, content = "gitlab_self_managed", "PRIVATE-TOKEN", "/api/v4/projects/7/uploads/42"
				}
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != "GET" || r.Header.Get(header) != "fixture" {
						t.Error("unexpected credentials or method")
						w.WriteHeader(403)
						return
					}
					files := `[{"id":"42","size":3,"revision":"v1","digest":"sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad","content":"https://invalid.invalid/ignore"}]`
					if scenario == "missing" || scenario == "changed" && downloads.Load() > 0 {
						files = "[]"
					}
					switch r.URL.Path {
					case "/rest/api/3/myself":
						fmt.Fprint(w, `{"accountId":"8","active":true}`)
					case "/rest/api/3/issue/101", "/rest/api/3/issue/102":
						fmt.Fprintf(w, `{"id":"101","fields":{"project":{"id":"7"},"updated":%q,"attachment":%s}}`, rev, files)
					case "/api/v4/user":
						fmt.Fprint(w, `{"id":8,"state":"active"}`)
					case "/api/v4/issues/101", "/api/v4/issues/102", "/api/v4/projects/7/issues/1":
						fmt.Fprintf(w, `{"id":101,"iid":1,"project_id":7,"state":"opened","author":{"id":8},"confidential":false,"updated_at":%q,"attachments":%s}`, rev, files)
					case "/api/v4/projects/7/issues/1/notes":
						fmt.Fprint(w, "[]")
					default:
						if r.URL.RequestURI() != content {
							t.Error("unexpected path")
							w.WriteHeader(403)
							return
						}
						downloads.Add(1)
						switch scenario {
						case "redirect":
							http.Redirect(w, r, "/forbidden", 302)
							return
						case "revoked":
							p.revoked.Store(true)
						case "digest":
							fmt.Fprint(w, "bad")
							return
						case "excess":
							w.(http.Flusher).Flush()
							fmt.Fprint(w, "abcd")
							return
						}
						fmt.Fprint(w, "abc")
					}
				}))
				defer server.Close()
				key := source.Reference{Kind: kind, Endpoint: server.URL, Project: "7", Connection: id, Actor: "8"}
				a := objectstore.Attachment{Source: key, Ref: "42", Size: 3, Revision: "v1", TicketRevision: rev}
				a.Source.ExternalID = "101"
				switch scenario {
				case "actor":
					a.Source.Actor = "6"
				case "denied":
					p.revoked.Store(true)
				case "issue":
					a.Source.ExternalID = "102"
				case "ticket":
					a.TicketRevision = "old"
				case "file":
					a.Ref = "41"
				case "revision":
					a.Revision = "old"
				case "url":
					a.Ref = server.URL + "/forbidden"
				case "traversal":
					a.Ref = "../42"
				case "oversized":
					a.Size = 16<<20 + 1
				}
				p.binding = source.Binding{Reference: a.Source, Staff: true, Enabled: time.Now()}
				cfg := route.Route{Provider: kind, Deployment: deployment, Endpoint: server.URL, Project: "7", Binding: id}
				var adapter source.Reader
				var err error
				if kind == "jira" {
					adapter, err = jira.New(server.Client(), cfg, jira.Policy{Access: p.jira})
				} else {
					adapter, err = gitlab.New(server.Client(), cfg, p)
				}
				if err != nil {
					t.Fatal(err)
				}
				reader := &Reader{routes: map[source.Reference]target{key: {reader: adapter, service: scenario == "service"}}}
				b, err := objectstore.OnDemand(t.Context(), reader, a, func() error { return nil })
				if scenario == "ok" {
					if err != nil || string(b) != "abc" {
						t.Fatal("read failed", err)
					}
				} else if b != nil || err == nil {
					t.Fatal("unexpected disclosure")
				}
				var want int32
				switch scenario {
				case "ok", "changed", "revoked", "digest", "excess", "redirect":
					want = 1
				}
				if downloads.Load() != want {
					t.Fatalf("downloads = %d, want %d", downloads.Load(), want)
				}
			})
		}
	}
}

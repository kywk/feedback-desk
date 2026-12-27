package tracker

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const stamp = "2026-12-27T01:00:00Z"

func fixture(t *testing.T, deployment string, h http.HandlerFunc) Config {
	t.Helper()
	kind, _, _ := strings.Cut(deployment, "_")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if kind == "gitlab" && r.Header.Get("PRIVATE-TOKEN") != "test" || kind == "jira" && r.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong auth")
			w.WriteHeader(401)
			return
		}
		h(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", fmt.Sprintf(`[{"organizationId":"org","kind":%q,"endpoint":%q,"ip":"127.0.0.1"}]`, kind, server.URL))
	c, e := NewConfig("org", kind, server.URL, "7", json.RawMessage(fmt.Sprintf(`{"native":{"deployment":%q}}`, deployment)), []byte("test"))
	if e != nil {
		t.Fatal(e)
	}
	c.ActorID = "9"
	c.roots = x509.NewCertPool()
	c.roots.AddCert(server.Certificate())
	return c
}

func TestRestrictDestinationAndIdentity(t *testing.T) {
	var calls atomic.Int32
	c := fixture(t, "gitlab_com", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/v4/user":
			fmt.Fprint(w, `{"id":9,"state":"active"}`)
		case "/api/v4/projects/7":
			http.Redirect(w, r, "/bad", 302)
		default:
			t.Error("followed redirect")
		}
	})
	ctx := context.Background()
	c.ActorID = "8"
	if Check(ctx, c, "") != ErrDenied || calls.Load() != 1 {
		t.Fatal("identity mismatch")
	}
	c.ActorID = "9"
	if Check(ctx, c, "") != ErrUnavailable || calls.Load() != 3 {
		t.Fatal("redirect")
	}
	c.Org = "other"
	if _, e := Probe(ctx, c); e != ErrDenied || calls.Load() != 3 {
		t.Fatal("cross-org request")
	}
}

func TestGitLabLifecycle(t *testing.T) {
	var posted, closed, revoked atomic.Bool
	var writes atomic.Int32
	c := fixture(t, "gitlab_self_managed", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/user":
			fmt.Fprint(w, `{"id":9,"state":"active"}`)
		case "/api/v4/projects/7":
			fmt.Fprint(w, `{"id":7}`)
		case "/api/v4/projects/7/issues":
			if r.URL.Query().Get("updated_after") != stamp {
				t.Error("missing overlap boundary")
			}
			fmt.Fprint(w, `[{"id":11,"project_id":7}]`)
		case "/api/v4/issues/11":
			fmt.Fprint(w, `{"id":11,"iid":2,"project_id":7}`)
		case "/api/v4/issues/12":
			fmt.Fprint(w, `{"id":12,"iid":2,"project_id":8}`)
		case "/api/v4/projects/7/issues/2":
			if revoked.Load() {
				w.WriteHeader(403)
				return
			}
			state := "opened"
			if closed.Load() {
				state = "closed"
			}
			fmt.Fprintf(w, `{"id":11,"iid":2,"project_id":7,"author":{"id":9},"state":%q,"confidential":false,"title":"test","created_at":%q,"updated_at":%q,"attachments":[{"id":4,"name":"a.txt","size":3}]}`, state, stamp, stamp)
		case "/api/v4/projects/7/issues/2/notes":
			if r.Method == "POST" {
				writes.Add(1)
				var payload struct{ Body string }
				if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.Body != "[Airedale] op1\nreply" {
					t.Error("wrong post")
				}
				posted.Store(true)
				fmt.Fprint(w, `{"id":45}`)
				return
			}
			if r.URL.Query().Get("page") == "1" {
				w.Header().Set("X-Next-Page", "2")
				fmt.Fprint(w, `[{"noteable_type":"Issue","internal":true,"body":"hidden"}]`)
				return
			}
			author := 8
			if posted.Load() {
				author = 9
			}
			fmt.Fprintf(w, `[{"noteable_type":"Issue","noteable_id":11,"id":45,"author":{"id":%d},"body":"[Airedale] op1\nreply","system":false,"internal":false,"created_at":%q,"updated_at":%q}]`, author, stamp, stamp)
		case "/api/v4/projects/7/uploads/4":
			fmt.Fprint(w, "abc")
			revoked.Store(true)
		default:
			t.Errorf("unhandled %s", r.URL.Path)
			w.WriteHeader(404)
		}
	})
	ctx := context.Background()
	from, _ := time.Parse(time.RFC3339, stamp)
	issues, e := Poll(ctx, c, from)
	if e != nil || len(issues) != 1 || len(issues[0].Messages) != 1 || issues[0].Messages[0].Operation != "" {
		t.Fatal("poll or forged receipt", e)
	}
	if Check(ctx, c, "12") != ErrDenied {
		t.Fatal("cross-project locator")
	}
	post := func(rev, body string) error { _, e := Post(ctx, c, "11", rev, "op1", body); return e }
	if post(stamp, "reply\n /close") != ErrDenied || post("stale", "reply") != ErrConflict {
		t.Fatal("unsafe post")
	}
	closed.Store(true)
	if post(stamp, "reply") != ErrConflict {
		t.Fatal("closed")
	}
	closed.Store(false)
	if post(stamp, "reply") != nil || post("old", "reply") != nil || post(stamp, "changed") != ErrConflict || writes.Load() != 1 {
		t.Fatal("reconciliation")
	}
	c.ExpectedRevision = "old"
	if _, e := Download(ctx, c, "11", "4"); e != ErrConflict || revoked.Load() {
		t.Fatal("downloaded stale file")
	}
	c.ExpectedRevision = stamp
	if data, e := Download(ctx, c, "11", "4"); data != nil || e != ErrDenied {
		t.Fatal("released after revocation")
	}
}

func TestJiraSearchAndPost(t *testing.T) {
	for _, deployment := range []string{"jira_cloud", "jira_data_center"} {
		t.Run(deployment, func(t *testing.T) {
			cloud := deployment == "jira_cloud"
			prefix := "/rest/api/2"
			if cloud {
				prefix = "/rest/api/3"
			}
			var status atomic.Int32
			status.Store(201)
			c := fixture(t, deployment, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Path, prefix) {
					t.Error("wrong API version")
				}
				switch strings.TrimPrefix(r.URL.Path, prefix) {
				case "/myself":
					fmt.Fprint(w, `{"key":"9","accountId":"9","active":true}`)
				case "/project/7":
					fmt.Fprint(w, `{"id":"7","key":"DEV"}`)
				case "/search", "/search/jql":
					if cloud != strings.HasSuffix(r.URL.Path, "/jql") || !strings.Contains(r.URL.Query().Get("jql"), `project = "7"`) {
						t.Error("query scope")
					}
					fmt.Fprintf(w, `{"startAt":0,"total":1,"isLast":true,"issues":[{"id":"11","fields":{"project":{"id":"7"},"updated":%q}}]}`, stamp)
				case "/issue/11":
					fmt.Fprintf(w, `{"id":"11","key":"DEV-1","fields":{"project":{"id":"7"},"reporter":{"key":"9","accountId":"9"},"summary":"test","labels":["a"],"status":{"name":"Open","statusCategory":{"key":"new"}},"created":"2026-12-27T01:00:00.000+0000","updated":%q,"attachment":[{"id":"4","filename":"a.txt","size":3,"content":"/untrusted"}]}}`, stamp)
				case "/issue/11/comment":
					if r.Method == "POST" {
						raw, _ := io.ReadAll(r.Body)
						var req struct{ Body json.RawMessage }
						if json.Unmarshal(raw, &req) != nil || plain(req.Body) != "[Airedale] op1\nreply" || cloud != (req.Body[0] == '{') {
							t.Error("wire body")
						}
						w.WriteHeader(int(status.Load()))
						fmt.Fprint(w, `{"id":"45"}`)
						return
					}
					fmt.Fprint(w, `{"startAt":0,"total":1,"comments":[{"visibility":{"type":"role"},"body":"hidden"}]}`)
				case "/mypermissions":
					fmt.Fprint(w, `{"permissions":{"BROWSE_PROJECTS":{"havePermission":true},"ADD_COMMENTS":{"havePermission":true}}}`)
				case "/attachment/content/4":
					if r.URL.Query().Get("redirect") != "false" {
						t.Error("must disable redirects")
					}
					fmt.Fprint(w, "abc")
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					w.WriteHeader(404)
				}
			})
			ctx := context.Background()
			rows, e := Poll(ctx, c, time.Time{})
			if e != nil || len(rows) != 1 || rows[0].Revision != stamp || len(rows[0].Messages) != 0 {
				t.Fatal("poll", e)
			}
			ok, e := Matches(ctx, c, rows[0], json.RawMessage(`{"filters":{"statuses":["Open"],"labels":["a","b"],"query":"labels=a"}}`))
			if !ok || e != nil {
				t.Fatal("filters", e)
			}
			if data, e := Download(ctx, c, "11", "4"); e != nil || string(data) != "abc" {
				t.Fatal("download", e)
			}
			for code, want := range map[int32]error{201: nil, 412: ErrConflict, 403: ErrDenied, 500: ErrUnknown} {
				status.Store(code)
				if id, e := Post(ctx, c, "11", stamp, "op1", "reply"); e != want || want == nil && id != "45" {
					t.Fatal(code, e)
				}
			}
		})
	}
}

func TestRejectIncompleteBatch(t *testing.T) {
	c := fixture(t, "jira_cloud", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/myself":
			fmt.Fprint(w, `{"accountId":"9","active":true,"timeZone":"Asia/Taipei"}`)
		case "/rest/api/3/project/7":
			fmt.Fprint(w, `{"id":"7"}`)
		case "/rest/api/3/search/jql":
			if !strings.Contains(r.URL.Query().Get("jql"), "2026-12-27 09:00") {
				t.Error("timezone")
			}
			if r.URL.Query().Get("nextPageToken") == "" {
				fmt.Fprint(w, `{"issues":[{"id":"11","fields":{"project":{"id":"7"}}}],"isLast":false,"nextPageToken":"more"}`)
			} else {
				fmt.Fprint(w, `{"issues":[],"isLast":false}`)
			}
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
	from, _ := time.Parse(time.RFC3339, stamp)
	if batch, e := Poll(context.Background(), c, from); e != ErrUnavailable || batch != nil {
		t.Fatal("partial poll", e)
	}
}

func TestFormattedCommand(t *testing.T) {
	for _, kind := range []string{"blockquote", "codeBlock", "heading", "paragraph"} {
		raw := json.RawMessage(fmt.Sprintf(`{"type":"doc","content":[{"type":%q,"content":[{"type":"text","text":"run"}]}]}`, kind))
		if formatted(raw) != (kind != "paragraph") {
			t.Fatal(kind)
		}
	}
}

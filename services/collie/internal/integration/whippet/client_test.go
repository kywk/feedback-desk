package whippet

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"collie/internal/platform"
	"collie/internal/verification"
	"github.com/jackc/pgx/v5/pgtype"
)

type fixture struct {
	ctx     context.Context
	scope   platform.Scope
	sub     verification.Subject
	test    verification.Test
	remote  remoteRun
	session Session
	server  *httptest.Server
	denied  Action
	calls   atomic.Int32
}

func setup(t *testing.T, handler func(http.ResponseWriter, *http.Request, *fixture)) *fixture {
	uid := func(n byte) pgtype.UUID { return pgtype.UUID{Valid: true, Bytes: [16]byte{0: n, 6: 0x70, 8: 0x80}} }
	d := "sha256:" + strings.Repeat("a", 64)
	f := &fixture{
		ctx:    t.Context(),
		scope:  platform.Scope{OrganizationID: uid(1), WorkspaceID: uid(2), UserID: uid(3)},
		sub:    verification.Subject{TicketID: "ticket", VersionID: "v1", RunID: "local", SourceRevision: "rev", PlanID: "repair", PlanDigest: d, EnvironmentID: "env"},
		test:   verification.Test{OperationID: "op", GrantID: "grant", ProjectRef: "project", TestPlanRef: "plan", TestRef: "test", TestVersion: "v2", DeploymentDigest: d},
		remote: remoteRun{binding{"op", "ws", "stage", "project", "plan", "test", "v2", d}, "run", "two", "running"},
	}
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if r.TLS == nil || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("missing TLS or authorization")
		}
		if r.Method == "POST" {
			var b binding
			if json.NewDecoder(r.Body).Decode(&b) != nil || b != f.remote.binding {
				t.Error("wrong binding")
			}
		}
		handler(w, r, f)
	}))
	t.Cleanup(f.server.Close)
	f.session = Session{f.server.URL, "ws", "stage", "synthetic", true}
	return f
}

func (f *fixture) client(t *testing.T) *Client {
	c, err := New(f.server.URL, f.server.Client(), func(_ context.Context, s platform.Scope, sub verification.Subject, r verification.Run, a Action) (Session, error) {
		if s != f.scope || sub != f.sub || r.Test != f.test || a == f.denied || (r.RunRef != "" && r.RunRef != "run") {
			return Session{}, ErrDenied
		}
		return f.session, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRestartLookupOnly(t *testing.T) {
	var starts atomic.Int32
	f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
		switch r.Method + " " + r.RequestURI {
		case "POST /api/tests/test/runs":
			starts.Add(1)
			w.WriteHeader(202) // created remotely, reply lost
		case "GET /api/runs?operationId=op":
			json.NewEncoder(w).Encode([]remoteRun{f.remote})
		default:
			t.Error("unexpected request")
		}
	})
	if _, err := f.client(t).Start(f.ctx, f.scope, f.sub, f.test); err != ErrUnconfirmed {
		t.Fatal(err)
	}
	r, err := f.client(t).Lookup(f.ctx, f.scope, f.sub, f.test)
	if err != nil || r.Test != f.test || r.RunRef != "run" || starts.Load() != 1 || f.calls.Load() != 2 {
		t.Fatal("recovery", err)
	}
}

func TestLookupRequiresUniqueBinding(t *testing.T) {
	for _, mode := range []string{"missing", "multiple", "version", "deployment", "workspace", "operation", "duplicate"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
				v := f.remote
				switch mode {
				case "missing":
					w.Write([]byte("[]"))
					return
				case "multiple":
					json.NewEncoder(w).Encode([]remoteRun{v, v})
					return
				case "version":
					v.Version = "old"
				case "deployment":
					v.Digest = "other"
				case "workspace":
					v.Workspace = "other"
				case "operation":
					v.Operation = "other"
				case "duplicate":
					raw, _ := json.Marshal([]remoteRun{v})
					w.Write([]byte(strings.Replace(string(raw), "{", `{"RunId":"other",`, 1)))
					return
				}
				json.NewEncoder(w).Encode([]remoteRun{v})
			})
			if _, err := f.client(t).Lookup(f.ctx, f.scope, f.sub, f.test); err != ErrUnconfirmed || f.calls.Load() != 1 {
				t.Fatal(err)
			}
		})
	}
}

func TestAccess(t *testing.T) {
	f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
		http.Redirect(w, r, "/other", 307)
	})
	c := f.client(t)
	sub := f.sub
	sub.TicketID = "other"
	if _, err := c.Start(f.ctx, f.scope, sub, f.test); err != ErrDenied {
		t.Fatal(err)
	}
	f.session.Published = false
	if _, err := c.Start(f.ctx, f.scope, f.sub, f.test); err != ErrDenied {
		t.Fatal(err)
	}
	f.session.Published = true
	if _, err := c.Start(f.ctx, f.scope, f.sub, f.test); err != ErrUnconfirmed || f.calls.Load() != 1 {
		t.Fatal(err)
	}
}

func TestCurrentEvidence(t *testing.T) {
	for _, mode := range []string{"ok", "old", "foreign", "denied", "revoked", "changed", "empty", "duplicate", "forbidden"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
				v := f.remote
				switch r.Method + " " + r.URL.Path {
				case "POST /api/tests/test/runs":
					json.NewEncoder(w).Encode(v)
				case "GET /api/runs/run":
					v.State = "passed"
					if mode == "changed" && f.calls.Load() == 4 {
						v.Attempt = "three"
					}
					json.NewEncoder(w).Encode(v)
				case "GET /api/runs/run/artifacts":
					a := artifact{"run", "two", "proof", true}
					switch mode {
					case "old":
						a.Attempt = "one"
					case "foreign":
						a.Run = "other"
					case "denied":
						a.Authorized = false
					case "empty":
						w.Write([]byte("[]"))
						return
					case "duplicate":
						json.NewEncoder(w).Encode([]artifact{a, a})
						return
					case "forbidden":
						w.WriteHeader(403)
						return
					}
					json.NewEncoder(w).Encode([]artifact{a})
				default:
					t.Error("unexpected request")
				}
			})
			c := f.client(t)
			r, err := c.Start(f.ctx, f.scope, f.sub, f.test)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "revoked" {
				f.denied = Artifacts
			}
			r.AttemptRef = "one"
			r.ArtifactRefs = []string{"stale"}
			got, err := c.Read(f.ctx, f.scope, f.sub, r)
			if mode == "ok" {
				if err != nil || got.State != "passed" || got.AttemptRef != "two" || strings.Join(got.ArtifactRefs, ",") != "proof" {
					t.Fatal("evidence", err)
				}
			} else if err == nil || got.State != "" || len(got.ArtifactRefs) > 0 || (mode == "revoked" && f.calls.Load() != 2) {
				t.Fatal("unsafe evidence")
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	for _, state := range []string{"running", "canceling", "passed", "canceled"} {
		t.Run(state, func(t *testing.T) {
			f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
				switch r.Method + " " + r.URL.Path {
				case "POST /api/runs/run/cancel":
					w.WriteHeader(202)
				case "GET /api/runs/run":
					v := f.remote
					v.State = state
					json.NewEncoder(w).Encode(v)
				default:
					t.Error("unexpected request")
				}
			})
			f.session.Published = false
			got, err := f.client(t).Cancel(f.ctx, f.scope, f.sub, verification.Run{Test: f.test, RunRef: "run"})
			if f.calls.Load() != 2 || (state == "canceled") != (err == nil && got.State == "canceled") || (state != "canceled" && err != ErrUnconfirmed) {
				t.Fatal(err)
			}
		})
	}
}

func TestResumeCancel(t *testing.T) {
	f := setup(t, func(w http.ResponseWriter, r *http.Request, f *fixture) {
		switch f.calls.Load() {
		case 1:
			if r.Method != "POST" {
				t.Error("expected cancel")
			}
			w.WriteHeader(202)
		case 2, 3:
			if r.Method != "GET" || r.URL.Path != "/api/runs/run" {
				t.Error("expected status only")
			}
			v := f.remote
			v.State = "canceling"
			if f.calls.Load() == 3 {
				v.State = "canceled"
			}
			json.NewEncoder(w).Encode(v)
		default:
			t.Error("unexpected request")
		}
	})
	f.session.Published = false
	r := verification.Run{Test: f.test, RunRef: "run"}
	if _, err := f.client(t).Cancel(f.ctx, f.scope, f.sub, r); err != ErrUnconfirmed {
		t.Fatal(err)
	}
	got, err := f.client(t).ConfirmCancel(f.ctx, f.scope, f.sub, r)
	if err != nil || got.State != "canceled" || f.calls.Load() != 3 {
		t.Fatal("cancel recovery", err)
	}
}

package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"collie/internal/adapters"
	"collie/internal/agents"
	"collie/internal/app"
	"collie/internal/config"
	"collie/internal/corgi"
	"collie/internal/evidence"
	"collie/internal/platform"
	"collie/internal/queue"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestAgentCallbackDenied(t *testing.T) {
	for _, tc := range []struct {
		auth bool
		body string
		want int
	}{{false, "{}", 401}, {true, "{}", 400}, {true, `{"workspace_id":"other","project_id":"p","user_id":"u","task_id":"job","attempt_id":"a","output":""}`, 403}} {
		bearer := rand.Text()
		h := app.AgentResults(&agents.Runtime{}, bearer)
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/internal/corgi/results", bytes.NewBufferString(tc.body))
		if tc.auth {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatal(w.Code)
		}
	}
}

// Use only an isolated migrated fixture DB whose owner can SET ROLE collie_app.
func TestAgentLifecycle(t *testing.T) {
	dsn := os.Getenv("COLLIE_C304_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	for _, mode := range []string{corgi.HostReference, corgi.GatewayVerified, "cancel", "lease", "drift", "cancel_lookup"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			admin, err := sql.Open("pgx", dsn)
			must(err)
			defer admin.Close()
			u, err := url.Parse(dsn)
			must(err)
			q := u.Query()
			q.Set("role", "collie_app")
			u.RawQuery = q.Encode()
			db, err := sql.Open("pgx", u.String())
			must(err)
			defer db.Close()
			org := rand.Text()
			seed := func(stmt string) { t.Helper(); _, err := admin.ExecContext(ctx, stmt, org); must(err) }
			seed("INSERT INTO organizations VALUES($1,'test')")
			seed("INSERT INTO projects VALUES($1,'p','project')")
			seed("INSERT INTO source_connections VALUES($1,'p','c','site',true,1)")
			seed(`WITH x AS (INSERT INTO tickets(organization_id,project_id,connection_id,id,external_id,current_input_version)
 VALUES($1,'p','c','tk_12','ext','42') RETURNING id)
 INSERT INTO ticket_versions(organization_id,project_id,ticket_id,input_version,source_revision,content_digest) SELECT $1,'p',id,'42','r1','42' FROM x`)
			seed("INSERT INTO work_items(organization_id,project_id,id,ticket_id,input_version,stage,writer_epoch) VALUES($1,'p','work','tk_12','42','analyze',1)")
			c := adapters.Connection{Scope: adapters.Scope{OrganizationID: org, ProjectID: "p", SourceInstance: "site"}, ID: "c", ServiceAccountID: "bot"}
			l, err := queue.Claim(ctx, db, c, "worker", time.Minute)
			must(err)
			var roles map[string]struct{ Input, Output json.RawMessage }
			raw, err := os.ReadFile("../../contracts/agent-results/roles.json")
			must(err)
			must(json.Unmarshal(raw, &roles))
			in, out := roles["pm"].Input, string(roles["pm"].Output)
			delivery := mode
			if mode != corgi.GatewayVerified {
				delivery = corgi.HostReference
			}
			pub := corgi.Publication{Revision: 7, Target: corgi.Target{Type: "agent", ID: "published"}}
			scope := corgi.Scope{WorkspaceID: "w", ProjectID: "gp", UserID: "u", LineageID: "keys"}
			task := corgi.Task{ID: "job", WorkspaceID: "w", ProjectID: "gp", UserID: "u", Status: "waiting_input", Attempt: corgi.Attempt{ID: "a", LeaseVersion: 1, ExpiresAt: time.Now().Add(time.Minute)}}
			var mu sync.Mutex
			var original []byte
			var posts int
			var sentKey string
			var pending bool
			var cancelLookup func()
			update := func(status, ref string, p bool) {
				mu.Lock()
				defer mu.Unlock()
				task.Status = status
				task.ResultRef = ref
				pending = p
			}
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if req.Header.Get("X-Gateway-User-ID") != "u" {
					t.Error("identity changed")
				}
				if req.Method == "POST" {
					posts++
					if mode == "lease" {
						var body struct {
							Key string `json:"idempotency_key"`
						}
						if json.NewDecoder(req.Body).Decode(&body) != nil || body.Key == "" {
							t.Error("missing operation key")
						}
						sentKey = body.Key
					}
				}
				enc := json.NewEncoder(w)
				switch req.Method + " " + req.URL.Path {
				case "GET /v1/targets":
					if cancelLookup != nil {
						cancelLookup()
						cancelLookup = nil
					}
					revision := 7
					if mode == "drift" && posts > 0 {
						revision++
					}
					enc.Encode(map[string]any{"publication_revision": revision, "targets": []corgi.Target{pub.Target}})
				case "POST /v1/tasks":
					body, _ := io.ReadAll(req.Body)
					if original == nil && mode != "lease" {
						original = body
						w.WriteHeader(503)
						return
					}
					if original != nil && !bytes.Equal(original, body) {
						t.Error("replay changed")
					}
					w.WriteHeader(202)
					enc.Encode(task)
				case "POST /v1/tasks/job/resume":
					if task.Status != "waiting_input" {
						t.Error("duplicate resume")
					}
					task.Status = "running"
					task.Attempt.ID = "b"
					task.Attempt.LeaseVersion++
					w.WriteHeader(202)
					enc.Encode(task)
				case "POST /v1/tasks/job/cancel":
					task.Status = "cancelling"
					enc.Encode(task)
				case "GET /v1/tasks/job":
					enc.Encode(map[string]any{"task": task, "dispatch": map[string]any{"target": pub.Target, "publication_revision": 7, "pending_reconciliation": pending}})
				case "GET /v1/tasks/job/result":
					if mode != corgi.GatewayVerified {
						t.Error("wrong release mode")
					}
					w.Header().Set("Cache-Control", "no-store")
					enc.Encode(corgi.Result{Ref: task.ResultRef, Output: out, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(out)))})
				default:
					t.Error("unexpected request")
					w.WriteHeader(404)
				}
			}))
			defer gateway.Close()
			dir := t.TempDir()
			must(os.Chmod(dir, 0700))
			reclaimed := false
			runtime := func() *agents.Runtime {
				client, e := corgi.New(gateway.URL, scope, rand.Text())
				must(e)
				r := &agents.Runtime{DB: db, OrganizationID: org, ProjectID: "p", Scope: scope, Client: client, Targets: map[string]agents.Target{"pm": {Publication: pub, Mode: delivery}},
					Authorize: func(_ context.Context, j agents.Job, _, _ json.RawMessage) (agents.Limits, error) {
						if j.Actors.TriggeredBy != "author" || j.Actors.ApprovedBy != "owner" {
							return agents.Limits{}, agents.ErrDenied
						}
						return agents.Limits{RoundsUsed: 1}, nil
					},
					Reclaimed: func(_ context.Context, _ agents.Job, task corgi.Task) error {
						if task.Attempt.ID != "b" || task.Attempt.LeaseVersion != 2 || !reclaimed {
							return agents.ErrPending
						}
						return nil
					},
				}
				r.Store, e = evidence.NewLocal(db, dir, r.Check)
				must(e)
				t.Cleanup(func() { r.Store.Close() })
				return r
			}
			actors := agents.Actors{TriggeredBy: "author", ApprovedBy: "owner"}
			if mode == "lease" {
				r := runtime()
				authorize := r.Authorize
				expire := func() {
					seed("UPDATE work_items SET lease_until=clock_timestamp()-interval '1 second' WHERE organization_id=$1")
				}
				checkPosts := func(want int) {
					t.Helper()
					mu.Lock()
					defer mu.Unlock()
					if posts != want {
						t.Fatalf("got %d POSTs, want %d", posts, want)
					}
				}
				for i, op := range []string{"start", "resume"} {
					// Invalidate the lease during the final authorization, after persistence.
					calls := 0
					var next queue.Lease
					r.Authorize = func(ctx context.Context, j agents.Job, input, output json.RawMessage) (agents.Limits, error) {
						calls++
						if calls == 2 {
							expire()
							if op == "resume" {
								next, err = queue.Claim(ctx, db, c, "replacement", time.Minute)
								must(err)
							}
						}
						return authorize(ctx, j, input, output)
					}
					if op == "start" {
						_, err = r.Start(ctx, l, "pm", actors, in)
					} else {
						_, err = r.Resume(ctx, l, "pm", "supplement", in)
					}
					checkPosts(i)
					if !errors.Is(err, queue.ErrFenced) {
						t.Fatalf("%s: %v", op, err)
					}
					if op == "start" {
						next, err = queue.Claim(ctx, db, c, l.Owner, time.Minute)
						must(err)
					}
					r = runtime()
					if _, err = r.Recover(ctx, l.ID, "pm"); !errors.Is(err, queue.ErrFenced) {
						t.Fatal(err)
					}
					if _, err = r.RecoverWithLease(ctx, l, "pm"); !errors.Is(err, queue.ErrFenced) {
						t.Fatal("stale worker", err)
					}
					checkPosts(i)
					var savedKey string
					must(admin.QueryRowContext(ctx, `SELECT coalesce(convert_from(progress,'UTF8')::jsonb #>> '{Resumes,-1,Key}',operation_key)
                        FROM agent_tasks WHERE organization_id=$1`, org).Scan(&savedKey))
					l = next
					if op == "start" {
						_, err = r.RecoverWithLease(ctx, l, "pm")
						must(err)
					} else {
						binding := agents.Recovery{Runtime: r, Source: c, Owner: "restart"}
						must(binding.ReplayPending(ctx))
						checkPosts(i) // the replacement still owns its lease
						expire()
						cfg := config.Config{Mode: config.Worker, Addr: "127.0.0.1:0"}
						run, stop := context.WithTimeout(ctx, 4*time.Second)
						defer stop()
						done := make(chan error, 1)
						go func() { done <- app.Run(run, cfg, db, platform.CheckSchema, slog.Default(), binding) }()
						for {
							var recovered bool
							must(admin.QueryRowContext(ctx, `SELECT convert_from(progress,'UTF8')::jsonb #>> '{Attempt,attempt_id}'='b'
 FROM agent_tasks WHERE organization_id=$1`, org).Scan(&recovered))
							if recovered {
								break
							}
							select {
							case err := <-done:
								t.Fatalf("worker exited before resume: %v", err)
							case <-time.After(20 * time.Millisecond):
							}
						}
						stop()
						must(<-done)
					}
					mu.Lock()
					gotKey := sentKey
					mu.Unlock()
					if gotKey != savedKey {
						t.Fatal("recovery changed operation key")
					}
					checkPosts(i + 1)
				}
				expire()
				got, err := r.Recover(ctx, l.ID, "pm")
				must(err)
				if got.Status != "running" {
					t.Fatal(got.Status)
				}
				checkPosts(2)
				return
			}
			if _, err = runtime().Start(ctx, l, "pm", actors, in); corgi.RetryDelay(err, 0) == 0 {
				t.Fatal(err)
			}
			r := runtime()
			if mode == "drift" || mode == "cancel_lookup" {
				want := corgi.ErrScope
				if mode == "cancel_lookup" {
					want = agents.ErrConflict
					mu.Lock()
					cancelLookup = func() {
						// No ACK yet. Cancel must persist the stop even without an ID.
						if _, e := r.Cancel(ctx, l.ID, "pm"); !errors.Is(e, agents.ErrConflict) {
							t.Errorf("cancel during lookup: %v", e)
						}
					}
					mu.Unlock()
				}
				pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				if _, err := r.PollWithLease(pollCtx, l, "pm"); !errors.Is(err, want) {
					t.Fatal(err)
				}
				if _, err := r.RecoverWithLease(ctx, l, "pm"); !errors.Is(err, agents.ErrConflict) {
					t.Fatal(err)
				}
				mu.Lock()
				defer mu.Unlock()
				if posts != 1 {
					t.Fatal("replayed after publication change or cancellation")
				}
				return
			}
			work, err := r.Outstanding(ctx)
			must(err)
			if len(work) != 1 || work[0].WorkID != l.ID || work[0].Role != "pm" {
				t.Fatal("missing recovery work")
			}
			other := *r
			other.Scope.UserID = "other"
			if _, err = other.Recover(ctx, l.ID, "pm"); !errors.Is(err, agents.ErrDenied) {
				t.Fatal(err)
			}
			if items, e := other.Outstanding(ctx); e != nil || len(items) != 0 {
				t.Fatal("foreign inventory")
			}
			if mode == corgi.HostReference {
				_, _, err = r.Callback(ctx, []byte(`{"workspace_id":"w","project_id":"gp","user_id":"u","task_id":"job","attempt_id":"a","output":"pending"}`))
				if !errors.Is(err, agents.ErrPending) {
					t.Fatal("early callback", err)
				}
			}
			pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			got, err := r.PollWithLease(pollCtx, l, "pm")
			must(err)
			if got.Status != "waiting_input" {
				t.Fatal(got.Status)
			}
			for range 2 {
				_, err = r.Resume(ctx, l, "pm", "supplement", in)
				must(err)
			}
			if mode == "cancel" {
				seed("UPDATE source_connections SET writer_enabled=false WHERE organization_id=$1")
				if _, err = r.Resume(ctx, l, "pm", "late", in); !errors.Is(err, queue.ErrFenced) {
					t.Fatal(err)
				}
				if _, err = r.Recover(ctx, l.ID, "pm"); !errors.Is(err, agents.ErrPending) {
					t.Fatal(err)
				}
				update("cancelled", "", true)
				if _, err = r.Cancel(ctx, l.ID, "pm"); !errors.Is(err, agents.ErrPending) {
					t.Fatal(err)
				}
				update("cancelled", "", false)
				if _, err = r.Cancel(ctx, l.ID, "pm"); !errors.Is(err, agents.ErrPending) {
					t.Fatal(err)
				}
				seed("UPDATE source_connections SET writer_enabled=true WHERE organization_id=$1")
				seed("INSERT INTO ticket_versions(organization_id,project_id,ticket_id,input_version,source_revision,content_digest) VALUES($1,'p','tk_12','43','r2','43')")
				seed("UPDATE tickets SET current_input_version='43' WHERE organization_id=$1")
				seed("INSERT INTO work_items(organization_id,project_id,id,ticket_id,input_version,stage,writer_epoch) VALUES($1,'p','next','tk_12','43','analyze',1)")
				next, e := queue.Claim(ctx, db, c, "replacement", time.Minute)
				must(e)
				if _, e = r.Start(ctx, next, "pm", actors, bytes.Replace(in, []byte(`"42"`), []byte(`"43"`), 1)); !errors.Is(e, agents.ErrPending) {
					t.Fatal("redispatch before reclamation", e)
				}
				reclaimed = true
				_, err = runtime().Recover(ctx, l.ID, "pm")
				must(err)
				return
			}
			ref := "verified"
			if mode == corgi.HostReference {
				bearer := rand.Text()
				h := app.AgentResults(r, bearer)
				for _, status := range []int{201, 200, 409} {
					body := out
					if status == 409 {
						body += " "
					}
					raw, _ := json.Marshal(map[string]string{"workspace_id": "w", "project_id": "gp", "user_id": "u", "task_id": "job", "attempt_id": "b", "output": body})
					req := httptest.NewRequest("POST", "/internal/corgi/results", bytes.NewReader(raw))
					req.Header.Set("Authorization", "Bearer "+bearer)
					w := httptest.NewRecorder()
					h.ServeHTTP(w, req)
					if w.Code != status {
						t.Fatal(w.Code)
					}
					if status == 201 {
						var receipt evidence.Receipt
						must(json.Unmarshal(w.Body.Bytes(), &receipt))
						ref = receipt.ResultRef
					}
				}
			}
			if _, err = r.Result(ctx, l, "pm"); !errors.Is(err, corgi.ErrUnreleased) {
				t.Fatal(err)
			}
			reclaimed = true
			update("succeeded", ref, false)
			result, err := runtime().Result(ctx, l, "pm")
			must(err)
			if result.Route != "ask" || string(result.Output) != out || result.ResultRef != ref {
				t.Fatal("wrong result")
			}
			work, err = r.Outstanding(ctx)
			must(err)
			if len(work) != 0 {
				t.Fatal("reclaimed work still pending")
			}
			update("succeeded", "replacement", false)
			if _, err = r.Result(ctx, l, "pm"); !errors.Is(err, corgi.ErrUnreleased) {
				t.Fatal("release reference changed")
			}
			update("succeeded", ref, true)
			if _, err = r.Result(ctx, l, "pm"); err == nil {
				t.Fatal("cached release")
			}
			seed("INSERT INTO ticket_versions(organization_id,project_id,ticket_id,input_version,source_revision,content_digest) VALUES($1,'p','tk_12','43','r2','43')")
			seed("UPDATE tickets SET current_input_version='43' WHERE organization_id=$1")
			if _, err = r.Result(ctx, l, "pm"); !errors.Is(err, queue.ErrFenced) {
				t.Fatal(err)
			}
		})
	}
}

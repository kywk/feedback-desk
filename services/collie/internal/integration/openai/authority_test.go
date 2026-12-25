package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type retryLoader struct{ *fixture }

func (l retryLoader) Resolve(ctx context.Context, scope platform.Scope, r agent.Route) (rt.Config, string, error) {
	c, g, err := l.fixture.Resolve(ctx, scope, r)
	c.MaxOutput = 5
	return c, g, err
}

func TestManagedAuthority(t *testing.T) {
	for _, mode := range []string{"retry", "revoked", "revoked_unknown"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			db, scope, r, route := hostedSeed(t, "responses")
			r.Required = []string{"text"}
			j := Journal(t.TempDir())
			auth, err := authority.New(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (authority.Decision, error) {
				return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Recovery: true, Revision: "v1", References: []string{"guide"}}, nil
			}, func(_ context.Context, _ pgx.Tx, a agent.Task, proof string) (authority.Receipt, error) {
				v, err := j.Read(a, proof)
				if err != nil {
					return authority.Receipt{}, err
				}
				e := v.Event
				key, status := a.Attempt, e.Action
				switch status {
				case "started", "usage":
					status = "running"
				case "cancelled":
					key = "cancel/" + a.Attempt
				}
				return authority.Receipt{Source: "managed", Provider: v.Provider, Protocol: v.Protocol, OperationKey: key, Attempt: e.Attempt, External: e.External, Context: e.Context, Proof: e.Proof, Status: status, Tokens: e.Tokens, Cost: e.Cost, Stop: e.Stop, Release: e.Release, Result: e.Result}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			wrong := route
			wrong.Protocol = "chat_completions"
			err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
				_, err := auth.Plan(ctx, tx, scope, r, wrong, 1)
				return err
			})
			if !errors.Is(err, agent.ErrDenied) {
				t.Fatal("plan accepted mismatched protocol", err)
			}
			s := agent.Store{DB: db, Auth: auth}
			dispatch := func(number int64, prior string) agent.Task {
				t.Helper()
				if prior != "" {
					r.Input = []byte(strings.Replace(string(r.Input), prior, uuid.Must(uuid.NewV7()).String(), 1))
				}
				if err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
					digest, err := auth.Plan(ctx, tx, scope, r, route, number)
					r.Authorization = digest
					return err
				}); err != nil {
					t.Fatal(err)
				}
				a, err := s.Dispatch(ctx, scope, r, route, prior)
				if err != nil {
					t.Fatal(err)
				}
				return a
			}
			a := dispatch(1, "")
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				n := hits.Add(1)
				if mode != "retry" {
					if err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
						_, err := tx.Exec(ctx, "update connection_grants set revoked_at=clock_timestamp()")
						return err
					}); err != nil {
						t.Error(err)
					}
					if mode == "revoked_unknown" {
						w.WriteHeader(503)
						return
					}
				}
				var payload map[string]any
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				if n == 1 && payload["max_output_tokens"] != float64(5) || n == 2 && payload["max_output_tokens"] != float64(2) {
					t.Error("retry cap")
				}
				result := map[string]any{}
				if err := json.Unmarshal(a.Input, &result); err != nil {
					t.Error(err)
				}
				result["attempt_ref"] = req.Header.Get("Idempotency-Key")
				delete(result, "ticket_ref")
				result["classification"] = "bug"
				result["questions"] = []string{}
				result["next_action"] = "handoff"
				b, _ := json.Marshal(result)
				status := "completed"
				if mode == "retry" && n == 1 {
					status = "incomplete"
				}
				fmt.Fprintf(w, `{"status":%q,"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":2,"output_tokens":2,"total_tokens":4}}`, status, b)
			}))
			defer server.Close()
			worker := func(task agent.Task, l Loader) *Executor {
				x, err := New(s, scope, task, l, nil, j)
				if err != nil {
					t.Fatal(err)
				}
				return x
			}
			f := retryLoader{&fixture{url: server.URL}}
			got, err := worker(a, f).Execute(ctx)
			if mode == "retry" {
				if !errors.Is(err, rt.ErrProtocol) || got.State != "failed" || got.Tokens != 4 || got.Cost != 6 || got.Stop == "" || got.Release == "" {
					t.Fatal(got.State, err)
				}
				b := dispatch(2, a.Attempt)
				snap, err := s.Recover(ctx, scope, a.Task)
				if err != nil || snap.Attempt != b.Attempt || snap.Assignment().RemainingTokens != 6 || snap.Assignment().RemainingCost != 6 {
					t.Fatal("retry recovery", err)
				}
				got, err = worker(b, f).Execute(ctx)
				if err != nil || got.State != "completed" || got.Tokens != 8 || got.Cost != 12 || hits.Load() != 2 {
					t.Fatal(got.State, err)
				}
				return
			}
			if !errors.Is(err, agent.ErrDenied) {
				t.Fatal("revocation", err)
			}
			snap, err := s.Recover(ctx, scope, a.Task)
			if err != nil {
				t.Fatal(err)
			}
			restart := worker(snap, nil)
			got, err = restart.Reconcile(ctx)
			if err != nil || got.State != "cancelling" || got.Stop != "" || got.Release != "" {
				t.Fatal("intent", got.State, err)
			}
			got, err = restart.Reconcile(ctx)
			if hits.Load() != 1 || got.Attempt != a.Attempt || len(got.Result) > 0 && string(got.Result) != "null" {
				t.Fatal("unexpected replay or result")
			}
			if mode == "revoked_unknown" {
				if !errors.Is(err, rt.ErrUnknown) || got.State != "cancelling" || got.Stop != "" || got.Release != "" {
					t.Fatal(got.State, err)
				}
			} else if err != nil || got.State != "cancelled" || got.Tokens != 4 || got.Cost != 6 || got.Stop == "" || got.Release == "" {
				t.Fatal(got.State, err)
			}
		})
	}
}

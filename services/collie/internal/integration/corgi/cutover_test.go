package corgi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"testing"

	"collie/internal/agent"
	"github.com/kywk/rudy"
)

func TestRevokeAfterEachRudyRequest(t *testing.T) {
	for n := 1; n <= 3; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			f := setup(t)
			t.Setenv("COLLIE_CORGI_DISPATCH", "rudy")
			x := f.bind(t, f.task)
			x.check = func(ctx context.Context, _ agent.Task, _ string) error {
				if httptrace.ContextClientTrace(ctx) != nil {
					t.Fatal("recursive trace")
				}
				if int(f.preflight.Load()) >= n {
					return agent.ErrDenied
				}
				return nil
			}
			_, err := x.Send(t.Context(), f.task.Assignment())
			if !errors.Is(err, agent.ErrDenied) || int(f.preflight.Load()) != n || f.sends.Load() != 0 {
				t.Fatal("requests after revocation", f.preflight.Load(), f.sends.Load(), err)
			}
			b, err := os.ReadFile(filepath.Join(f.cfg.Dir, (&rudyExecutor{x}).sendResultName()))
			must(t, err)
			var result struct{ Status rudy.Status }
			must(t, json.Unmarshal(b, &result))
			if result.Status != rudy.StatusNotSent {
				t.Fatal(result.Status)
			}
			task := f.task
			task.State = "reconciling"
			e, err := f.bind(t, task).Lookup(t.Context(), task.Handle())
			if err != nil || e.Action != "unaccepted" || e.Proof == "" || f.reads.Load()+f.lookups.Load() != 0 {
				t.Fatal("not settled", err)
			}
		})
	}
}
func TestCancelInterruptedBeforeDial(t *testing.T) {
	for _, mode := range []string{"rudy", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COLLIE_CORGI_DISPATCH", mode)
			f := setup(t)
			x := f.bind(t, f.task)
			e, err := x.Send(t.Context(), f.task.Assignment())
			must(t, err)
			task := f.task
			task.State, task.External, task.Context = "cancelling", e.External, e.Context
			x = f.bind(t, task)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GetConn: func(string) { stop() }})
			_, _ = x.Cancel(ctx, task.Handle())
			if f.cancels.Load() != 0 {
				t.Fatal("first cancel sent")
			}
			y := f.bind(t, task)
			f.mode.Store("lost-cancel")
			_, _ = y.Cancel(t.Context(), task.Handle())
			_, _ = f.bind(t, task).Cancel(t.Context(), task.Handle())
			if f.cancels.Load() != 1 {
				t.Fatal("expected one cancel across pre-dial interruption and ambiguous response")
			}
		})
	}
}

func TestDispatchRollbackAndGrant(t *testing.T) {
	for _, mode := range []string{"legacy", "rudy"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COLLIE_CORGI_DISPATCH", mode)
			f := setup(t)
			x := f.bind(t, f.task)
			if mode == "rudy" {
				f.mode.Store("rudy")
			}
			e, err := x.Send(t.Context(), f.task.Assignment())
			must(t, err)
			if mode == "rudy" && f.reads.Load() != 1 {
				t.Fatal("not using Rudy")
			}
			task := f.task
			task.State, task.External, task.Context = "reconciling", e.External, e.Context
			if mode == "rudy" {
				t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
			} else {
				t.Setenv("COLLIE_CORGI_DISPATCH", "rudy")
			}
			g, err := Restore(f.cfg)
			must(t, err)
			y, err := g.Bind(task, allow)
			must(t, err)
			f.mode.Store("completed")
			before := f.reads.Load()
			y.check = func(context.Context, agent.Task, string) error {
				if f.reads.Load() > before {
					return agent.ErrDenied
				}
				return nil
			}
			ev, err := y.Lookup(t.Context(), task.Handle())
			if !errors.Is(err, agent.ErrDenied) || ev.Action != "" || ev.Proof != "" || ev.Result != nil || f.reads.Load() != before+1 {
				t.Fatal("post-Get authorization", err)
			}
			y.check = allow
			ev, err = y.Lookup(t.Context(), task.Handle())
			if err != nil || ev.Action != "found_completed" || f.sends.Load() != 1 || f.lookups.Load() != 0 {
				t.Fatal("recovery", err)
			}
		})
	}
}
func TestRollbackReadsRudyIntent(t *testing.T) {
	f := setup(t)
	x := &rudyExecutor{f.bind(t, f.task)}
	_, err := x.Send(t.Context(), f.task.Assignment())
	must(t, err)
	t.Setenv("COLLIE_CORGI_DISPATCH", "legacy")
	task := f.task
	task.State = "reconciling"
	e, err := f.bind(t, task).Lookup(t.Context(), task.Handle())
	if err != nil || e.External != "job" || f.lookups.Load() != 0 || f.sends.Load() != 1 {
		t.Fatal("rollback", err)
	}
}
func TestUnacceptedReconciliation(t *testing.T) {
	for _, mode := range []string{"forbidden", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			f.mode.Store(mode)
			x := &rudyExecutor{f.bind(t, f.task)}
			if mode == "revoked" {
				n := 0
				x.check = func(context.Context, agent.Task, string) error {
					n++
					if n > 1 {
						return agent.ErrDenied
					}
					return nil
				}
			}
			_, _ = x.Send(t.Context(), f.task.Assignment())
			task := f.task
			task.State = "reconciling"
			y := &rudyExecutor{f.bind(t, task)}
			e, err := y.Lookup(t.Context(), task.Handle())
			if err != nil || e.Action != "unaccepted" || e.Proof == "" || e.External != "" || e.Stop != "" || f.lookups.Load() != 0 || f.reads.Load() != 0 {
				t.Fatal("no local disposition", err)
			}
			r, err := y.gateway.Authenticate(t.Context(), nil, task, e.Proof)
			if err != nil || r.Status != e.Action {
				t.Fatal("cannot authenticate", err)
			}
			path := filepath.Join(f.cfg.Dir, y.sendResultName())
			original, err := os.ReadFile(path)
			must(t, err)
			must(t, os.WriteFile(path, []byte(`{"Status":"unknown","Task":null}`), 0600))
			if _, err = y.gateway.Authenticate(t.Context(), nil, task, e.Proof); err == nil {
				t.Fatal("changed result authenticated")
			}
			must(t, os.WriteFile(path, original, 0600))
			task.Authorization = "different"
			if _, err = y.gateway.Authenticate(t.Context(), nil, task, e.Proof); err == nil {
				t.Fatal("reused disposition")
			}
		})
	}
}

func TestDefaultDispatchAndPausedCatalog(t *testing.T) {
	t.Setenv("COLLIE_CORGI_DISPATCH", "")
	f := setup(t)
	x := f.bind(t, f.task)
	f.mode.Store("disabled")
	d, err := x.gateway.Catalog(t.Context())
	must(t, err)
	if len(d.Targets) != 1 || d.Targets[0].Status != "paused" {
		t.Fatal("missing paused alias")
	}
	if _, err := x.Send(t.Context(), f.task.Assignment()); err == nil || f.sends.Load() != 0 {
		t.Fatal("paused dispatch")
	}
	f.mode.Store("rudy")
	e, err := x.Send(t.Context(), f.task.Assignment())
	must(t, err)
	if e.Action != "started" || f.sends.Load() != 1 || f.reads.Load() != 1 {
		t.Fatal("default must dispatch through Rudy")
	}
	t.Setenv("COLLIE_CORGI_DISPATCH", "typo")
	if _, err := x.gateway.Catalog(t.Context()); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("invalid switch")
	}
}

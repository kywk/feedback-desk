// Built inside a private copy of services/collie. One invocation per process.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"collie/internal/agent"
	integration "collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
)

type command struct {
	Op, Origin, Key, Dir, Project, External, Context, Attempt, Node string
	Public                                                          []byte
	Dispatched                                                      int64
	Effects, Children                                               int
	Input                                                           json.RawMessage
}

func check(ok bool, stage string) {
	if !ok {
		fmt.Fprintln(os.Stderr, stage)
		os.Exit(1)
	}
}
func must(err error, stage string) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", stage, err)
		os.Exit(1)
	}
}

func (c command) config(t agent.Task) integration.Config {
	return integration.Config{Origin: c.Origin, Parent: "proj-1", Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Dir: c.Dir, PublicKey: c.Public, Project: c.Project,
		Key: func(context.Context) (string, error) { return c.Key, nil },
		Approve: func(_ context.Context, v integration.Target, role string, required []string) bool {
			var schema struct{ Type string }
			return role == "pm" && len(required) == 0 && v.Alias == "wrk" && v.Recovery && v.Version != "" && json.Unmarshal(v.BusinessContractSchema, &schema) == nil && schema.Type == "object"
		},
		ResolveStop: func(_ context.Context, _ pgx.Tx, s integration.StopScope) (integration.StopExpectation, error) {
			want := integration.StopScope{Organization: "org", Workspace: "ws", Provider: "provider", Version: 1, Project: c.Project, Alias: "wrk", Task: t.Task, Attempt: t.Attempt, Authorization: t.Authorization, External: c.External, Context: c.Context}
			if s != want || c.Attempt == "" || c.Node == "" || c.Effects != 0 || c.Children != 0 {
				return integration.StopExpectation{}, agent.ErrDenied
			}
			return integration.StopExpectation{AttemptID: c.Attempt, NodeID: c.Node, DispatchedAtMs: c.Dispatched, EffectsRef: "effects-" + c.Attempt, SubtasksRef: "children-" + c.Attempt}, nil
		}}
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var c command
	must(json.NewDecoder(os.Stdin).Decode(&c), "input")
	var in struct {
		Task    string `json:"task_ref"`
		Attempt string `json:"attempt_ref"`
	}
	must(json.Unmarshal(c.Input, &in), "role")
	t := agent.Task{Request: agent.Request{Task: in.Task, Authorization: "grant", Input: c.Input, Deadline: time.UnixMilli(c.Dispatched).Add(time.Minute), Currency: "TWD", MaxTokens: 100, MaxCost: 100, WriterEpoch: 1}, Route: agent.Route{Source: "corgi", Protocol: "a2a_1.0", Provider: "provider", ProviderVersion: 1, Target: "wrk", Instruction: "inst"}, Attempt: in.Attempt, State: "dispatched", Lease: 1, Until: time.UnixMilli(c.Dispatched).Add(time.Minute)}
	cfg := c.config(t)
	var g *integration.Gateway
	var err error
	switch c.Op {
	case "lost", "send", "replay", "takeover":
		g, err = integration.Open(ctx, cfg)
		must(err, "open")
		catalog, err := g.Catalog(ctx)
		must(err, "catalog")
		check(catalog.ProjectID == g.ProjectID() && catalog.ProjectID != "proj-1" && len(catalog.Targets) == 1 && catalog.Targets[0].Alias == "wrk", "catalog mismatch")
	default:
		g, err = integration.Restore(cfg)
		must(err, "restore")
		t.External, t.Context = c.External, c.Context
		t.State = "running"
		if c.Op == "recover" {
			t.State = "reconciling"
		}
		if c.Op == "cancel" || c.Op == "pending" || c.Op == "exited" || c.Op == "released" {
			t.State = "cancelling"
		}
	}
	epoch := t.WriterEpoch
	checked := false
	x, err := g.Bind(t, func(_ context.Context, current agent.Task, op string) error {
		checked = true
		if current.WriterEpoch != epoch || current.Lease != 1 || current.Authorization != "grant" || current.Attempt != in.Attempt || current.Task != in.Task || time.Now().After(current.Until) {
			return agent.ErrDenied
		}
		return nil
	})
	must(err, "bind")
	var event agent.Event
	switch c.Op {
	case "takeover", "replay", "send", "lost":
		if c.Op == "takeover" {
			epoch++
		}
		event, err = x.Send(ctx, t.Assignment())
		switch c.Op {
		case "takeover":
			check(checked && errors.Is(err, agent.ErrDenied), "stale epoch not denied")
		case "replay":
			check(errors.Is(err, agent.ErrConflict), "restart replay not rejected")
		case "lost":
			check(errors.Is(err, integration.ErrUnknown), "expected unknown send")
		case "send":
			must(err, "send")
			check(event.Action == "started", "not started")

			raw, err := os.ReadFile(filepath.Join(c.Dir, "proof-"+event.Proof))
			must(err, "read dispatch evidence")
			check(bytes.HasPrefix(raw, []byte("collie-corgi/get/v1\n")), "expected Rudy Get evidence")
		}
	case "cancel":
		_, err = x.Cancel(ctx, t.Handle())
		check(errors.Is(err, integration.ErrUnknown), "cancel prematurely confirmed")
	case "recover", "pending", "exited", "released", "crash", "resume":
		event, err = x.Lookup(ctx, t.Handle())
		switch c.Op {
		case "pending", "exited":
			check(errors.Is(err, integration.ErrUnknown) && event.Proof == "", "premature stop")
		case "recover":
			must(err, "recover")
			check(event.Action == "found", "not recovered")
		case "released":
			must(err, "released")
			r, err := g.Authenticate(ctx, nil, t, event.Proof)
			must(err, "stop auth")
			check(event.Action == "cancelled" && r.Reconciled && r.Stop != "" && r.Release != "" && r.Stop != r.Release && r.Stop == event.Stop && r.Release == event.Release, "missing release")
		case "crash", "resume":
			must(err, "completed lookup")
			r, err := g.Authenticate(ctx, nil, t, event.Proof)
			must(err, "receipt auth")
			check(event.Action == "completed" && r.Status == "completed" && len(r.Result) > 0 && bytes.Equal(event.Result, r.Result), "receipt mismatch")
			if c.Op == "crash" {
				os.Exit(73)
			}
		}
	default:
		check(false, "unknown op")
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]string{"Project": g.ProjectID(), "External": event.External, "Context": event.Context, "Proof": event.Proof}), "response")
}

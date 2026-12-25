package agentadmin

import (
	"context"
	"testing"

	"collie-contracts/routing"
	"collie/internal/agent"
)

func TestTrialLookupGrant(t *testing.T) {
	r := sampleRun{Trial: Trial{Provider: DiscoveryRequest{Executor: routing.Corgi}, Mode: "execution"}, task: agent.Task{Attempt: "a", State: "dispatched", Lease: 1}}
	r.task.Task = "t"
	r.task.Authorization = "scope"
	calls := 0
	guard := r.guard(func(context.Context) error {
		calls++
		if calls > 1 {
			return agent.ErrDenied
		}
		return nil
	})
	if guard(t.Context(), r.task, "lookup") != nil || calls != 1 {
		t.Fatal("trial failed to reauthorize lookup")
	}
	if guard(t.Context(), r.task, "lookup") == nil || calls != 2 {
		t.Fatal("stale grant")
	}
	for _, op := range []string{"lookup", "cancel"} {
		bad := r.task
		if op == "lookup" {
			bad.Lease++
		}
		if r.guard(func(context.Context) error { return nil })(t.Context(), bad, op) == nil {
			t.Fatal(op)
		}
	}
	r.Mode = "consultation"
	if r.guard(func(context.Context) error { return nil })(t.Context(), r.task, "lookup") == nil {
		t.Fatal("read outside execution")
	}
}

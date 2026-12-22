package repairworker

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

func TestReviewRefs(t *testing.T) {
	c := config{Plan: repair.Key{Ticket: "ticket"}, ReviewSummary: "approved", InstructionRevision: "2", Currency: "USD", Tokens: 10, Cost: 2, Deadline: time.Now().Add(time.Minute), Targets: map[string]target{"a": {Approval: "a1"}, "b": {Approval: "b1"}}}
	task := agent.Task{Request: agent.Request{Task: "review", Version: "v", Policy: "policy", Required: []string{"text"}, Currency: c.Currency, MaxTokens: c.Tokens, MaxCost: c.Cost, Deadline: c.Deadline.Truncate(time.Microsecond)}, Attempt: "attempt"}
	var items []repair.Passed
	for _, id := range []string{"a", "b"} {
		p := repair.Passed{DiffID: "d" + id, ReportID: "r" + id}
		p.TaskID, p.VersionID, p.PolicyID, p.Target.RepositoryID, p.ApprovalID = "rd"+id, "v", "policy", id, id+"1"
		items = append(items, p)
	}
	input := map[string]any{"schema_version": "1.0", "role": "reviewer", "ticket_ref": "ticket", "task_ref": "review", "attempt_ref": "attempt", "input_revision": "1", "policy_revision": "3", "instruction_revision": "2", "summary": "approved", "evidence_refs": []string{}, "requirement_ref": "v", "diff_refs": []string{"da", "db"}, "verification_refs": []string{"ra", "rb"}}
	task.Input, _ = json.Marshal(input)
	refs, err := c.reviewRefs(task, items)
	if err != nil || !slices.Equal(refs, []string{"v", "da", "db", "ra", "rb"}) {
		t.Fatal(refs, err)
	}
	for key, value := range map[string]any{"role": "rd", "summary": "other", "requirement_ref": "old", "diff_refs": []string{"db", "da"}, "verification_refs": []string{"ra"}, "evidence_refs": []string{"extra"}, "repositories": []string{"a"}} {
		old, ok := input[key]
		input[key] = value
		task.Input, _ = json.Marshal(input)
		if _, err = c.reviewRefs(task, items); err == nil {
			t.Fatal(key)
		}
		if ok {
			input[key] = old
		} else {
			delete(input, key)
		}
	}
	task.Input, _ = json.Marshal(input)
	if _, err = c.reviewRefs(task, items[:1]); err == nil {
		t.Fatal("partial group")
	}
	items[1].TaskID = task.Task
	if _, err = c.reviewRefs(task, items); err == nil {
		t.Fatal("RD reuse")
	}
	items[1].TaskID = "rdb"
	items[1].ApprovalID = "changed"
	if _, err = c.reviewRefs(task, items); err == nil {
		t.Fatal("approval drift")
	}
}

type reviewTx struct {
	pgx.Tx
	calls int
}
type reviewRow struct{}

func (reviewRow) Scan(dest ...any) error                              { *dest[0].(*bool) = true; return nil }
func (tx *reviewTx) QueryRow(context.Context, string, ...any) pgx.Row { tx.calls++; return reviewRow{} }

func TestReviewGroupGate(t *testing.T) {
	tx := &reviewTx{}
	var calls int
	w := worker{cfg: config{Definition: "independent", ReviewSummary: "approved", Targets: map[string]target{"a": {}, "b": {}}}, review: &ReviewGates{
		Authorize: func(_ context.Context, _ pgx.Tx, items []repair.Passed, route repair.RD) error {
			calls++
			if len(items) != 2 || route.Route.Definition != "independent" || route.Summary != "approved" {
				t.Fatal("wrong scope")
			}
			if calls > 1 {
				return agent.ErrDenied
			}
			return nil
		},
	}}
	items := make([]repair.Passed, 2)
	if _, waiver, err := w.authorizeReview(t.Context(), tx, items); err != nil || waiver != "" {
		t.Fatal(err)
	}
	if _, _, err := w.authorizeReview(t.Context(), tx, items); err != agent.ErrDenied || calls != 2 || tx.calls != 4 {
		t.Fatal("revocation ignored")
	}
}

func TestReviewerLeaseAndRoute(t *testing.T) {
	w := worker{review: &ReviewGates{}, cfg: config{Definition: "reviewer", Alias: "independent", Provider: "provider", Version: 1, Instruction: "instruction"}}
	w.job.Stage, w.job.ID, w.job.Version, w.job.Token, w.job.Epoch = "review", "job", "version", 3, 4
	task := agent.Task{Request: agent.Request{Phase: "review", Key: "review:seal", Work: "job", Version: "version", WorkLease: 3, WriterEpoch: 4}, Route: agent.Route{Definition: "reviewer", Target: "independent", Provider: "provider", ProviderVersion: 1, Instruction: "instruction", Source: "corgi", Protocol: "a2a_1.0"}}
	w.cfg.Remote.Source = "corgi"
	task.Route.Pin.Version = 1
	check := func(task agent.Task, action string, want bool) {
		t.Helper()
		d, err := w.check(t.Context(), nil, w.scope, task, agent.Event{Action: action})
		if (err == nil) != want || d.Recovery != want || d.Egress {
			t.Fatal(action, d, err)
		}
	}
	check(task, "recover", true)
	check(task, "dispatch", false)
	check(task, "tool", false)
	for _, change := range []func(*agent.Task){
		func(x *agent.Task) { x.WorkLease-- },
		func(x *agent.Task) { x.WriterEpoch++ },
		func(x *agent.Task) { x.Phase = "repair" },
		func(x *agent.Task) { x.Route.Target = "author" },
		func(x *agent.Task) { x.Route.Tools = []string{"modify"} },
		func(x *agent.Task) { x.Route.Knowledge = []string{"other"} },
		func(x *agent.Task) { x.Route.Commands = []string{"cmd"} },
	} {
		x := task
		change(&x)
		check(x, "recover", false)
	}
}

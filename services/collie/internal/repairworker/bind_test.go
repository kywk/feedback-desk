package repairworker

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/repair"
)

func TestLookupBound(t *testing.T) {
	for _, tc := range []struct {
		first, next, want error
		calls             int
	}{
		{nil, nil, nil, 1}, {repair.ErrStopped, nil, repair.ErrStopped, 1},
		{repair.ErrReconciling, nil, nil, 2}, {repair.ErrReconciling, repair.ErrReconciling, repair.ErrReconciling, 2},
	} {
		calls := 0
		err := withLookup(t.Context(), func() error {
			calls++
			if calls == 1 {
				return tc.first
			}
			return tc.next
		})
		if calls != tc.calls || !errors.Is(err, tc.want) {
			t.Fatal(calls, err)
		}
	}
}

func TestLoadObjects(t *testing.T) {
	items := make([]repair.Passed, 2)
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	for i, id := range []string{"api", "web"} {
		p := &items[i]
		p.RepairID = id
		p.DiffID, p.ReportID = id+"-diff", id+"-report"
		p.Output.DiffDigest, p.Output.ReportDigest = digest(p.DiffID), digest(p.ReportID)
	}
	read := func(_ context.Context, x repair.Execution, id string) ([]byte, error) {
		if id != x.RepairID+"-diff" && id != x.RepairID+"-report" {
			t.Fatal("wrong execution")
		}
		return []byte(id), nil
	}
	objects, err := loadObjects(t.Context(), items, read)
	if err != nil || len(objects) != 4 {
		t.Fatal(err)
	}
	items[1].Output.ReportDigest = items[0].Output.ReportDigest
	if objects, err = loadObjects(t.Context(), items, read); err == nil || objects != nil {
		t.Fatal("partial or mismatched evidence")
	}
}

func TestReviewDeploymentPolicy(t *testing.T) {
	grant := &projectGrant{AuthorDefinition: "rd", AuthorPrincipal: "author", Checks: []string{"unit"}}
	w := worker{cfg: config{Definition: "review", ReviewerPrincipal: "independent", Alias: "reviewer", Provider: "provider", Version: 1, Instruction: "instruction", Deadline: time.Now().Add(time.Minute), Targets: map[string]target{"repo": {Approval: "approval", Delivery: grant}}}}
	w.review = &ReviewGates{Authorize: w.grants}
	var x repair.Passed
	x.Target.RepositoryID = "repo"
	x.Request.Checks = []string{"unit"}
	x.Output.PassedChecks = []string{"unit"}
	x.ApprovalID = "approval"
	tx := &reviewTx{}
	if _, waiver, err := w.authorizeReview(t.Context(), tx, []repair.Passed{x}); err != nil || waiver != "" || tx.calls != 2 {
		t.Fatal("group authorization", err)
	}
	rd := agent.Task{Route: agent.Route{Definition: "rd"}, Context: "author-session"}
	ai := agent.Task{Route: agent.Route{Definition: "review", Source: "corgi", Protocol: "a2a_1.0", Target: "reviewer", Provider: "provider", ProviderVersion: 1, Instruction: "instruction"}, Context: "independent-session"}
	w.cfg.Remote.Source = "corgi"
	ai.Route.Pin.Version = 1
	policy, err := w.member(t.Context(), tx, w.scope, x, rd, &ai)
	if err != nil || policy.Author != "author" || policy.Reviewer != "independent" || len(policy.Checks) != 1 || policy.Checks[0] != "unit" {
		t.Fatal("member policy", err)
	}
	ai.Context = rd.Context
	if _, err = w.member(t.Context(), tx, w.scope, x, rd, &ai); err == nil {
		t.Fatal("shared session")
	}
	x.Output.PassedChecks = nil
	if _, _, err = w.authorizeReview(t.Context(), tx, []repair.Passed{x}); err == nil {
		t.Fatal("missing check")
	}
}

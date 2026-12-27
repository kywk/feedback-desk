package automation

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"airedale/internal/engineering"
	"airedale/internal/platform"
	"airedale/internal/repairobjects"
	"airedale/internal/review"
	"github.com/jackc/pgx/v5"
)

func TestEngineeringChain(t *testing.T) {
	id := func() string { return platform.NewID().String() }
	ticket, rd, reviewer, qa, plan := id(), id(), id(), id(), id()
	targets := []repairobjects.Target{
		{RepositoryID: id(), BaseCommit: "base1", AllowedPaths: []string{"src/a.go"}, DeployOrder: 1},
		{RepositoryID: id(), BaseCommit: "base2", AllowedPaths: []string{"src/b.go"}, DeployOrder: 2},
	}
	var history []engineeringHistory
	makeJob := func(stage, definition string) engineeringJob {
		j := engineeringJob{stage: stage}
		j.ticket, j.TaskID, j.AttemptID = ticket, id(), id()
		j.scope.InputRevision = "i1"
		j.Input.Summary = "案例"
		j.DefinitionID = definition
		j.Plan = review.Plan{SourceRevision: "1", PolicyVersion: 1}
		j.Targets = targets
		return j
	}
	for _, stage := range []string{"analysis", "plan", "repair", "diff", "qa"} {
		j := makeJob(stage, map[string]string{"analysis": rd, "plan": reviewer, "repair": rd, "diff": reviewer, "qa": qa}[stage])
		if err := j.prepare(history); err != nil {
			t.Fatal(stage, err)
		}
		step := engineeringHistory{Stage: stage, Attempt: j.AttemptID}
		switch stage {
		case "analysis":
			step.Output = json.RawMessage(`{"summary":"問題","proposed_changes":["變更"],"verification_plan":["測試"],"acceptance_criteria":["驗收"]}`)
		case "plan":
			if !slices.Equal(j.Input.DiffRefs, []string{history[0].Attempt}) || len(j.Input.VerificationRefs) != 0 {
				t.Fatal(j.Input)
			}
			j.Plan.ID = plan
			j.Plan.Evidence.IndependentRef = j.AttemptID
		case "repair":
			if j.Input.ApprovalRef != plan || len(j.Input.Repositories) != 2 {
				t.Fatal(j.Input)
			}
			for _, target := range targets {
				step.Proofs = append(step.Proofs, engineeringProof{RepositoryID: target.RepositoryID, AttemptID: j.AttemptID, Status: "passed", DiffID: id(), ReportID: id(), DiffDigest: "diff", ReportDigest: "report", ChangedPaths: target.AllowedPaths, PassedChecks: []string{"unit", "regression"}, Reclaimed: true})
			}
		case "diff":
			if j.Input.RequirementRef != plan || len(j.Input.DiffRefs) != 2 || len(j.Input.VerificationRefs) != 2 || j.Input.DiffRefs[0] != history[2].Proofs[0].DiffID {
				t.Fatal(j.Input)
			}
		case "qa":
			if len(j.Input.RunRefs) != 2 || j.Input.RunRefs[1] != history[2].Proofs[1].ReportID || !slices.Equal(j.Input.AcceptanceCriteria, []string{"驗收"}) {
				t.Fatal(j.Input)
			}
		}
		raw, err := json.Marshal(j.engineeringSnapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, &step.Snapshot); err != nil {
			t.Fatal(err)
		}
		if _, err = engineering.Encode(step.Snapshot.Input); err != nil {
			t.Fatal(stage, err)
		}
		history = append(history, step)
	}
	for _, test := range []struct {
		name, stage, actor string
		n                  int
	}{
		{"skip approval", "repair", rd, 1}, {"skip execution", "diff", reviewer, 2}, {"skip review", "qa", qa, 3}, {"self review", "plan", rd, 1}, {"same executor", "repair", reviewer, 2}, {"reuse RD", "diff", rd, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			j := makeJob(test.stage, test.actor)
			if !errors.Is(j.prepare(history[:test.n]), ErrFenced) {
				t.Fatal("accepted invalid predecessor")
			}
		})
	}
	for _, mutation := range []func(*engineeringProof){
		func(p *engineeringProof) { p.RepositoryID = targets[0].RepositoryID },
		func(p *engineeringProof) { p.AttemptID = id() },
		func(p *engineeringProof) { p.PassedChecks = []string{"unit"} },
		func(p *engineeringProof) { p.Status = "failed" },
		func(p *engineeringProof) { p.Reclaimed = false },
		func(p *engineeringProof) { p.ChangedPaths = []string{"src/b_test.go"} },
		func(p *engineeringProof) { p.ReportID = p.DiffID },
	} {
		old := history[2].Proofs[1]
		mutation(&history[2].Proofs[1])
		j := makeJob("qa", qa)
		if !errors.Is(j.prepare(history[:4]), ErrFenced) {
			t.Fatal("accepted invalid evidence")
		}
		history[2].Proofs[1] = old
	}
	history[2].Proofs = history[2].Proofs[:1]
	j := makeJob("diff", reviewer)
	if !errors.Is(j.prepare(history[:3]), ErrFenced) {
		t.Fatal("accepted partial batch")
	}
}

func TestEngineeringProposal(t *testing.T) {
	raw := json.RawMessage(`{"proposed_changes":["a"],"verification_plan":["b"],"acceptance_criteria":["c"]}`)
	r := engineering.Result{Risk: "R3", ProposedChanges: []string{"a"}, VerificationPlan: []string{"b"}, AcceptanceCriteria: []string{"c"}}
	if !matchesProposal(r, raw, "R3") || matchesProposal(r, raw, "R2") {
		t.Fatal("risk drift")
	}
	for _, field := range []*[]string{&r.ProposedChanges, &r.VerificationPlan, &r.AcceptanceCriteria} {
		old := *field
		*field = []string{"changed"}
		if matchesProposal(r, raw, "R3") {
			t.Fatal("changed repair plan")
		}
		*field = old
	}
}

type engineeringRecoveryTx struct {
	pgx.Tx
	phase string
}

func (tx engineeringRecoveryTx) QueryRow(context.Context, string, ...any) pgx.Row { return tx }
func (tx engineeringRecoveryTx) Scan(dest ...any) error {
	*dest[0].(*string) = tx.phase
	*dest[3].(*string) = engineeringHolder
	*dest[4].(*bool) = true
	return nil
}

// No Exec is implemented: even an expired push lease requires an authenticated
// remote observation, not a synthetic stop from the generic pull sweeper.
func TestEngineeringSweep(t *testing.T) {
	for _, phase := range []string{"claimed", "sent_unknown", "running"} {
		if err := Reconcile(t.Context(), engineeringRecoveryTx{phase: phase}, "org", "ws", "id"); err != nil {
			t.Fatal(err)
		}
	}
}

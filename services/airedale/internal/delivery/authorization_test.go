package delivery

import (
	"encoding/json"
	"strings"
	"testing"

	"airedale/internal/engineering"
	"airedale/internal/platform"
	"airedale/internal/repairobjects"
	"airedale/internal/review"
)

func history(t *testing.T) (batch, []step, review.Plan, []repairobjects.Target) {
	t.Helper()
	id := func() string { return platform.NewID().String() }
	b := batch{scope: repairobjects.Scope{TicketID: id(), InputRevision: "i1"}}
	p := review.Plan{ID: id(), TicketID: b.scope.TicketID, InputRevision: "i1", PolicyVersion: 1, Risk: "R1", IndependentReview: true, Revision: id(), Evidence: review.Evidence{IndependentRef: id()}}
	var targets []repairobjects.Target
	var proofs []proof
	var repos, diffs, reports []string
	repair := id()
	for n := 1; n <= 2; n++ {
		repo, diff, report := id(), id(), id()
		repos = append(repos, repo)
		diffs = append(diffs, diff)
		reports = append(reports, report)
		base := strings.Repeat("a", 40)
		paths := []string{"src/add.go"}
		targets = append(targets, repairobjects.Target{RepositoryID: repo, DeployOrder: n, AllowedPaths: paths, BaseCommit: base, Branch: "main"})
		p.Bases = append(p.Bases, review.Base{RepositoryID: repo, Revision: base})
		proofs = append(proofs, proof{RepositoryID: repo, AttemptID: repair, Reclaimed: true, Status: "passed", ChangedPaths: paths, PassedChecks: []string{"unit", "regression"}, DiffID: diff, ReportID: report, DiffDigest: "diff", ReportDigest: "report"})
	}
	var h []step
	for j, stage := range stages {
		in := engineering.Input{TicketRef: p.TicketID, InputRevision: p.InputRevision, TaskRef: id(), AttemptRef: []string{p.Revision, p.Evidence.IndependentRef, repair, id(), id()}[j], Stage: stage, InstructionRevision: "engineering-v1", PolicyRevision: "1", Mode: "controlled_repair", MaxRisk: 2, Summary: "合成", EvidenceRefs: []string{"report:" + p.TicketID + ":1"}}
		out := map[string]any{"schema_version": "1.0", "summary": "合成", "task_ref": in.TaskRef, "attempt_ref": in.AttemptRef, "input_revision": "i1", "policy_revision": "1", "instruction_revision": in.InstructionRevision}
		switch stage {
		case "analysis", "repair":
			in.Role, in.Repositories, in.AcceptanceCriteria = "rd", repos, []string{"回歸"}
			out["stage"], out["risk_level"], out["root_cause"] = stage, p.Risk, "原因"
			out["repositories"], out["acceptance_criteria"] = repos, in.AcceptanceCriteria
			out["proposed_changes"], out["verification_plan"] = []string{"變更"}, []string{"測試"}
			assessment := map[string]engineering.Factor{}
			for _, key := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
				assessment[key] = engineering.Factor{Score: 2, Reason: "合成", EvidenceRefs: in.EvidenceRefs}
			}
			out["assessment"] = assessment
			if stage == "repair" {
				in.ApprovalRef = p.ID
				out["diff_refs"] = []string{id(), id()}
			}
		case "plan", "diff":
			in.Role, in.RequirementRef, in.DiffRefs = "reviewer", p.TicketID, []string{p.Revision}
			if stage == "diff" {
				in.RequirementRef, in.DiffRefs, in.VerificationRefs = p.ID, diffs, reports
			}
			in.EvidenceRefs = append(append(in.EvidenceRefs, in.DiffRefs...), in.VerificationRefs...)
			out["diff_refs"], out["verdict"], out["findings"] = in.DiffRefs, "pass", []string{}
		case "qa":
			in.Role, in.RunRefs, in.EvidenceRefs, in.AcceptanceCriteria = "qa", reports, reports, []string{"回歸"}
			out["run_refs"], out["outcome"], out["coverage"], out["gaps"] = reports, "passed", in.AcceptanceCriteria, []string{}
		}
		out["role"], out["evidence_refs"] = in.Role, in.EvidenceRefs
		raw, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		h = append(h, step{Stage: stage, Role: in.Role, Task: in.TaskRef, Attempt: in.AttemptRef, Snapshot: snapshot{Input: in, Targets: targets, Plan: p}, Output: raw})
	}
	h[2].Proofs = proofs
	return b, h, p, targets
}

func TestReviewedBatch(t *testing.T) {
	b, h, p, targets := history(t)
	if err := b.validate(h, p.ID, targets); err != nil {
		t.Fatal(err)
	}
	if len(b.inputs) != 2 || b.inputs[1].DiffID != h[2].Proofs[1].DiffID || b.inputs[0].AttemptID != h[2].Attempt {
		t.Fatal("incorrect repair binding")
	}
	for name, change := range map[string]func([]step){
		"stale attempt":    func(h []step) { h[1].Attempt = h[0].Attempt },
		"stale target":     func(h []step) { h[3].Snapshot.Targets = nil },
		"stale approval":   func(h []step) { h[2].Snapshot.Input.ApprovalRef = h[0].Attempt },
		"unreclaimed":      func(h []step) { h[2].Proofs[0].Reclaimed = false },
		"different report": func(h []step) { h[2].Proofs[1].ReportID = h[0].Attempt },
		"foreign path":     func(h []step) { h[2].Proofs[0].ChangedPaths = []string{"src/other.go"} },
		"qa failure":       func(h []step) { h[4].Output = []byte(strings.Replace(string(h[4].Output), "passed", "failed", 1)) },
	} {
		t.Run(name, func(t *testing.T) {
			b, h, p, targets := history(t)
			change(h)
			if b.validate(h, p.ID, targets) == nil {
				t.Fatal("accepted invalid repair")
			}
		})
	}
}

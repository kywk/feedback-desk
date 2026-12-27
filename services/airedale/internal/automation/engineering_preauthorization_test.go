package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"airedale/internal/engineering"
	"airedale/internal/platform"
	"airedale/internal/repairobjects"
	"airedale/internal/review"
	"github.com/jackc/pgx/v5"
)

// No Exec: the autonomous path cannot manufacture a decision or receipt.
type decisionTx struct {
	pgx.Tx
	state string
	plan  review.Plan
}

type missingDecision struct{}

func (missingDecision) Scan(...any) error { return pgx.ErrNoRows }

func (tx decisionTx) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if args[0] != tx.plan.TicketID || args[1] != tx.state || args[2] != false {
		return missingDecision{}
	}
	return tx
}

func (tx decisionTx) Scan(dest ...any) error {
	p := tx.plan
	for i, v := range []any{p.ID, p.Revision, p.Scope, p.Risk, p.Round, p.SourceRevision, p.InputRevision, p.ControlVersion, p.BindingVersion, p.PolicyVersion, p.Bases, p.Evidence, p.IndependentReview} {
		reflect.ValueOf(dest[i]).Elem().Set(reflect.ValueOf(v))
	}
	return json.Unmarshal([]byte(`{"enabled":true,"mode":"autonomous_repair","maxRisk":3}`), dest[13])
}

func TestEngineeringAutonomous(t *testing.T) {
	for _, risk := range []string{"R1", "R2"} {
		t.Run(risk, func(t *testing.T) {
			id := func() string { return platform.NewID().String() }
			encode := func(v any) []byte {
				t.Helper()
				b, err := json.Marshal(v)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			g := review.Grant{OrganizationID: id(), WorkspaceID: id(), RepositoryID: id(), Branch: "main", BaseCommit: strings.Repeat("a", 40), AllowedPaths: []string{"src/a.go"}, PolicyVersion: 1, Risk: risk, ExpiresAt: time.Now().UTC().Add(time.Hour)}
			file := filepath.Join(t.TempDir(), "grant.json")
			t.Setenv("AIREDALE_REPAIR_PREAUTH", file)
			if err := os.WriteFile(file, encode(g), 0600); err != nil {
				t.Fatal(err)
			}
			ticket, rd, reviewer, qa := id(), id(), id(), id()
			scope := repairobjects.Scope{OrganizationID: g.OrganizationID, WorkspaceID: g.WorkspaceID, TicketID: ticket, InputRevision: "i1"}
			target := repairobjects.Target{RepositoryID: g.RepositoryID, Branch: g.Branch, BaseCommit: g.BaseCommit, AllowedPaths: g.AllowedPaths, DeployOrder: 1}
			var h []engineeringHistory
			var j engineeringJob
			for _, stage := range engineeringStages {
				j = engineeringJob{stage: stage, scope: scope}
				j.ticket, j.TaskID, j.AttemptID = ticket, id(), id()
				j.Targets = []repairobjects.Target{target}
				j.DefinitionID = map[string]string{"rd": rd, "reviewer": reviewer, "qa": qa}[roleFor(stage)]
				j.Plan = review.Plan{TicketID: ticket, SourceRevision: "1", InputRevision: "i1", PolicyVersion: 1}
				j.Input = engineering.Input{Mode: "autonomous_repair", AutoScore: 9, MaxRisk: 3, Summary: "合成"}
				if err := j.prepare(h); err != nil {
					t.Fatal(stage, err)
				}
				in := j.Input
				step := engineeringHistory{Stage: stage, Attempt: j.AttemptID}
				out := map[string]any{"schema_version": "1.0", "summary": "合成", "role": in.Role, "input_revision": "i1", "task_ref": j.TaskID, "attempt_ref": j.AttemptID, "policy_revision": "1", "instruction_revision": in.InstructionRevision, "evidence_refs": in.EvidenceRefs}
				if stage == "plan" {
					j.Plan.ID, j.Plan.Revision, j.Plan.Risk = id(), h[0].Attempt, risk
					j.Plan.Scope = "合成"
					j.Plan.IndependentReview = true
					j.Plan.Bases = []review.Base{{RepositoryID: g.RepositoryID, Revision: g.BaseCommit}}
					j.Plan.Evidence = review.Evidence{Refs: []string{h[0].Attempt}, IndependentRef: j.AttemptID, Impact: "合成"}
					j.Preauthorization = j.candidate(h[0])
					if j.Preauthorization == nil || j.Preauthorization.Confidence != 10 {
						t.Fatal("no candidate")
					}
				} else if len(h) > 1 {
					j.Preauthorization = h[1].Snapshot.Preauthorization
				}
				switch in.Role {
				case "rd":
					out["stage"], out["risk_level"], out["root_cause"] = stage, risk, "原因"
					out["repositories"], out["acceptance_criteria"] = in.Repositories, in.AcceptanceCriteria
					out["proposed_changes"], out["verification_plan"] = []string{"變更"}, []string{"測試"}
					factors := map[string]engineering.Factor{}
					for _, key := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
						factors[key] = engineering.Factor{Score: 2, Reason: "合成", EvidenceRefs: in.EvidenceRefs}
					}
					out["assessment"] = factors
					if stage == "repair" {
						out["diff_refs"] = []string{id()}
						step.Proofs = []engineeringProof{{DiffID: id(), ReportID: id(), RepositoryID: g.RepositoryID, AttemptID: j.AttemptID, Status: "passed", Reclaimed: true, DiffDigest: "diff", ReportDigest: "report", PassedChecks: []string{"unit", "regression"}, ChangedPaths: g.AllowedPaths}}
					}
				case "reviewer":
					out["diff_refs"], out["verdict"], out["findings"] = in.DiffRefs, "pass", []string{}
				case "qa":
					out["run_refs"], out["coverage"], out["gaps"], out["outcome"] = in.RunRefs, in.AcceptanceCriteria, []string{}, "passed"
				}
				step.Output = encode(out)
				if err := json.Unmarshal(encode(j.engineeringSnapshot), &step.Snapshot); err != nil {
					t.Fatal(err)
				}
				h = append(h, step)
				if len(h) >= 2 && !j.validAutonomousHistory(h) {
					t.Fatal("history denied", stage)
				}
			}
			for _, state := range []string{"pending", "approved", "rejected", "changes_requested"} {
				probe := j
				probe.stage = "repair"
				probe.Preauthorization = nil
				tx := decisionTx{state: state, plan: j.Plan}
				ok, err := probe.authorizedPlan(t.Context(), tx, h[:2], true)
				if err != nil || ok != (state == "pending" || state == "approved") || ok && (probe.Preauthorization != nil) != (state == "pending") {
					t.Fatal(state, err)
				}
				if state == "pending" {
					tx.state = "changes_requested"
					if ok, err := probe.authorizedPlan(t.Context(), tx, h[:2], false); ok || err != nil {
						t.Fatal("in-flight veto", err)
					}
				}
			}
			for name, mutate := range map[string]func(*engineeringJob, []engineeringHistory){
				"controlled":             func(j *engineeringJob, _ []engineeringHistory) { j.Input.Mode = "controlled_repair" },
				"multi":                  func(j *engineeringJob, _ []engineeringHistory) { j.Targets = append(j.Targets, target) },
				"risk floor":             func(j *engineeringJob, _ []engineeringHistory) { j.RiskFloor = 3 },
				"unconfigured threshold": func(j *engineeringJob, _ []engineeringHistory) { j.Input.AutoScore = 0 },
				"self review":            func(_ *engineeringJob, h []engineeringHistory) { h[1].Snapshot.DefinitionID = rd },
				"review veto": func(_ *engineeringJob, h []engineeringHistory) {
					h[1].Output = bytes.Replace(h[1].Output, []byte(`"pass"`), []byte(`"changes_requested"`), 1)
				},
				"lower confidence": func(_ *engineeringJob, h []engineeringHistory) {
					h[0].Output = bytes.Replace(h[0].Output, []byte(`"score":2`), []byte(`"score":1`), 2)
				},
				"repair downgrade": func(_ *engineeringJob, h []engineeringHistory) {
					h[2].Output = bytes.Replace(h[2].Output, []byte(`"score":2`), []byte(`"score":1`), 2)
				},
				"proof drift": func(_ *engineeringJob, h []engineeringHistory) {
					h[2].Proofs = []engineeringProof{{DiffID: id(), ReportID: id()}}
				},
				"missing audit": func(_ *engineeringJob, h []engineeringHistory) { h[3].Snapshot.Preauthorization = nil },
			} {
				probe, history := j, append([]engineeringHistory(nil), h...)
				mutate(&probe, history)
				if probe.validAutonomousHistory(history) {
					t.Error("accepted", name)
				}
			}
			if err := os.WriteFile(file, append(encode(g), ' '), 0600); err != nil {
				t.Fatal(err)
			}
			if j.validAutonomousHistory(h) {
				t.Fatal("replaced grant")
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if j.validAutonomousHistory(h) {
				t.Fatal("revoked grant")
			}
		})
	}
}

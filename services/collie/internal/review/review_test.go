package review

import (
	"context"
	"errors"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/queue"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type sample struct {
	v      Reviewer
	p      repair.Passed
	policy Policy
	rd, ai agent.Task
	r      repair.Review
}

func fixture() *sample {
	f := &sample{
		v:      Reviewer{Job: queue.Job{ID: "review", Token: 3}, Diff: []byte("diff"), Report: []byte("report")},
		policy: Policy{Author: "alice", Reviewer: "bob", Checks: []string{"unit", "lint"}},
	}
	p := &f.p
	p.RepairID, p.TaskID, p.ApprovalID, p.TicketID, p.VersionID, p.PolicyID, p.WriterEpoch, p.Risk = "repair", "rd", "approval", "ticket", "version", "policy", 4, "R2"
	p.Target.RepositoryID, p.Target.BaseCommit, p.Target.AllowedPaths = "repo", "base", []string{"src/a"}
	p.Request = repair.Request{Version: "1", Network: "none", BaseCommit: "base", AttemptID: "attempt", AllowedPaths: []string{"src/a"}, Checks: []string{"unit", "lint"}}
	p.Output = repair.Output{Version: "1", Status: "passed", Reclaimed: true, BaseCommit: "base", AttemptID: "attempt", ChangedPaths: []string{"src/a"}, PassedChecks: []string{"unit", "lint"}, DiffDigest: hash(f.v.Diff), ReportDigest: hash(f.v.Report)}
	p.DiffID, p.ReportID = "diff-id", "report-id"
	task := func(id, phase string) agent.Task {
		return agent.Task{Request: agent.Request{Task: id, Work: phase, Phase: phase, Version: "version", Policy: "policy", WriterEpoch: 4, WorkLease: 3},
			Route: agent.Route{Definition: id}, State: "completed", Lease: 3, Attempt: id + "-attempt", ReceiptID: id + "-receipt", Context: id + "-context", External: id + "-external", Proof: "proof"}
	}
	f.rd = task("rd", "repair")
	f.rd.Key = "repair:repair"
	f.rd.Input = []byte(`{"role":"rd","stage":"repair","ticket_ref":"ticket","task_ref":"rd","attempt_ref":"rd-attempt","approval_ref":"approval","repositories":["repo"]}`)
	f.ai = task("ai", "review")
	f.ai.Input = []byte(`{"role":"reviewer","ticket_ref":"ticket","task_ref":"ai","attempt_ref":"ai-attempt","requirement_ref":"version","diff_refs":["diff-id"],"verification_refs":["report-id"]}`)
	f.ai.Result = []byte(`{"role":"reviewer","task_ref":"ai","attempt_ref":"ai-attempt","diff_refs":["diff-id"],"verdict":"pass","findings":[]}`)
	f.r = repair.Review{TaskID: "ai", RepairID: "repair", AttemptID: "attempt", DiffDigest: p.Output.DiffDigest, ReportDigest: p.Output.ReportDigest, Verdict: "pass", Findings: []string{}}
	return f
}

func (f *sample) matches() bool { return f.v.matchesEvidence(f.p, f.policy, f.rd, &f.ai, &f.r) }

func TestRisk(t *testing.T) {
	for _, risk := range []string{"R0", "R1", "R2", "R3", "R4", ""} {
		f := fixture()
		f.p.Risk = risk
		if f.matches() != (risk == "R1" || risk == "R2" || risk == "R3") {
			t.Fatal(risk)
		}
		if f.v.matchesEvidence(f.p, f.policy, f.rd, nil, nil) {
			t.Fatal("implicit skip", risk)
		}
		f.policy.SkipReason = "explicit-policy"
		if f.v.matchesEvidence(f.p, f.policy, f.rd, nil, nil) != (risk == "R1") {
			t.Fatal("skip", risk)
		}
	}
}

func TestMismatch(t *testing.T) {
	for name, change := range map[string]func(*sample){
		"extra evidence": func(f *sample) {
			f.ai.Result = []byte(strings.Replace(string(f.ai.Result), "{", `{"evidence_refs":["outside"],`, 1))
		},
		"old attempt lease": func(f *sample) { f.ai.Lease-- },
		"approval":          func(f *sample) { f.p.Risk = "R3"; f.p.ApprovalID = "" },
		"wrong repair":      func(f *sample) { f.r.RepairID = "other" },
		"stale attempt":     func(f *sample) { f.r.AttemptID = "old" },
		"wrong task":        func(f *sample) { f.r.TaskID = "rd" },
		"diff":              func(f *sample) { f.v.Diff = []byte("changed") },
		"report":            func(f *sample) { f.v.Report = nil },
		"diff digest":       func(f *sample) { f.r.DiffDigest = "other" },
		"report digest":     func(f *sample) { f.r.ReportDigest = "other" },
		"outside":           func(f *sample) { f.p.Output.ChangedPaths = []string{"src/b"} },
		"check order":       func(f *sample) { f.p.Output.PassedChecks = []string{"lint", "unit"} },
		"weakened":          func(f *sample) { f.p.Request.Checks = []string{"unit"}; f.p.Output.PassedChecks = f.p.Request.Checks },
		"not reclaimed":     func(f *sample) { f.p.Output.Reclaimed = false },
		"self":              func(f *sample) { f.policy.Reviewer = f.policy.Author },
		"session":           func(f *sample) { f.ai.Context = f.rd.Context },
		"instance":          func(f *sample) { f.ai.Route.Instance = "same"; f.rd.Route.Instance = "same" },
		"definition":        func(f *sample) { f.ai.Route.Definition = f.rd.Route.Definition },
		"attempt":           func(f *sample) { f.ai.Attempt = f.rd.Attempt },
		"receipt":           func(f *sample) { f.ai.ReceiptID = f.rd.ReceiptID },
		"missing proof":     func(f *sample) { f.ai.Proof = " " },
		"wrong epoch":       func(f *sample) { f.ai.WriterEpoch++ },
		"old lease":         func(f *sample) { f.ai.WorkLease-- },
		"unfinished":        func(f *sample) { f.ai.State = "running" },
		"tool":              func(f *sample) { f.ai.Route.Tools = []string{"write"} },
		"hidden finding":    func(f *sample) { f.ai.Result = []byte(strings.Replace(string(f.ai.Result), "[]", `["stop"]`, 1)) },
		"fake pass":         func(f *sample) { f.ai.Result = []byte(strings.Replace(string(f.ai.Result), "pass", "blocked", 1)) },
	} {
		t.Run(name, func(t *testing.T) {
			f := fixture()
			change(f)
			if f.matches() {
				t.Fatal("accepted")
			}
		})
	}
	for _, ref := range []string{"version", "diff-id", "report-id", "reviewer", "ticket", "ai-attempt"} {
		f := fixture()
		f.ai.Input = []byte(strings.ReplaceAll(string(f.ai.Input), `"`+ref+`"`, `"wrong"`))
		if f.matches() {
			t.Fatal(ref)
		}
	}
}

type auditTx struct {
	pgx.Tx
	writes []string
}

func (tx *auditTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	tx.writes = append(tx.writes, sql)
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func TestRecord(t *testing.T) {
	for _, verdict := range []string{"pass", "blocked", "changes_requested", "finding", "skip"} {
		t.Run(verdict, func(t *testing.T) {
			f := fixture()
			tx := new(auditTx)
			if verdict == "skip" {
				f.policy.SkipReason = "explicit-policy"
				if err := f.v.record(t.Context(), tx, f.p, f.policy, nil, nil); err != nil || len(tx.writes) != 1 || !strings.Contains(tx.writes[0], "workflow_events") {
					t.Fatal(err)
				}
				return
			}
			if verdict == "finding" {
				f.r.Findings = []string{"stop"}
				f.ai.Result = []byte(strings.Replace(string(f.ai.Result), "[]", `["stop"]`, 1))
			} else {
				f.r.Verdict = verdict
				f.ai.Result = []byte(strings.Replace(string(f.ai.Result), "pass", verdict, 1))
			}
			if !f.matches() {
				t.Fatal("expected authenticated decision")
			}
			err := f.v.record(t.Context(), tx, f.p, f.policy, &f.ai, &f.r)
			if len(tx.writes) != 2 || (verdict == "pass" && err != nil) || (verdict != "pass" && !errors.Is(err, ErrManual)) {
				t.Fatal(err)
			}
		})
	}
}

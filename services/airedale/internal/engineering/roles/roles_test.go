package roles

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func id(n int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012d", n) }

func fixture(stage string) (Input, map[string]any) {
	i := Input{Stage: stage, TicketRef: id(1), TaskRef: id(2), AttemptRef: id(3), PolicyRevision: "2", InputRevision: "i1",
		InstructionRevision: "engineering-v1", Summary: "合成需求", EvidenceRefs: []string{"report:" + id(1) + ":1"},
		Mode: "autonomous_repair", MaxRisk: 3, AutoScore: 8}
	o := map[string]any{"schema_version": "1.0", "summary": "合成結果", "input_revision": i.InputRevision,
		"task_ref": i.TaskRef, "attempt_ref": i.AttemptRef, "policy_revision": i.PolicyRevision, "instruction_revision": i.InstructionRevision}
	switch stage {
	case "analysis", "repair":
		i.Role = "rd"
		i.Repositories = []string{id(4)}
		i.AcceptanceCriteria = []string{"不得再現"}
		if stage == "repair" {
			i.ApprovalRef = id(5)
			o["diff_refs"] = []string{id(6)}
		}
		o["stage"], o["risk_level"], o["root_cause"] = stage, "R1", "缺少輸入檢查"
		o["repositories"], o["acceptance_criteria"] = i.Repositories, i.AcceptanceCriteria
		o["proposed_changes"], o["verification_plan"] = []string{"檢查輸入"}, []string{"驗證回歸"}
		a := map[string]Factor{}
		for _, k := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
			a[k] = Factor{2, "已查驗", i.EvidenceRefs}
		}
		o["assessment"] = a
	case "plan", "diff":
		i.Role, i.RequirementRef = "reviewer", i.TicketRef
		i.DiffRefs = []string{id(7)}
		if stage == "diff" {
			i.DiffRefs = []string{id(8), id(9)}
			i.VerificationRefs = []string{id(10), id(11)}
		}
		i.EvidenceRefs = slices.Concat(i.EvidenceRefs, i.DiffRefs, i.VerificationRefs)
		o["diff_refs"], o["findings"], o["verdict"] = i.DiffRefs, []string{}, "pass"
	case "qa":
		i.Role = "qa"
		i.RunRefs = []string{id(10), id(11)}
		i.EvidenceRefs = i.RunRefs
		i.AcceptanceCriteria = []string{"不得再現"}
		o["run_refs"], o["coverage"], o["gaps"], o["outcome"] = i.RunRefs, i.AcceptanceCriteria, []string{}, "passed"
	}
	o["role"], o["evidence_refs"] = i.Role, i.EvidenceRefs
	return i, o
}

func marshal(t *testing.T, o any) json.RawMessage {
	t.Helper()
	b, e := json.Marshal(o)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestWire(t *testing.T) {
	for _, stage := range []string{"analysis", "plan", "repair", "diff", "qa"} {
		t.Run(stage, func(t *testing.T) {
			i, o := fixture(stage)
			b, e := Encode(i)
			if e != nil {
				t.Fatal(e)
			}
			decoded, e := Decode(b)
			if e != nil || decoded.Stage != stage || decoded.Mode != "" || decoded.MaxRisk != 0 {
				t.Fatal(decoded, e)
			}
			if result, e := Validate(decoded, marshal(t, o)); e != nil || result.Pass != (i.Role != "rd") {
				t.Fatal(result, e)
			}
			for _, field := range []string{`"auto_score":0`, `"max_risk":0`, `"risk_floor":0`, `"mode":"observe"`, `"tools":[]`, `"summary":"重複"`} {
				if _, e := Decode([]byte("{" + field + "," + string(b[1:]))); e == nil {
					t.Fatal(field)
				}
			}
			for _, key := range strings.Fields("task_ref attempt_ref input_revision policy_revision instruction_revision schema_version role summary evidence_refs") {
				v := o[key]
				o[key] = "stale"
				if key == "summary" {
					o[key] = "token=synthetic"
				}
				if _, e := Validate(i, marshal(t, o)); e == nil {
					t.Fatal(key)
				}
				o[key] = v
			}
		})
	}
}

func TestScoreAndRisk(t *testing.T) {
	for _, c := range []struct {
		mode, risk, scores        string
		floor, maxRisk, threshold int
		decision                  string
		review                    bool
	}{
		{"observe", "R1", "22222", 0, 3, 8, "proposal", false},
		{"collaborative", "R1", "22221", 0, 3, 8, "proposal", false},
		{"controlled_repair", "R1", "22222", 0, 3, 8, "approval_required", false},
		{"autonomous_repair", "R0", "22222", 1, 3, 8, "proposal", false},
		{"autonomous_repair", "R1", "11110", 0, 3, 8, "supplement", false},
		{"autonomous_repair", "R1", "11111", 0, 3, 8, "engineer_review", false},
		{"autonomous_repair", "R1", "22220", 0, 3, 8, "supplement", false},
		{"autonomous_repair", "R1", "22211", 0, 3, 9, "approval_required", false},
		{"autonomous_repair", "R1", "22211", 0, 3, 8, "repair_candidate", false},
		{"autonomous_repair", "R2", "22222", 0, 3, 8, "repair_candidate", true},
		{"autonomous_repair", "R2", "22222", 0, 1, 8, "proposal", true},
		{"autonomous_repair", "R1", "22222", 3, 3, 8, "approval_required", true},
		{"autonomous_repair", "R3", "22221", 0, 3, 8, "approval_required", true},
		{"autonomous_repair", "R4", "22222", 0, 4, 8, "proposal", false},
	} {
		i, o := fixture("analysis")
		i.Mode, i.MaxRisk, i.RiskFloor, i.AutoScore = c.mode, c.maxRisk, c.floor, c.threshold
		o["risk_level"] = c.risk
		a := o["assessment"].(map[string]Factor)
		total := 0
		for n, k := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
			score := int(c.scores[n] - '0')
			total += score
			a[k] = Factor{score, "合成理由", i.EvidenceRefs}
		}
		r, e := Validate(i, marshal(t, o))
		if e != nil || r.Confidence != total || r.Decision != c.decision || r.IndependentReview != c.review ||
			r.Pass != (c.decision == "approval_required" || c.decision == "repair_candidate") {
			t.Fatal(c, r, e)
		}
	}
}

func TestRDContract(t *testing.T) {
	i, o := fixture("analysis")
	raw := string(marshal(t, o))
	for _, replacement := range []string{`"extra":0`, `"score":null`, `"score":1,"score":2`, `"Score":1`, `"score":3`, `"score":-1`, `"score":1,"reason":"偽造"`} {
		if _, e := Validate(i, []byte(strings.Replace(raw, `"score":2`, replacement, 1))); e == nil {
			t.Fatal(replacement)
		}
	}
	for _, bad := range []string{raw + "{}", strings.Replace(raw, "已查驗", "https://example.invalid", 1), strings.Replace(raw, "已查驗", " ", 1), strings.Replace(raw, `"stage"`, `"total":10,"stage"`, 1)} {
		if _, e := Validate(i, []byte(bad)); e == nil {
			t.Fatal("invalid output")
		}
	}
	a := o["assessment"].(map[string]Factor)
	a["implementation"] = Factor{2, "合成", []string{id(42)}}
	if _, e := Validate(i, marshal(t, o)); e == nil {
		t.Fatal("foreign evidence")
	}
	a["implementation"] = Factor{2, "合成", []string{}}
	if r, e := Validate(i, marshal(t, o)); e != nil || r.Pass || r.Decision != "supplement" || r.Confidence != 10 {
		t.Fatal(r, e)
	}
}

func TestOrderedRepair(t *testing.T) {
	i, o := fixture("repair")
	i.Repositories = []string{id(4), id(9)}
	o["repositories"] = i.Repositories
	o["diff_refs"] = []string{id(6), id(7)}
	if r, e := Validate(i, marshal(t, o)); e != nil || !r.Pass || r.Decision != "approval_required" {
		t.Fatal(r, e)
	}
	for field, value := range map[string][]string{"repositories": {id(9), id(4)}, "acceptance_criteria": {"變更"}, "diff_refs": {id(6), id(6)}} {
		prev := o[field]
		o[field] = value
		if _, e := Validate(i, marshal(t, o)); e == nil {
			t.Fatal(field)
		}
		o[field] = prev
	}
	i.ApprovalRef = ""
	if _, e := Encode(i); e == nil {
		t.Fatal("missing approval")
	}
}

func TestIndependentReview(t *testing.T) {
	i, o := fixture("diff")
	_, plan := fixture("plan")
	if _, e := Validate(i, marshal(t, plan)); e == nil {
		t.Fatal("reused plan")
	}
	for field, value := range map[string]any{"findings": []string{"未解決"}, "verdict": "blocked", "evidence_refs": i.DiffRefs} {
		prev := o[field]
		o[field] = value
		if r, e := Validate(i, marshal(t, o)); e != nil || r.Pass {
			t.Fatal(field, r, e)
		}
		o[field] = prev
	}
	i.DiffRefs[0] = i.AttemptRef
	if _, e := Encode(i); e == nil {
		t.Fatal("self review")
	}
}

func TestQARequiresEveryRun(t *testing.T) {
	i, o := fixture("qa")
	for field, value := range map[string][]string{"coverage": {"未要求的測試"}, "gaps": {"漏測"}, "run_refs": {id(10)}, "evidence_refs": {id(11)}} {
		prev := o[field]
		o[field] = value
		if _, e := Validate(i, marshal(t, o)); e == nil {
			t.Fatal(field)
		}
		o[field] = prev
	}
	i.RunRefs = nil
	o["run_refs"] = []string{}
	if _, e := Validate(i, marshal(t, o)); e == nil {
		t.Fatal("no execution")
	}
	for _, status := range []string{"plan", "inconclusive", "failed"} {
		o["outcome"] = status
		if r, e := Validate(i, marshal(t, o)); e != nil || r.Pass {
			t.Fatal(status, r, e)
		}
	}
}

func TestSnapshotPolicyAndGaps(t *testing.T) {
	i, o := fixture("analysis")
	i.RiskFloor = 3
	var restored Input
	if err := json.Unmarshal(marshal(t, i), &restored); err != nil {
		t.Fatal(err)
	}
	r, err := Validate(restored, marshal(t, o))
	if err != nil || r.Risk != "R3" || !r.IndependentReview || r.Decision != "approval_required" {
		t.Fatal(r, err)
	}
	o["pending_decisions"] = []string{}
	for _, field := range []string{"pending_decisions", "verification_plan", "acceptance_criteria", "proposed_changes"} {
		old := o[field]
		o[field] = []string{}
		if field == "pending_decisions" {
			o[field] = []string{"未確認"}
		}
		if r, e := Validate(i, marshal(t, o)); e != nil || r.Pass || r.Decision != "supplement" || len(r.Gaps) == 0 {
			t.Fatal(field, r, e)
		}
		o[field] = old
	}
}

func TestStageAndScope(t *testing.T) {
	for _, stage := range []string{"plan", "diff", "qa", "repair", "analysis"} {
		i, _ := fixture(stage)
		i.Stage = "other"
		if _, e := Encode(i); e == nil {
			t.Fatal(stage)
		}
	}
	i, _ := fixture("diff")
	i.VerificationRefs = nil
	if _, e := Encode(i); e == nil {
		t.Fatal("missing verification")
	}
	i, _ = fixture("analysis")
	i.EvidenceRefs = []string{"https://example.invalid"}
	if _, e := Encode(i); e == nil {
		t.Fatal("external URL")
	}
	i, _ = fixture("analysis")
	i.RunRefs = []string{id(6)}
	if _, e := Encode(i); e == nil {
		t.Fatal("cross-role field")
	}
}

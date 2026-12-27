package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAnalysisEngineering(t *testing.T) {
	ticket, repo, plan := id(), id(), id()
	view := func() object {
		return object{"ticketId": ticket, "inputRevision": "i1", "policyRevision": "2", "history": []any{object{"review": object{"planId": plan}, "effective": false}}}
	}
	marshal := func(v any) []byte {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	makeStep := func(stage, role string) analysisStep {
		s := analysisStep{Provider: "synthetic", Alias: role, Stage: stage, Role: role, Task: id(), Attempt: id(), State: "passed", Mode: "controlled_repair", MaxRisk: 3, AutoScore: 8}
		if err := json.Unmarshal(marshal(object{"DefinitionID": id(), "RiskFloor": 2,
			"Targets": []object{{"RepositoryID": repo, "BaseCommit": "base", "DeployOrder": 1, "AllowedPaths": []string{"a", "b"}}},
			"Pins":    []object{{"RepositoryID": repo, "RuleVersion": 4, "Base": object{"Revision": "base"}}, {"RepositoryID": repo, "RuleVersion": 4, "Base": object{"Revision": "base"}}}}), &s.Snapshot); err != nil {
			t.Fatal(err)
		}
		i := &s.Snapshot.Input
		i.TaskRef, i.AttemptRef, i.TicketRef, i.Role, i.Stage = s.Task, s.Attempt, ticket, role, stage
		i.Summary, i.PolicyRevision, i.InputRevision, i.InstructionRevision = "合成需求", "2", "i1", "engineering-v1"
		i.EvidenceRefs = []string{"report:" + ticket + ":1"}
		return s
	}
	output := func(s *analysisStep, o object) {
		i := s.Snapshot.Input
		o["schema_version"], o["task_ref"], o["attempt_ref"], o["summary"] = "1.0", s.Task, s.Attempt, "合成結果"
		o["role"], o["evidence_refs"], o["instruction_revision"] = s.Role, i.EvidenceRefs, i.InstructionRevision
		o["policy_revision"], o["input_revision"] = "2", "i1"
		s.Output = marshal(o)
	}
	rd := makeStep("analysis", "rd")
	rd.Snapshot.Input.Repositories = []string{repo}
	factors := object{}
	for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
		factors[name] = object{"score": 2, "reason": "合成", "evidence_refs": rd.Snapshot.Input.EvidenceRefs}
	}
	output(&rd, object{"stage": "analysis", "root_cause": "原因", "repositories": []string{repo}, "risk_level": "R1", "assessment": factors,
		"proposed_changes": []string{"修改"}, "verification_plan": []string{"測試"}, "acceptance_criteria": []string{"通過"}})
	review := makeStep("plan", "reviewer")
	review.PlanID, review.Approved, review.Revision = plan, true, rd.Attempt
	review.Snapshot.Input.DiffRefs = []string{rd.Attempt}
	review.Snapshot.Input.RequirementRef = ticket
	review.Snapshot.Input.EvidenceRefs = append(review.Snapshot.Input.EvidenceRefs, rd.Attempt)
	output(&review, object{"diff_refs": []string{rd.Attempt}, "verdict": "pass", "findings": []string{}})
	repair := makeStep("repair", "rd")
	repair.PlanID, repair.Approved, repair.State = plan, true, "failed"
	repair.Snapshot.Input.ApprovalRef = plan
	repair.Snapshot.Input.Repositories = []string{repo}
	repair.Snapshot.Input.AcceptanceCriteria = []string{"通過"}
	if err := json.Unmarshal(marshal([]object{{"repositoryId": repo, "attemptId": repair.Attempt, "status": "failed", "reclaimed": true, "patch": "private"}}), &repair.Proofs); err != nil {
		t.Fatal(err)
	}
	v := view()
	projectAnalysis(v, []analysisStep{rd, review, repair})
	if v["rd"] == nil || v["plan"] == nil || v["rd"].(object)["total"] != 10 || v["rd"].(object)["risk"] != "R2" ||
		v["rd"].(object)["decision"] != "approval_required" || v["history"].([]any)[0].(object)["effective"] != true ||
		len(v["engineeringSteps"].([]object)) != 3 || strings.Contains(string(marshal(v)), "private") {
		t.Fatalf("projection: %s", marshal(v))
	}
	for _, field := range []string{"inputRevision", "policyRevision", "ticketId"} {
		stale := view()
		stale[field] = "other"
		projectAnalysis(stale, []analysisStep{rd, review})
		if stale["rd"] != nil || stale["engineeringSteps"] != nil {
			t.Fatal(field)
		}
	}
	diffID, reportID := id(), id()
	repair.State = "passed"
	proof := &repair.Proofs[0]
	proof.Status, proof.DiffID, proof.ReportID = "passed", diffID, reportID
	proof.DiffDigest, proof.ReportDigest = "diff", "report"
	proof.ChangedPaths, proof.PassedChecks = []string{"a"}, []string{"unit", "regression"}
	var patch object
	if err := json.Unmarshal(rd.Output, &patch); err != nil {
		t.Fatal(err)
	}
	patch["stage"], patch["diff_refs"] = "repair", []string{id()}
	output(&repair, patch)
	diff := makeStep("diff", "reviewer")
	diff.PlanID, diff.Approved = plan, true
	d := &diff.Snapshot.Input
	d.RequirementRef, d.DiffRefs, d.VerificationRefs = plan, []string{diffID}, []string{reportID}
	d.EvidenceRefs = append(d.EvidenceRefs, diffID, reportID)
	output(&diff, object{"diff_refs": d.DiffRefs, "verdict": "pass", "findings": []string{}})
	qa := makeStep("qa", "qa")
	qa.PlanID, qa.Approved = plan, true
	q := &qa.Snapshot.Input
	q.AcceptanceCriteria, q.RunRefs = []string{"通過"}, []string{reportID}
	q.EvidenceRefs = append(q.EvidenceRefs, reportID)
	output(&qa, object{"outcome": "passed", "coverage": q.AcceptanceCriteria, "gaps": []string{}, "run_refs": q.RunRefs})
	v = view()
	projectAnalysis(v, []analysisStep{rd, review, repair, diff, qa})
	items := v["engineeringSteps"].([]object)
	if len(items) != 5 || items[3]["verdict"] != "pass" || items[4]["outcome"] != "passed" {
		t.Fatalf("incomplete chain %s", marshal(v))
	}
	t.Run("preauthorization is historical, never human approval", func(t *testing.T) {
		steps := []analysisStep{rd, review, repair, diff, qa}
		grant := &analysisGrant{Digest: "sha256:" + strings.Repeat("a", 64), ExpiresAt: time.Unix(100, 0).UTC(), Confidence: 10}
		for i := range steps {
			steps[i].Mode = "autonomous_repair"
			if i > 0 {
				steps[i].Approved = false
				steps[i].Preauthorized = true
				steps[i].Snapshot.Preauthorization = grant
			}
		}
		auto := view()
		projectAnalysis(auto, steps)
		if len(auto["engineeringSteps"].([]object)) != 5 || auto["history"].([]any)[0].(object)["effective"] != false ||
			auto["plan"].(object)["preauthorization"].(object)["digest"] != grant.Digest {
			t.Fatalf("incorrect auto history %s", marshal(auto))
		}
		steps[3].Snapshot.Preauthorization = nil
		auto = view()
		projectAnalysis(auto, steps)
		if len(auto["engineeringSteps"].([]object)) != 3 {
			t.Fatal("mixed grant basis")
		}
		steps[1].Preauthorized = false
		auto = view()
		projectAnalysis(auto, steps)
		if auto["plan"].(object)["preauthorization"] != nil || len(auto["engineeringSteps"].([]object)) != 2 {
			t.Fatal("candidate treated as dispatch")
		}
	})
	qa.Alias = rd.Alias
	v = view()
	projectAnalysis(v, []analysisStep{rd, review, repair, diff, qa})
	if len(v["engineeringSteps"].([]object)) != 4 {
		t.Fatal("QA reused RD target")
	}
	qa.Alias = "qa"
	proof.ReportID = id()
	v = view()
	projectAnalysis(v, []analysisStep{rd, review, repair, diff, qa})
	if len(v["engineeringSteps"].([]object)) != 3 {
		t.Fatal("unlinked review or QA")
	}
	review.Approved = false
	v = view()
	projectAnalysis(v, []analysisStep{rd, review, repair})
	if len(v["engineeringSteps"].([]object)) != 2 || v["history"].([]any)[0].(object)["effective"] != false {
		t.Fatal("revoked approval")
	}
	review.Snapshot.Input.DiffRefs = []string{id()}
	v = view()
	projectAnalysis(v, []analysisStep{rd, review, repair})
	if v["plan"] != nil || v["rd"].(object)["decision"] != "proposal" {
		t.Fatal("mixed evidence")
	}
	rd.Snapshot.Pins[1].RuleVersion++
	v = view()
	projectAnalysis(v, []analysisStep{rd})
	if v["rd"] != nil {
		t.Fatal("inconsistent file pins")
	}
}

package roles

import (
	"encoding/json"
	"slices"
)

type Factor struct {
	Score        int      `json:"score"`
	Reason       string   `json:"reason"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type Result struct {
	// Pass means eligible for the next gate only. The worker separately verifies
	// approval, role independence, pinned targets and sealed execution proofs.
	Pass, IndependentReview                     bool
	Risk, Summary, RootCause, Decision          string
	DiffRefs, ProposedChanges, VerificationPlan []string
	AcceptanceCriteria, Repositories, Gaps      []string
	Confidence                                  int
	Assessment                                  map[string]Factor
}

type common struct {
	SchemaVersion string   `json:"schema_version"`
	Role          string   `json:"role"`
	InputRevision string   `json:"input_revision"`
	Summary       string   `json:"summary"`
	Evidence      []string `json:"evidence_refs"`
	Task          string   `json:"task_ref"`
	Attempt       string   `json:"attempt_ref"`
	Policy        string   `json:"policy_revision"`
	Instruction   string   `json:"instruction_revision"`
}

// Distinguish an omitted score from an explicit zero.
type wireFactor struct {
	Score        *int     `json:"score"`
	Reason       string   `json:"reason"`
	EvidenceRefs []string `json:"evidence_refs"`
}

type rd struct {
	common
	Stage        string                `json:"stage"`
	Risk         string                `json:"risk_level"`
	RootCause    string                `json:"root_cause"`
	Assessment   map[string]wireFactor `json:"assessment"`
	Repositories []string              `json:"repositories"`
	Changes      []string              `json:"proposed_changes"`
	Verification []string              `json:"verification_plan"`
	Acceptance   []string              `json:"acceptance_criteria"`
	Pending      []string              `json:"pending_decisions"`
	Diff         []string              `json:"diff_refs"`
}
type review struct {
	common
	Verdict  string   `json:"verdict"`
	Findings []string `json:"findings"`
	Diff     []string `json:"diff_refs"`
}
type qa struct {
	common
	Outcome  string   `json:"outcome"`
	Coverage []string `json:"coverage"`
	Gaps     []string `json:"gaps"`
	Runs     []string `json:"run_refs"`
}

func (c common) matches(i Input) bool {
	return c.SchemaVersion == "1.0" && c.Role == i.Role && c.Task == i.TaskRef &&
		c.Attempt == i.AttemptRef && c.Policy == i.PolicyRevision && c.Instruction == i.InstructionRevision &&
		c.InputRevision == i.InputRevision && c.Summary != "" &&
		c.Evidence != nil && subset(c.Evidence, i.EvidenceRefs)
}

// Validate distinguishes invalid payloads from valid negative decisions.
// A decoded gateway request has no live policy and cannot advance an RD job.
func Validate(i Input, raw json.RawMessage) (Result, error) {
	if _, err := Encode(i); err != nil {
		return Result{}, err
	}
	switch i.Role {
	case "rd":
		var r rd
		if !parse(raw, &r) || !r.matches(i) {
			return Result{}, invalid
		}
		return r.assess(i)
	case "reviewer":
		var r review
		if !parse(raw, &r) || !r.matches(i) || !slices.Equal(r.Diff, i.DiffRefs) ||
			r.Findings == nil || !unique(r.Findings) ||
			!slices.Contains([]string{"pass", "changes_requested", "blocked"}, r.Verdict) {
			return Result{}, invalid
		}
		pass := r.Verdict == "pass" && len(r.Findings) == 0 && subset(i.DiffRefs, r.Evidence) && subset(i.VerificationRefs, r.Evidence)
		return Result{Summary: r.Summary, Pass: pass, DiffRefs: r.Diff, Decision: r.Verdict, Gaps: r.Findings}, nil
	case "qa":
		var q qa
		if !parse(raw, &q) || !q.matches(i) || q.Coverage == nil || q.Gaps == nil ||
			!unique(q.Coverage) || !unique(q.Gaps) || !subset(q.Runs, i.RunRefs) ||
			!slices.Contains([]string{"passed", "failed", "inconclusive", "plan"}, q.Outcome) {
			return Result{}, invalid
		}
		if q.Outcome == "passed" && (!subset(i.AcceptanceCriteria, q.Coverage) || len(q.Gaps) > 0 || len(q.Runs) == 0 ||
			!slices.Equal(q.Runs, i.RunRefs) || !subset(q.Runs, q.Evidence)) {
			return Result{}, invalid
		}
		return Result{Pass: q.Outcome == "passed", Summary: q.Summary, Decision: q.Outcome, Gaps: q.Gaps}, nil
	}
	return Result{}, invalid
}

func (r rd) assess(i Input) (Result, error) {
	risks := []string{"R0", "R1", "R2", "R3", "R4"}
	risk := slices.Index(risks, r.Risk)
	if risk < 0 || i.RiskFloor < 0 || i.RiskFloor > 4 || i.MaxRisk < 0 || i.MaxRisk > 4 ||
		i.AutoScore != 0 && (i.AutoScore < 8 || i.AutoScore > 10) ||
		!slices.Contains([]string{"", "observe", "collaborative", "controlled_repair", "autonomous_repair"}, i.Mode) {
		return Result{}, invalid
	}
	if r.Stage != i.Stage || !slices.Equal(r.Repositories, i.Repositories) || r.Changes == nil || r.Verification == nil ||
		!unique(r.Changes) || !unique(r.Verification) || !unique(r.Acceptance) || !unique(r.Pending) || len(r.Assessment) != 5 {
		return Result{}, invalid
	}
	if i.Stage == "repair" {
		if !slices.Equal(i.AcceptanceCriteria, r.Acceptance) || len(r.Diff) != len(i.Repositories) ||
			!ids(slices.Concat(r.Diff, []string{i.TaskRef, i.AttemptRef, i.ApprovalRef})) ||
			len(i.DiffRefs) > 0 && !slices.Equal(i.DiffRefs, r.Diff) {
			return Result{}, invalid
		}
	} else if len(r.Diff) != 0 {
		return Result{}, invalid
	}

	risk = max(risk, i.RiskFloor)
	out := Result{Summary: r.Summary, RootCause: r.RootCause,
		Risk: risks[risk], IndependentReview: risk == 2 || risk == 3,
		Repositories: r.Repositories, ProposedChanges: r.Changes, VerificationPlan: r.Verification,
		AcceptanceCriteria: r.Acceptance, DiffRefs: r.Diff, Gaps: append([]string{}, r.Pending...), Assessment: map[string]Factor{}}
	for _, name := range []string{"cause_or_requirement", "implementation", "impact", "scope_and_checks", "verification"} {
		w := r.Assessment[name]
		if w.Score == nil || *w.Score < 0 || *w.Score > 2 || w.Reason == "" ||
			w.EvidenceRefs == nil || !subset(w.EvidenceRefs, r.Evidence) {
			return Result{}, invalid
		}
		f := Factor{Score: *w.Score, Reason: w.Reason, EvidenceRefs: w.EvidenceRefs}
		out.Assessment[name] = f
		out.Confidence += f.Score
		if f.Score == 0 || len(f.EvidenceRefs) == 0 {
			out.addGap(name)
		}
	}
	if r.RootCause == "" || len(r.Changes) == 0 || len(r.Verification) == 0 || len(r.Acceptance) == 0 {
		out.addGap("incomplete_plan")
	}
	switch {
	case out.Confidence < 5 || len(out.Gaps) > 0:
		out.Decision = "supplement"
	case out.Confidence < 8:
		out.Decision = "engineer_review"
	case r.Risk == "R0" || risk == 4 || i.Mode == "observe" || i.Mode == "collaborative" ||
		i.Mode == "" || risk > i.MaxRisk:
		out.Decision = "proposal"
	case i.Mode != "autonomous_repair" || risk == 3 || len(i.Repositories) > 1 || out.Confidence < i.AutoScore:
		out.Decision = "approval_required"
		out.Pass = true
	default:
		out.Decision = "repair_candidate"
		out.Pass = true
	}
	return out, nil
}

func (r *Result) addGap(gap string) {
	if !slices.Contains(r.Gaps, gap) {
		r.Gaps = append(r.Gaps, gap)
	}
}

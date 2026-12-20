// Package policy records RD decisions inside the guarded analysis transaction.
package policy

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

var _ analysis.Decision = Service{}

// All hooks must use current trusted local data in tx, never external I/O.
type Service struct {
	Select func(context.Context, pgx.Tx, analysis.Run) ([]analysis.ID, error)
	// Visible checks current evidence access including attachment visibility.
	Visible func(context.Context, pgx.Tx, analysis.Run, string) (bool, error)
	// Inspect checks the actual changes, rule predicates, checkout, base and
	// modify authority. Paths are approved concrete relative files, never model text.
	Inspect func(context.Context, pgx.Tx, analysis.Run, agent.Task, string, int64) (Scope, error)
}

type Scope struct {
	BaseCommit                                 string
	Paths                                      []string
	Risk                                       analysis.Risk
	PermissionChange, CanModify, Preauthorized bool
}

type envelope struct {
	Schema      string `json:"schema_version"`
	Role        string `json:"role"`
	Stage       string `json:"stage"`
	Task        string `json:"task_ref"`
	Attempt     string `json:"attempt_ref"`
	Input       string `json:"input_revision"`
	Policy      string `json:"policy_revision"`
	Instruction string `json:"instruction_revision"`
}
type result struct {
	envelope
	Summary      string              `json:"summary"`
	Assessment   analysis.Assessment `json:"assessment"`
	Evidence     []string            `json:"evidence_refs"`
	Risk         string              `json:"risk_level"`
	Repositories []string            `json:"repositories"`
	Changes      []string            `json:"proposed_changes"`
	Checks       []string            `json:"verification_plan"`
	Criteria     []string            `json:"acceptance_criteria"`
	Pending      []string            `json:"pending_decisions"`
}

func factors(a *analysis.Assessment) map[string]*analysis.Factor {
	return map[string]*analysis.Factor{
		"cause_or_requirement": &a.CauseOrRequirement,
		"implementation":       &a.Implementation,
		"impact":               &a.Impact,
		"scope_and_checks":     &a.ScopeAndChecks,
		"verification":         &a.Verification,
	}
}
func valid(xs []string) bool {
	seen := map[string]bool{}
	for _, x := range xs {
		if strings.TrimSpace(x) == "" || seen[x] {
			return false
		}
		seen[x] = true
	}
	return true
}
func risk(x string) bool { return len(x) == 2 && x[0] == 'R' && x[1] >= '0' && x[1] <= '4' }

// R6 Apply has validated the role schema and receipt. Rebind the completed
// result to this job before converting snake_case fields to the R7 projection.
func decode(r analysis.Run, t agent.Task) (analysis.RD, []string, error) {
	var in struct {
		envelope
		Ticket       string `json:"ticket_ref"`
		Repositories []string
	}
	var out result
	var d analysis.RD
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Result, &out) != nil ||
		!r.Policy.Enabled || t.State != "completed" || r.Job.Stage != "analysis" || t.Work != r.Job.ID || t.Version != r.Job.Version || t.Policy != r.PolicyID ||
		in.Ticket != r.Job.Ticket || in.envelope != out.envelope || in.Instruction == "" || t.Attempt == "" ||
		out.envelope != (envelope{"1.0", "rd", "analysis", t.Task, t.Attempt, strings.TrimPrefix(r.InputRevision, "i"), r.PolicyRevision, in.Instruction}) ||
		strings.TrimSpace(out.Summary) == "" || !risk(out.Risk) || out.Evidence == nil || out.Repositories == nil || out.Changes == nil || out.Checks == nil {
		return d, nil, agent.ErrInvalid
	}
	for _, xs := range [][]string{out.Evidence, out.Repositories, out.Changes, out.Checks, out.Criteria, out.Pending, in.Repositories} {
		if !valid(xs) {
			return d, nil, agent.ErrInvalid
		}
	}
	for _, id := range out.Repositories {
		if !slices.Contains(in.Repositories, id) {
			return d, nil, agent.ErrDenied
		}
	}
	d = analysis.RD{Summary: out.Summary, Assessment: out.Assessment, Risk: out.Risk, Repositories: out.Repositories, ProposedChanges: out.Changes, VerificationPlan: out.Checks, AcceptanceCriteria: append([]string{}, out.Criteria...), Gaps: []string{}}
	if len(out.Pending) > 0 {
		d.Gaps = append(d.Gaps, "pending_decisions")
	}
	for _, f := range factors(&d.Assessment) {
		if f.Score < 0 || f.Score > 2 || strings.TrimSpace(f.Reason) == "" || f.EvidenceRefs == nil || !valid(f.EvidenceRefs) {
			return d, nil, agent.ErrInvalid
		}
		d.Total += f.Score
	}
	return d, out.Evidence, nil
}

func (s Service) RecordRD(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task) (analysis.RD, *analysis.Plan, error) {
	d, refs, err := decode(r, t)
	if err != nil {
		return analysis.RD{}, nil, err
	}
	if err = lock(ctx, tx, r, t); err != nil {
		return analysis.RD{}, nil, err
	}
	if err = s.evidence(ctx, tx, r, &d, refs); err != nil {
		return analysis.RD{}, nil, err
	}
	targets, auto, err := s.targets(ctx, tx, r, t, &d)
	if err != nil {
		return analysis.RD{}, nil, err
	}
	decide(&d, r.Policy, auto)
	p, err := save(ctx, tx, r, t.Task, d, targets)
	if err != nil {
		return analysis.RD{}, nil, err
	}
	return d, p, nil
}

func decide(d *analysis.RD, p analysis.Policy, auto bool) {
	d.IndependentReview = d.Risk == "R3" || d.Risk == "R2"
	if len(d.ProposedChanges) == 0 {
		d.Gaps = append(d.Gaps, "scope")
	}
	if len(d.VerificationPlan) == 0 {
		d.Gaps = append(d.Gaps, "verification")
	}
	if len(d.AcceptanceCriteria) == 0 {
		d.Gaps = append(d.Gaps, "acceptance")
	}
	switch {
	case d.Total <= 4:
		d.Decision = "supplement"
	case d.Total <= 7:
		d.Decision = "engineer_review"
	case len(d.Gaps) > 0:
		d.Decision = "supplement"
	case d.Risk == "R0" || d.Risk == "R4" || p.Mode == "observe" || p.Mode == "collaborative":
		d.Decision = "proposal"
	case p.Mode == "autonomous_repair" && auto && len(d.Repositories) == 1 && d.Risk != "R3" && d.Total >= max(8, p.AutoScore) && int64(d.Risk[1]-'0') <= p.MaxRisk:
		d.Decision = "repair_candidate"
	default:
		d.Decision = "approval_required"
	}
}

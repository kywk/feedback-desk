package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"airedale/internal/engineering"
	"airedale/internal/intake"
	"airedale/internal/platform"
	"airedale/internal/provider"
	"airedale/internal/repairobjects"
	"airedale/internal/repository"
	"airedale/internal/review"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

const engineeringHolder = "engineering-worker"

type engineeringSnapshot struct {
	Input            engineering.Input
	Targets          []repairobjects.Target
	Pins             []repository.Pin
	RiskFloor        int
	DefinitionID     string
	Plan             review.Plan
	Preauthorization *preauthorization `json:",omitempty"`
}

type engineeringJob struct {
	pmJob
	engineeringSnapshot
	scope            repairobjects.Scope
	pm, stage, state string
	output           json.RawMessage
	route            routing.Selection
}

var engineeringStages = []string{"analysis", "plan", "repair", "diff", "qa"}

func roleFor(stage string) string {
	switch stage {
	case "analysis", "repair":
		return "rd"
	case "plan", "diff":
		return "reviewer"
	case "qa":
		return "qa"
	}
	return ""
}

// Reconstruct the chain only from acknowledged, settled steps. The PM result
// owns the generation even when approval changes the ticket's progress.
type engineeringHistory struct {
	Stage, Attempt string
	Snapshot       engineeringSnapshot
	Output         json.RawMessage
	Proofs         []engineeringProof
}

func (j *engineeringJob) history(ctx context.Context, tx pgx.Tx) ([]engineeringHistory, error) {
	rows, err := tx.Query(ctx, `SELECT e.stage,e.attempt_id,e.snapshot,e.output,e.proofs
 FROM engineering_steps e JOIN tasks k ON k.id=e.task_id
 JOIN task_attempts a ON a.id=e.attempt_id AND a.task_id=k.id AND a.phase='completed'
 JOIN agent_charges c ON c.attempt_id=a.id AND c.state='settled'
 JOIN agent_definitions d ON d.id=c.definition_id AND d.role=k.stage
 JOIN agent_rules g ON g.role=d.role AND g.phase=d.role AND g.active_version=c.policy_version
 JOIN providers v ON v.id=d.provider_id AND v.enabled AND v.dispatch_allowed
 AND v.connection_version=c.provider_version AND v.row_version=c.provider_revision
 AND v.binding_state='active' AND v.sync_state='ready'
 WHERE e.pm_task_id=$1 AND e.ticket_id=$3 AND e.snapshot#>>'{Input,task_ref}'=k.id::text
 AND (e.stage='analysis' OR e.snapshot#>>'{Plan,ID}'=e.plan_id::text)
 AND e.state='passed' AND NOT k.write_blocked
 AND k.ticket_id=e.ticket_id AND k.target='eng:'||e.stage||':'||e.pm_task_id||':'||c.analysis_version
 AND e.snapshot->>'DefinitionID'=c.definition_id::text
 ORDER BY array_position($2::text[],e.stage) FOR SHARE OF k,d,g,v`, j.pm, engineeringStages, j.ticket)
	if err != nil {
		return nil, err
	}
	h, err := pgx.CollectRows(rows, pgx.RowToStructByPos[engineeringHistory])
	if err != nil {
		return nil, err
	}
	for _, prior := range h {
		candidate, e := provider.Resolve(ctx, tx, prior.Snapshot.DefinitionID)
		if e != nil || candidate.Role != roleFor(prior.Stage) || candidate.Target.Mode != "execution" {
			return nil, ErrFenced
		}
	}
	return h, nil
}

type proposalOutput struct {
	Summary  string   `json:"summary"`
	Risk     string   `json:"risk_level"`
	Changes  []string `json:"proposed_changes"`
	Checks   []string `json:"verification_plan"`
	Criteria []string `json:"acceptance_criteria"`
}

func (j *engineeringJob) prepare(h []engineeringHistory) error {
	in := &j.Input
	in.Role = roleFor(j.stage)
	in.Stage = j.stage
	in.InstructionRevision = "engineering-v1"
	in.TaskRef = j.TaskID
	in.AttemptRef = j.AttemptID
	in.TicketRef = j.ticket
	in.InputRevision = j.scope.InputRevision
	in.PolicyRevision = strconv.FormatInt(j.Plan.PolicyVersion, 10)
	in.EvidenceRefs = []string{"report:" + j.ticket + ":" + j.Plan.SourceRevision}
	if len(h) != slices.Index(engineeringStages, j.stage) {
		return ErrFenced
	}
	for i, step := range h {
		if step.Stage != engineeringStages[i] || step.Snapshot.Input.AttemptRef != step.Attempt {
			return ErrFenced
		}
		if (step.Snapshot.Input.Role == "rd") != (in.Role == "rd") && step.Snapshot.DefinitionID == j.DefinitionID {
			return ErrFenced
		}
	}
	if in.Role == "rd" {
		for _, t := range j.Targets {
			in.Repositories = append(in.Repositories, t.RepositoryID)
		}
	}
	if j.stage == "analysis" {
		in.AcceptanceCriteria = []string{"修復原問題並通過單元與回歸測試"}
		return nil
	}
	var rd proposalOutput
	if json.Unmarshal(h[0].Output, &rd) != nil || len(rd.Criteria) == 0 {
		return ErrFenced
	}
	in.Summary = fmt.Sprintf("%s\n風險 %s\n變更 %s\n驗證 %s\n驗收 %s", rd.Summary, rd.Risk, strings.Join(rd.Changes, "、"), strings.Join(rd.Checks, "、"), strings.Join(rd.Criteria, "、"))
	if j.stage == "plan" {
		in.RequirementRef = j.ticket
		in.DiffRefs = []string{h[0].Attempt}
		in.VerificationRefs = []string{}
		in.EvidenceRefs = append(in.EvidenceRefs, h[0].Attempt)
		return nil
	}
	j.Plan = h[1].Snapshot.Plan
	if j.Plan.ID == "" || j.Plan.Evidence.IndependentRef != h[1].Attempt {
		return ErrFenced
	}
	in.EvidenceRefs = append(in.EvidenceRefs, h[0].Attempt, h[1].Attempt)
	switch j.stage {
	case "repair":
		in.ApprovalRef = j.Plan.ID
		in.AcceptanceCriteria = rd.Criteria
	case "diff", "qa":
		if len(h[2].Proofs) != len(j.Targets) {
			return ErrFenced
		}
		for i, p := range h[2].Proofs {
			if !p.passed(j.Targets[i], h[2].Attempt) {
				return ErrFenced
			}
			in.EvidenceRefs = append(in.EvidenceRefs, p.DiffID, p.ReportID)
			in.Summary += fmt.Sprintf("\n第 %d 庫變更 %s，已通過 %s", i+1, strings.Join(p.ChangedPaths, "、"), strings.Join(p.PassedChecks, "、"))
			if j.stage == "diff" {
				in.RequirementRef = j.Plan.ID
				in.DiffRefs = append(in.DiffRefs, p.DiffID)
				in.VerificationRefs = append(in.VerificationRefs, p.ReportID)
			} else {
				in.AcceptanceCriteria = rd.Criteria
				in.RunRefs = append(in.RunRefs, p.ReportID)
			}
		}
	}
	return nil
}

const engineeringSource = pmSource + ` JOIN tasks k ON k.ticket_id=t.id
 JOIN pm_results m ON m.task_id=k.id AND m.decision='technical_analysis'
 JOIN task_attempts a ON a.id=m.attempt_id AND a.phase='completed'
 WHERE k.id=$1 AND t.id=$2 AND ` + intake.CurrentTask + ` AND k.stage='pm' AND NOT k.write_blocked AND r.completed_at IS NULL AND ` + pmAllowed + `
 AND k.target='pm:'||t.control_version||':'||p.revision
 AND (k.round,k.source_revision,k.input_revision,k.control_version,k.binding_version)=
 (t.round,t.source_revision,t.input_revision,t.control_version,b.row_version)`

// Called under report, ticket and task locks, both before each operation and
// again before accepting its result. Never infer a base from the RD output.
func (j *engineeringJob) authorize(ctx context.Context, tx pgx.Tx, fresh bool) error {
	var binding, summary string
	var p review.Plan
	var policy struct {
		Mode               string
		MaxRisk, AutoScore int
	}
	err := tx.QueryRow(ctx, `SELECT b.id,t.round,t.source_revision,t.input_revision,t.control_version,b.row_version,p.revision,p.policy,m.result#>>'{pm,summary}'
 `+engineeringSource+`
 AND EXISTS (SELECT FROM tasks x WHERE x.id=$3 AND NOT x.write_blocked
 AND (x.work_item_id,x.visit_id,x.item_input_revision,x.item_control_version)
 = (k.work_item_id,k.visit_id,k.item_input_revision,k.item_control_version)
 AND extract(epoch FROM clock_timestamp()-x.dispatched_at)<(p.policy->>'minutes')::numeric*60)
 FOR SHARE OF b,w,o,p,k`, j.pm, j.ticket, j.TaskID).Scan(&binding, &p.Round, &p.SourceRevision, &p.InputRevision, &p.ControlVersion, &p.BindingVersion, &p.PolicyVersion, &policy, &summary)
	if err != nil {
		return checked(err)
	}
	p.TicketID = j.ticket
	j.scope.InputRevision = p.InputRevision
	j.scope.TicketID = j.ticket
	s, err := routing.Reserve(ctx, tx, j.ticket, j.AttemptID)
	if err != nil {
		return err
	}
	if s.Role != roleFor(j.stage) || s.Mode != "execution" || s.DataLevel != "development" || s.AnalysisVersion != p.PolicyVersion {
		return ErrFenced
	}
	j.route = s
	h, err := j.history(ctx, tx)
	if err != nil {
		return err
	}
	targets, err := repairobjects.Targets(ctx, j.scope)
	if err != nil || len(targets) == 0 {
		return ErrFenced
	}
	if fresh {
		j.DefinitionID = s.DefinitionID
		j.Plan = p
		j.Input.Summary = redactPM(summary)
		j.Targets = targets
		if len(h) > 0 {
			j.Targets = h[0].Snapshot.Targets
			j.Pins = h[0].Snapshot.Pins
		}
		if err = j.prepare(h); err != nil {
			return err
		}
	} else if len(h) != slices.Index(engineeringStages, j.stage) || j.DefinitionID != s.DefinitionID || j.Input.AttemptRef != j.AttemptID || j.Input.TaskRef != j.TaskID {
		return ErrFenced
	}
	if !reflect.DeepEqual(j.Targets, targets) {
		return ErrFenced
	}
	scope := repository.Scope{OrganizationID: j.scope.OrganizationID, WorkspaceID: j.scope.WorkspaceID, BindingID: binding, RepositoryIDs: s.RepositoryIDs, Tools: s.Tools, PolicyRevision: p.PolicyVersion, Text: summary}
	actions := []string{"read"}
	if j.stage == "repair" {
		actions = []string{"modify", "test"}
	}
	var pins []repository.Pin
	floor := 0
	for i, t := range targets {
		if t.DeployOrder != i+1 || len(t.AllowedPaths) == 0 {
			return ErrFenced
		}
		for _, file := range t.AllowedPaths {
			var pin repository.Pin
			var expected *repository.Pin
			if len(pins) < len(j.Pins) {
				expected = &j.Pins[len(pins)]
			}
			for _, action := range actions {
				var risk int
				pin, risk, err = repository.Check(ctx, tx, scope, t.RepositoryID, action, file, repository.Base{Branch: t.Branch, Revision: t.BaseCommit}, expected)
				if err != nil {
					return err
				}
				floor = max(floor, risk)
			}
			pins = append(pins, pin)
		}
	}
	if fresh && j.stage == "analysis" {
		j.Pins = pins
	}
	if !slices.Equal(pins, j.Pins) {
		return ErrFenced
	}
	j.RiskFloor = floor
	j.Input.Mode, j.Input.MaxRisk, j.Input.AutoScore, j.Input.RiskFloor = policy.Mode, policy.MaxRisk, policy.AutoScore, floor
	if j.stage == "plan" && fresh {
		in := h[0].Snapshot.Input
		in.Mode, in.MaxRisk, in.AutoScore, in.RiskFloor = policy.Mode, policy.MaxRisk, policy.AutoScore, floor
		result, e := engineering.Validate(in, h[0].Output)
		if e != nil || !result.Pass {
			return ErrFenced
		}
		j.Plan.ID = platform.NewID().String()
		j.Plan.Revision = h[0].Attempt
		j.Plan.IndependentReview = true
		j.Plan.Risk = result.Risk
		j.Plan.Scope = strings.Join(result.ProposedChanges, "\n")
		j.Plan.Evidence = review.Evidence{Refs: []string{h[0].Attempt}, IndependentRef: j.AttemptID, Impact: result.Assessment["impact"].Reason}
		for _, t := range targets {
			j.Plan.Bases = append(j.Plan.Bases, review.Base{RepositoryID: t.RepositoryID, Revision: t.BaseCommit})
			j.Plan.Scope += fmt.Sprintf("\n%s: %s", t.RepositoryID, strings.Join(t.AllowedPaths, ", "))
		}
		j.Preauthorization = j.candidate(h[0])
	}
	if j.stage != "analysis" && j.stage != "plan" {
		ok, e := j.authorizedPlan(ctx, tx, h, fresh)
		if e != nil {
			return e
		}
		if !ok || slices.Index([]string{"R0", "R1", "R2", "R3"}, j.Plan.Risk) < floor {
			return ErrFenced
		}
		if len(h) > 2 {
			return j.verifyProofs(ctx, h[2])
		}
	}
	return nil
}

func deniedEngineering(err error) bool {
	return errors.Is(err, ErrFenced) || errors.Is(err, routing.ErrUnavailable) || errors.Is(err, repository.ErrDenied)
}

package automation

import (
	"context"
	"reflect"
	"slices"
	"strconv"
	"time"

	"airedale/internal/engineering"
	"airedale/internal/repairobjects"
	"airedale/internal/repository"
	"airedale/internal/review"
	"github.com/jackc/pgx/v5"
)

// Stored alongside the immutable plan, targets, pins and evidence references.
// This is an audit record, never authority to start or resume work.
type preauthorization struct {
	Digest     string
	ExpiresAt  time.Time
	Confidence int
}

func (j engineeringJob) candidate(analysis engineeringHistory) *preauthorization {
	if j.Input.Mode != "autonomous_repair" || j.Input.AutoScore < 8 || len(j.Targets) != 1 {
		return nil
	}
	t := j.Targets[0]
	grant := review.CurrentGrant()
	if !grant.Matches(j.scope.OrganizationID, j.scope.WorkspaceID, t.Branch, t.AllowedPaths, j.Plan) ||
		t.RepositoryID != grant.RepositoryID || t.BaseCommit != grant.BaseCommit {
		return nil
	}
	in := analysis.Snapshot.Input
	if in.Role != "rd" || in.Stage != "analysis" || in.AttemptRef != j.Plan.Revision || analysis.Attempt != j.Plan.Revision ||
		!slices.Equal(in.Repositories, []string{t.RepositoryID}) {
		return nil
	}
	in.Mode, in.AutoScore, in.MaxRisk, in.RiskFloor = j.Input.Mode, j.Input.AutoScore, j.Input.MaxRisk, j.RiskFloor
	result, err := engineering.Validate(in, analysis.Output)
	if err != nil || result.Decision != "repair_candidate" || result.Risk != j.Plan.Risk {
		return nil
	}
	return &preauthorization{grant.Digest, grant.ExpiresAt.UTC(), result.Confidence}
}

func (j *engineeringJob) authorizedPlan(ctx context.Context, tx pgx.Tx, h []engineeringHistory, fresh bool) (bool, error) {
	// Pin the authorization route at repair claim. Never fall back from an
	// invalid human receipt to a grant, or silently replace a revoked grant.
	if fresh && j.stage == "repair" {
		ok, err := review.Approved(ctx, tx, j.Plan)
		if err != nil || ok || h[1].Snapshot.Preauthorization == nil {
			return ok, err
		}
		j.Preauthorization = h[1].Snapshot.Preauthorization
	} else if fresh {
		j.Preauthorization = h[2].Snapshot.Preauthorization
	}
	if j.Preauthorization == nil {
		return review.Approved(ctx, tx, j.Plan)
	}
	p, ok, err := review.Undecided(ctx, tx, j.ticket)
	if err != nil || !ok || !reflect.DeepEqual(p, j.Plan) || !j.validAutonomousHistory(h) {
		return false, err
	}
	if j.stage == "repair" && j.state == "sandbox" {
		r, e := engineering.Validate(j.Input, j.output)
		return e == nil && r.Decision == "repair_candidate" && matchesProposal(r, h[0].Output, p.Risk), nil
	}
	return true, nil
}

func (j engineeringJob) validAutonomousHistory(h []engineeringHistory) bool {
	if len(h) < 2 || len(h) > len(engineeringStages) || j.Preauthorization == nil ||
		!reflect.DeepEqual(j.candidate(h[0]), j.Preauthorization) {
		return false
	}
	for i, step := range h {
		s := step.Snapshot
		in := s.Input
		if step.Stage != engineeringStages[i] || in.Stage != step.Stage || in.Role != roleFor(step.Stage) ||
			in.TicketRef != j.ticket || in.InputRevision != j.Plan.InputRevision || in.PolicyRevision != strconv.FormatInt(j.Plan.PolicyVersion, 10) ||
			in.AttemptRef != step.Attempt || s.DefinitionID == "" || !reflect.DeepEqual(j.Targets, s.Targets) || !slices.Equal(j.Pins, s.Pins) {
			return false
		}
		if i == 0 {
			continue
		}
		if !reflect.DeepEqual(s.Plan, j.Plan) || !reflect.DeepEqual(s.Preauthorization, j.Preauthorization) {
			return false
		}
		if in.Role != "rd" && (s.DefinitionID == h[0].Snapshot.DefinitionID || len(h) > 2 && s.DefinitionID == h[2].Snapshot.DefinitionID) {
			return false
		}
		switch step.Stage {
		case "plan":
			if j.Plan.Evidence.IndependentRef != step.Attempt || in.RequirementRef != j.ticket || !slices.Equal(in.DiffRefs, []string{h[0].Attempt}) {
				return false
			}
		case "repair":
			if in.ApprovalRef != j.Plan.ID || !slices.Equal(in.Repositories, h[0].Snapshot.Input.Repositories) {
				return false
			}
			in.Mode, in.AutoScore, in.MaxRisk, in.RiskFloor = j.Input.Mode, j.Input.AutoScore, j.Input.MaxRisk, j.RiskFloor
		case "diff", "qa":
			if len(h[2].Proofs) != 1 {
				return false
			}
			proof := h[2].Proofs[0]
			if step.Stage == "diff" && (in.RequirementRef != j.Plan.ID || !slices.Equal(in.DiffRefs, []string{proof.DiffID}) || !slices.Equal(in.VerificationRefs, []string{proof.ReportID})) {
				return false
			}
			if step.Stage == "qa" && (!slices.Equal(in.RunRefs, []string{proof.ReportID}) || !slices.Equal(in.AcceptanceCriteria, h[2].Snapshot.Input.AcceptanceCriteria)) {
				return false
			}
		}
		r, err := engineering.Validate(in, step.Output)
		if err != nil || !r.Pass || step.Stage == "repair" && (r.Decision != "repair_candidate" || !matchesProposal(r, h[0].Output, j.Plan.Risk)) {
			return false
		}
	}
	return true
}

// RevalidateAutonomousRepair checks the autonomous alternative to review.Approved
// for delivery. Call under source and ticket locks with freshly authorized
// repository pins and risk floor. The caller still owns delivery grants,
// lease, tool, actor and external source checks.
func RevalidateAutonomousRepair(ctx context.Context, tx pgx.Tx, scope repairobjects.Scope, pm string, want review.Plan, pins []repository.Pin, floor int) error {
	j := engineeringJob{scope: scope, pm: pm, stage: "delivery"}
	j.ticket = scope.TicketID
	j.Plan, j.Pins, j.RiskFloor = want, pins, floor
	if len(pins) == 0 || want.TicketID != j.ticket || want.InputRevision != scope.InputRevision {
		return ErrFenced
	}
	err := tx.QueryRow(ctx, `SELECT p.policy->>'mode',(p.policy->>'autoScore')::int,(p.policy->>'maxRisk')::int
 `+engineeringSource+` AND t.organization_id=$3 AND t.workspace_id=$4 FOR SHARE OF b,w,o,p,k`, pm, j.ticket, scope.OrganizationID, scope.WorkspaceID).Scan(&j.Input.Mode, &j.Input.AutoScore, &j.Input.MaxRisk)
	if err != nil {
		return checked(err)
	}
	j.Targets, err = repairobjects.Targets(ctx, scope)
	if err != nil {
		return ErrFenced
	}
	h, err := j.history(ctx, tx)
	if err != nil {
		return err
	}
	if len(h) != len(engineeringStages) || h[2].Snapshot.Preauthorization == nil {
		return ErrFenced
	}
	j.Preauthorization = h[2].Snapshot.Preauthorization
	ok, err := j.authorizedPlan(ctx, tx, h, false)
	if err != nil {
		return err
	}
	if !ok {
		return ErrFenced
	}
	return j.verifyProofs(ctx, h[2])
}

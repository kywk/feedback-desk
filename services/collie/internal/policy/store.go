package policy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func id() string { return uuid.Must(uuid.NewV7()).String() }

// Digest binds the ordered targets, plan and immutable run context for T19.
func Digest(r analysis.Run, risk string, p analysis.Plan) (string, error) {
	p.Digest = ""
	b, err := json.Marshal([]any{r.RunID, r.Job.Version, r.InputRevision, r.PolicyID, r.PolicyRevision, risk, p})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(b)), nil
}

func save(ctx context.Context, tx pgx.Tx, r analysis.Run, task string, d analysis.RD, targets []analysis.Target) (*analysis.Plan, error) {
	org, ws := r.Scope.OrganizationID, r.Scope.WorkspaceID
	aid := id()
	level := int(d.Risk[1] - '0')
	_, err := tx.Exec(ctx, `insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route)
 values($1,$2,$3,$4,$5,coalesce((select classification from analyses where run_id=$4 and route='technical_analysis' order by created_at desc,id desc limit 1),'unclassified'),$6,$7,$8,'analysis')`, aid, org, ws, r.RunID, task, d.Summary, d, level)
	if err != nil {
		return nil, err
	}
	for name, f := range factors(&d.Assessment) {
		fid := id()
		_, err = tx.Exec(ctx, `insert into assessments(id,organization_id,workspace_id,analysis_id,factor,score,reason) values($1,$2,$3,$4,$5,$6,$7)`, fid, org, ws, aid, name, f.Score, f.Reason)
		if err != nil {
			return nil, err
		}
		for _, ref := range f.EvidenceRefs {
			_, err = tx.Exec(ctx, `insert into assessment_evidence(id,organization_id,workspace_id,assessment_id,evidence_id) values($1,$2,$3,$4,$5)`, id(), org, ws, fid, ref)
			if err != nil {
				return nil, err
			}
		}
	}
	if d.Decision != "approval_required" && d.Decision != "repair_candidate" {
		return nil, nil
	}
	var version int
	err = tx.QueryRow(ctx, "select coalesce(max(version),0)+1 from repair_plans where run_id=$1", r.RunID).Scan(&version)
	if err != nil {
		return nil, err
	}
	p := analysis.Plan{PlanID: id(), PlanRevision: strconv.Itoa(version), Scope: d.Summary, Strategy: strings.Join(d.ProposedChanges, "\n"), Verification: strings.Join(d.VerificationPlan, "\n"), Acceptance: strings.Join(d.AcceptanceCriteria, "\n"), Targets: targets}
	p.Digest, err = Digest(r, d.Risk, p)
	if err != nil {
		return nil, err
	}
	_, err = tx.Exec(ctx, `insert into repair_plans(id,organization_id,workspace_id,run_id,version,digest,risk,scope,strategy,verification,acceptance) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, p.PlanID, org, ws, r.RunID, version, p.Digest, level, p.Scope, p.Strategy, p.Verification, p.Acceptance)
	if err != nil {
		return nil, err
	}
	for _, a := range targets {
		_, err = tx.Exec(ctx, `insert into repair_targets(id,organization_id,workspace_id,plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version) values($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id(), org, ws, p.PlanID, a.RepositoryID, a.BaseCommit, a.AllowedPaths, a.DeployOrder, a.RuleVersion)
		if err != nil {
			return nil, err
		}
	}
	return &p, nil
}

// LatestPlan reconstructs the exact ordered payload for staff reads and T19.
// Reviewers must lock the run first and independently recheck authority.
func LatestPlan(ctx context.Context, tx pgx.Tx, r analysis.Run, risk string) (analysis.Plan, error) {
	var p analysis.Plan
	err := tx.QueryRow(ctx, `select id::text,version::text,digest,scope,strategy,verification,acceptance
 from repair_plans where run_id=$1 and 'R'||risk=$2 and version=(select max(version) from repair_plans where run_id=$1)`, r.RunID, risk).Scan(&p.PlanID, &p.PlanRevision, &p.Digest, &p.Scope, &p.Strategy, &p.Verification, &p.Acceptance)
	if err != nil {
		return analysis.Plan{}, err
	}
	rows, err := tx.Query(ctx, `select repo_id::text,base_commit,allowed_paths,rule_version,deploy_order from repair_targets where plan_id=$1 order by deploy_order`, p.PlanID)
	if err != nil {
		return analysis.Plan{}, err
	}
	p.Targets, err = pgx.CollectRows(rows, pgx.RowToStructByPos[analysis.Target])
	if err != nil {
		return analysis.Plan{}, err
	}
	sum, err := Digest(r, risk, p)
	if err != nil || sum != p.Digest || len(p.Targets) == 0 {
		return analysis.Plan{}, agent.ErrDenied
	}
	return p, nil
}

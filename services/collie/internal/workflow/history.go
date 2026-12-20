package workflow

import (
	"context"
	"errors"
	"time"

	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
)

// CheckExecution returns only the locked plan. R8 must use the same
// transaction for its transition and recheck source visibility at tool use.
func (s Reviews) CheckExecution(ctx context.Context, tx pgx.Tx, scope platform.Scope, id, run, plan, digest, source string) (analysis.Plan, error) {
	v, err := s.check(ctx, tx, scope, id, nil, true)
	if err != nil {
		return analysis.Plan{}, err
	}
	if v.run.RunID != run || v.plan.PlanID != plan || v.plan.Digest != digest || v.run.Job.Revision != source {
		return analysis.Plan{}, stale
	}
	return v.plan, nil
}

// History is a projection for ticket.AnalysisHandler. Require the reader's
// visibility check for each historical input and all its repositories.
func (s Reviews) History(ctx context.Context, a ticket.AnalysisAccess, visible func(context.Context, ticket.AnalysisAccess, analysis.Approval, []string) (bool, error)) ([]analysis.Approval, error) {
	out := []analysis.Approval{}
	if visible == nil {
		return out, nil
	}
	rows, err := a.Tx.Query(ctx, `select f.id::text,p.id::text,p.version::text,b.version::text,'i'||v.revision,p.digest,
 u.user_id::text,x.decision,x.reason,x.created_at,array_agg(t.repo_id::text order by t.deploy_order)
 from workflow_runs f join ticket_versions v on v.id=f.version_id join policies b on b.id=f.policy_id
 join repair_plans p on p.run_id=f.id join repair_targets t on t.plan_id=p.id
 join repair_approvals x on x.target_id=t.id and x.ticket_version_id=v.id and x.policy_id=b.id and x.plan_digest=p.digest
 join workspace_members m on m.id=x.reviewer_id join organization_members u on u.id=m.member_id
 where f.ticket_id=$1 and f.workspace_id=$2 and f.organization_id=$3
 group by f.id,p.id,b.id,v.id,u.id,x.decision,x.reason,x.created_at
 having count(distinct t.id)=(select count(*) from repair_targets where plan_id=p.id)
 order by x.created_at,p.id`, a.Ticket, a.Workspace, a.Org)
	if err != nil {
		return nil, err
	}
	type entry struct {
		approval analysis.Approval
		run      string
		repos    []string
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var e entry
		x := &e.approval
		var at time.Time
		err := row.Scan(&e.run, &x.Review.PlanID, &x.Review.PlanRevision, &x.Review.PolicyRevision, &x.InputRevision, &x.PlanDigest, &x.ReviewerID, &x.Review.Action, &x.Review.Reason, &at, &e.repos)
		x.DecidedAt = at.UTC().Format(time.RFC3339Nano)
		return e, err
	})
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		x := e.approval
		ok, err := visible(ctx, a, x, e.repos)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if x.Review.Action == "approve" && x.InputRevision == a.Input {
			_, err = s.CheckExecution(ctx, a.Tx, accessScope(a), a.Ticket, e.run, x.Review.PlanID, x.PlanDigest, a.Source)
			if err != nil && !errors.Is(err, stale) && !errors.Is(err, forbidden) {
				return nil, err
			}
			x.Effective = err == nil
		}
		out = append(out, x)
	}
	return out, nil
}

// Invalidate fences the specified current plan on a trusted revocation or
// base-change event. Commit this even if the base later moves back.
func (Reviews) Invalidate(ctx context.Context, tx pgx.Tx, id, run, plan, digest string) error {
	var version string
	err := tx.QueryRow(ctx, `select v.id::text from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id and f.version_id=v.id
 join repair_plans p on p.run_id=f.id
 where t.id=$1 and f.id=$2 and p.id=$3 and p.digest=$4 and t.control='active' and t.phase in ('approval','repair')
 and f.stopped_at is null and f.state='paused'
 and f.round=(select max(round) from workflow_runs where ticket_id=t.id)
 and p.version=(select max(version) from repair_plans where run_id=f.id)
 for update of t,f`, id, run, plan, digest).Scan(&version)
	if err != nil {
		return missing(err, stale)
	}
	return ticket.StopAnalysis(ctx, tx, version, "approval_invalidated")
}

func (s Reviews) ReadHistory(ctx context.Context, a ticket.AnalysisAccess) ([]analysis.Approval, error) {
	return s.History(ctx, a, s.Visible)
}

// Execution identifies the exact approval R8 is about to consume.
type Execution struct {
	Ticket, Run, Plan, Digest, Source string
}

// CheckTarget rechecks the whole approval and a fresh, independently observed
// base before a single repository step. On drift the caller must COMMIT the
// stop (nil target, nil error). Unknown or stale events cannot stop newer work.
func (s Reviews) CheckTarget(ctx context.Context, tx pgx.Tx, scope platform.Scope, x Execution, repo, base string) (*analysis.Target, error) {
	p, err := s.CheckExecution(ctx, tx, scope, x.Ticket, x.Run, x.Plan, x.Digest, x.Source)
	if err != nil {
		return nil, err
	}
	for _, t := range p.Targets {
		if t.RepositoryID != repo {
			continue
		}
		if base == "" || base != t.BaseCommit {
			return nil, s.Invalidate(ctx, tx, x.Ticket, x.Run, x.Plan, x.Digest)
		}
		return &t, nil
	}
	return nil, stale
}

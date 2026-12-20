package analysisapi

import (
	"context"
	"errors"
	"time"

	"collie/internal/analysis"
	decision "collie/internal/policy"
	"collie/internal/repository"
	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
)

func technical(ctx context.Context, a ticket.AnalysisAccess, out *analysis.Analysis) error {
	r := analysis.Run{InputRevision: a.Input, PolicyRevision: out.PolicyRevision}
	var empty bool
	err := a.Tx.QueryRow(ctx, `select w.id::text,w.version_id::text,w.policy_id::text,
 exists(select from workflow_events where run_id=w.id and reason='analysis.repositories')
 from workflow_runs w join policies p on p.id=w.policy_id
 join ticket_versions v on v.id=w.version_id
 where w.ticket_id=$1 and 'i'||v.revision=$2 and p.version::text=$3
 order by w.round desc limit 1`, a.Ticket, a.Input, out.PolicyRevision).Scan(&r.RunID, &r.Job.Version, &r.PolicyID, &empty)
	if err != nil {
		return err
	}
	if empty {
		out.Gaps = append(out.Gaps, "repositories")
		return nil
	}
	var d analysis.RD
	var visible bool
	var task string
	err = a.Tx.QueryRow(ctx, `select x.findings,t.id::text,not exists(
 select from jsonb_array_elements_text(t.input->'evidence_refs') ref
 where not exists(select from evidence e where e.id::text=ref and e.ticket_id=$2 and e.revision=$3
 and e.kind='repository_inspection' and e.expires_at>clock_timestamp())) and not exists(
 select from assessments f join assessment_evidence l on l.assessment_id=f.id
 left join evidence e on e.id=l.evidence_id and e.ticket_id=$2 and e.revision in ($3,$4)
 and (e.expires_at is null or e.expires_at>clock_timestamp()) and e.object_id is null
 where f.analysis_id=x.id and e.id is null)
 from analyses x join agent_tasks t on t.id=x.task_id and t.role='rd' and t.state='completed'
 where x.run_id=$1 and x.route='analysis' and t.input_version_id=$5 and t.policy_id=$6
 order by x.created_at desc,x.id desc limit 1`, r.RunID, a.Ticket, a.Input, a.Source, r.Job.Version, r.PolicyID).Scan(&d, &task, &visible)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !visible {
		out.Gaps = append(out.Gaps, "evidence")
		return nil
	}
	var targets []analysis.Target
	if d.Decision == "approval_required" || d.Decision == "repair_candidate" {
		p, err := decision.LatestPlan(ctx, a.Tx, r, d.Risk)
		if err != nil {
			return err
		}
		out.Plan = &p
		targets = p.Targets
	}
	ok, err := repository.Visible(ctx, a.Tx, task, targets)
	if err != nil {
		return err
	}
	if !ok {
		out.Plan = nil
		out.Gaps = append(out.Gaps, "repositories")
		return nil
	}
	out.Rd = &d
	return nil
}

func history(ctx context.Context, a ticket.AnalysisAccess, out *analysis.Analysis, current string) error {
	rows, err := a.Tx.Query(ctx, `with decisions as (
 select h.*,x.plan_id,row_number() over(partition by h.target_id order by h.created_at desc,h.id desc) as n
 from repair_approvals h join repair_targets x on x.id=h.target_id
 join repair_plans p on p.id=x.plan_id join workflow_runs w on w.id=p.run_id
 where w.ticket_id=$1 and h.ticket_version_id=w.version_id and h.policy_id=w.policy_id and h.plan_digest=p.digest)
 select h.decision,p.id::text,p.version::text,q.version::text,h.reason,h.reviewer_id::text,'i'||v.revision,h.plan_digest,h.created_at,
 w.stopped_at is null and w.state in ('paused','running') and q.enabled and q.version::text=$2
 and t.control='active' and t.closed_at is null and t.deleted_at is null and v.revision=t.current_revision
 and bool_and(h.n=1) and count(distinct h.target_id)=(select count(*) from repair_targets where plan_id=p.id)
 from decisions h join repair_plans p on p.id=h.plan_id join workflow_runs w on w.id=p.run_id
 join tickets t on t.id=w.ticket_id join policies q on q.id=w.policy_id join ticket_versions v on v.id=w.version_id
 group by h.decision,p.id,q.id,h.reason,h.reviewer_id,v.id,h.plan_digest,h.created_at,w.id,t.id
 order by h.created_at desc,p.id,h.reviewer_id`, a.Ticket, current)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var h analysis.Approval
		var at time.Time
		v := &h.Review
		if err = rows.Scan(&v.Action, &v.PlanID, &v.PlanRevision, &v.PolicyRevision, &v.Reason, &h.ReviewerID, &h.InputRevision, &h.PlanDigest, &at, &h.Effective); err != nil {
			return err
		}
		h.DecidedAt = at.UTC().Format(time.RFC3339Nano)
		h.Effective = h.Effective && out.Plan != nil && out.Plan.Digest == h.PlanDigest && out.Plan.PlanID == v.PlanID
		out.History = append(out.History, h)
	}
	return rows.Err()
}

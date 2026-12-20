package workflow

import (
	"context"
	"errors"
	"slices"
	"strings"

	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Inspect must independently authorize the reviewer, evidence and every
// requested path and return the trusted current base. Never contact Git here.
type Reviews struct {
	Visible func(context.Context, ticket.AnalysisAccess, analysis.Approval, []string) (bool, error)
	Inspect func(context.Context, pgx.Tx, analysis.Run, analysis.Target) (base string, authorized bool, err error)
}

var _ analysis.Reviewer = Reviews{}
var _ ticket.ReviewPort = Reviews{}

var stale = ticket.AnalysisError(412)
var forbidden = ticket.AnalysisError(403)

func accessScope(a ticket.AnalysisAccess) platform.Scope {
	var s platform.Scope
	s.OrganizationID.Scan(a.Org)
	s.WorkspaceID.Scan(a.Workspace)
	s.UserID.Scan(a.User)
	return s
}

func (s Reviews) CanReview(ctx context.Context, a ticket.AnalysisAccess) bool {
	_, err := s.check(ctx, a.Tx, accessScope(a), a.Ticket, nil, false)
	return err == nil
}

func (s Reviews) Decide(ctx context.Context, a ticket.AnalysisAccess, q ticket.ReviewRequest) error {
	return s.ReviewPlan(ctx, a.Tx, accessScope(a), a.Ticket, analysis.Review{Action: q.Action, PlanID: q.PlanID, PlanRevision: q.PlanRevision, PolicyRevision: q.PolicyRevision, Reason: q.Reason})
}

type reviewSnapshot struct {
	run          analysis.Run
	plan         analysis.Plan
	member, risk string
	ids          []string
}

func (s Reviews) ReviewPlan(ctx context.Context, tx pgx.Tx, scope platform.Scope, id string, q analysis.Review) error {
	if q.Action != "approve" && q.Action != "reject" || strings.TrimSpace(q.Reason) == "" {
		return ticket.AnalysisError(400)
	}
	v, err := s.check(ctx, tx, scope, id, &q, false)
	if err != nil {
		return err
	}
	for _, target := range v.ids {
		_, err = tx.Exec(ctx, `insert into repair_approvals(id,organization_id,workspace_id,target_id,ticket_version_id,reviewer_id,decision,plan_digest,policy_id,reason)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, uuid.Must(uuid.NewV7()), scope.OrganizationID, scope.WorkspaceID, target, v.run.Job.Version, v.member, q.Action, v.plan.Digest, v.run.PolicyID, q.Reason)
		if err != nil {
			return err
		}
	}
	if q.Action == "reject" {
		return s.Invalidate(ctx, tx, id, v.run.RunID, q.PlanID, v.plan.Digest)
	}
	_, err = tx.Exec(ctx, "update tickets set phase='repair' where id=$1", id)
	return err
}

func missing(err, fallback error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fallback
	}
	return err
}

// check runs under the workspace lock. Keep the run locked while selecting
// its immutable plan and targets. Writers of newer plans take the same lock.
func (s Reviews) check(ctx context.Context, tx pgx.Tx, scope platform.Scope, id string, q *analysis.Review, execute bool) (reviewSnapshot, error) {
	var v reviewSnapshot
	r, p := &v.run, &v.plan
	r.Scope = scope
	r.Job.Ticket = id
	if s.Inspect == nil {
		return v, forbidden
	}
	var ok bool
	err := tx.QueryRow(ctx, `select true from workspaces w join organizations o on o.id=w.organization_id
 where w.id=$1 and o.id=$2 and o.state='active' and w.state='active' for share`, scope.WorkspaceID, scope.OrganizationID).Scan(&ok)
	if err != nil {
		return v, missing(err, forbidden)
	}
	phase, lock := "approval", " for share of t,f,p,b"
	if execute {
		phase = "repair"
	}
	if q != nil && !execute {
		lock = " for update of t,f for share of p,b"
	}
	err = tx.QueryRow(ctx, `select f.id::text,v.id::text,'i'||v.revision,v.source_revision,p.id::text,p.version::text,p.mode,p.max_risk,b.writer_epoch
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id and f.version_id=v.id
 join policies p on p.id=f.policy_id and p.enabled and not exists(select from policies newer where newer.version>p.version) and p.mode in ('controlled_repair','autonomous_repair')
 join source_bindings b on b.id=t.binding_id and b.enabled_at is not null and not b.filters?'_deleted' and 'read'=any(b.allowed_actions)
 where t.id=$1 and t.workspace_id=$2 and t.phase=$3 and t.control='active' and t.deleted_at is null and t.closed_at is null and t.status not in ('closed','cancelled')
 and f.round=(select max(round) from workflow_runs where ticket_id=t.id) and f.state='paused' and f.stopped_at is null
 and (b.kind='builtin' or exists(select from connection_grants g join connections c on c.id=g.connection_id
 where g.id=b.grant_id and g.revoked_at is null and b.allowed_actions<@g.actions and c.enabled and c.kind=b.kind and c.instance_key=t.instance_key
 and (c.private_workspace_id is null or c.private_workspace_id=b.workspace_id) for share))`+lock, id, scope.WorkspaceID, phase).Scan(&r.RunID, &r.Job.Version, &r.InputRevision, &r.Job.Revision, &r.PolicyID, &r.PolicyRevision, &r.Policy.Mode, &r.Policy.MaxRisk, &r.Job.Epoch)
	if err != nil {
		return v, missing(err, stale)
	}
	r.Policy.Enabled = true
	err = tx.QueryRow(ctx, `select id::text,version::text,digest,'R'||risk,scope,strategy,verification,acceptance
 from repair_plans where run_id=$1 order by version desc limit 1`, r.RunID).Scan(&p.PlanID, &p.PlanRevision, &p.Digest, &v.risk, &p.Scope, &p.Strategy, &p.Verification, &p.Acceptance)
	if err != nil {
		return v, missing(err, stale)
	}
	if q != nil && (q.PlanID != p.PlanID || q.PlanRevision != p.PlanRevision || q.PolicyRevision != r.PolicyRevision) {
		return v, stale
	}
	if v.risk < "R1" || v.risk > "R3" {
		return v, forbidden
	}
	rows, err := tx.Query(ctx, `select id::text,repo_id::text,base_commit,allowed_paths,rule_version,deploy_order from repair_targets where plan_id=$1 order by deploy_order,id`, p.PlanID)
	if err != nil {
		return v, err
	}
	var target string
	var t analysis.Target
	_, err = pgx.ForEachRow(rows, []any{&target, &t.RepositoryID, &t.BaseCommit, &t.AllowedPaths, &t.RuleVersion, &t.DeployOrder}, func() error {
		if t.DeployOrder != int64(len(v.ids)) || len(t.AllowedPaths) == 0 {
			return stale
		}
		v.ids = append(v.ids, target)
		p.Targets = append(p.Targets, t)
		return nil
	})
	if err != nil {
		return v, err
	}
	digest, err := policy.Digest(*r, v.risk, *p)
	if err != nil || digest != p.Digest || len(v.ids) == 0 {
		return v, stale
	}
	// A single decision must cover every target, with no competing rows.
	var reviewer string
	err = tx.QueryRow(ctx, `select coalesce(min(reviewer_id::text),''),case when $2 then
 count(*)=$3 and count(distinct target_id)=$3 and count(distinct reviewer_id)=1 and count(distinct created_at)=1 and count(distinct reason)=1
 and bool_and(decision='approve' and ticket_version_id=$4 and policy_id=$5 and plan_digest=$6)
 else count(*)=0 end from repair_approvals where target_id=any($1::uuid[])`, v.ids, execute, len(v.ids), r.Job.Version, r.PolicyID, p.Digest).Scan(&reviewer, &ok)
	if err != nil {
		return v, err
	}
	if !ok {
		return v, stale
	}
	var user string
	err = tx.QueryRow(ctx, `select wm.id::text,u.id::text from workspace_members wm join organization_members om on om.id=wm.member_id
 join users u on u.id=om.user_id join member_roles mr on mr.member_id=wm.id and mr.role='reviewer'
 where wm.workspace_id=$1 and wm.state='active' and om.state='active' and u.kind='human' and u.disabled_at is null
 and (case when $2::text='' then u.id=$3 else wm.id::text=$2 and mr.created_at<=(select min(created_at) from repair_approvals where target_id=$4) end)
 for share of wm,om,u`, scope.WorkspaceID, reviewer, scope.UserID, v.ids[0]).Scan(&v.member, &user)
	if err != nil {
		return v, missing(err, forbidden)
	}
	r.Scope.UserID.Scan(user)
	if err = v.evidence(ctx, tx); err != nil {
		return v, err
	}
	if err = s.targets(ctx, tx, v); err != nil {
		return v, err
	}
	return v, nil
}

func (s Reviews) targets(ctx context.Context, tx pgx.Tx, v reviewSnapshot) error {
	var ok bool
	for _, t := range v.plan.Targets {
		var version int64
		err := tx.QueryRow(ctx, `select coalesce(max(version),0) from repository_rules where repo_id=$1`, t.RepositoryID).Scan(&version)
		if err != nil {
			return err
		}
		if version != t.RuleVersion {
			return stale
		}
		err = tx.QueryRow(ctx, `select true from repositories r where r.id=$1
 and (mode<>'remote' or exists(select from connection_grants g join connections c on c.id=g.connection_id
 where g.id=r.grant_id and g.revoked_at is null and 'read'=any(g.actions) and c.enabled and c.kind in ('git','gitlab')
 and (c.private_workspace_id is null or c.private_workspace_id=r.workspace_id) for share))
 and (mode<>'external' or exists(select from agent_instances i where i.id=r.instance_id and i.revoked_at is null and i.credential_hash is not null for share))
 and (select count(distinct action)=2 and bool_and(effect='allow' and 'R'||risk_floor<=$3)
 from repository_rules where repo_id=r.id and version=$2 and action in ('read','modify')) for share of r`, t.RepositoryID, version, v.risk).Scan(&ok)
		if err != nil {
			return missing(err, forbidden)
		}
		probe := t
		probe.BaseCommit = ""
		probe.AllowedPaths = slices.Clone(t.AllowedPaths)
		base, allowed, err := s.Inspect(ctx, tx, v.run, probe)
		if err != nil {
			return err
		}
		if !allowed || strings.TrimSpace(base) == "" {
			return forbidden
		}
		if base != t.BaseCommit {
			return stale
		}
	}
	return nil
}

func (v reviewSnapshot) evidence(ctx context.Context, tx pgx.Tx) error {
	r := v.run
	var ok bool
	err := tx.QueryRow(ctx, `with rd as (
 select a.id,a.findings,a.risk from analyses a join agent_tasks t on t.id=a.task_id
 join work_items j on j.id=t.work_id and j.run_id=a.run_id and j.stage='analysis' and j.state='completed' and j.writer_epoch=$2
 where a.run_id=$1 and a.route='analysis' and t.state='completed' and t.cancelled_at is null and t.role='rd'
 and t.input_version_id=$3 and t.policy_id=$4 order by a.created_at desc,a.id desc limit 1 for share of t,j)
 select count(*)=5 and min(score)>0 and sum(score)>=8 and bool_and(
 exists(select from assessment_evidence where assessment_id=f.id)
 and not exists(select from assessment_evidence l join evidence e on e.id=l.evidence_id where l.assessment_id=f.id
 and (e.ticket_id<>$5 or e.revision not in ($6,$7) or e.expires_at<=clock_timestamp()
 or e.object_id is not null and not exists(select from objects o join ticket_attachments h on h.object_id=o.id
 where o.id=e.object_id and o.state='available' and o.deleted_at is null and (o.expires_at is null or o.expires_at>clock_timestamp())
 and h.ticket_id=$5 and h.withdrawn_at is null and (h.comment_id is null or exists(select from ticket_comments c where c.id=h.comment_id and c.deleted_at is null for share)) for share))))
 from rd join assessments f on f.analysis_id=rd.id where 'R'||rd.risk=$8 and rd.findings->>'decision' in ('approval_required','repair_candidate')`,
		r.RunID, r.Job.Epoch, r.Job.Version, r.PolicyID, r.Job.Ticket, r.InputRevision, r.Job.Revision, v.risk).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return forbidden
	}
	return nil
}

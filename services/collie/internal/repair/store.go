package repair

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/queue"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrStopped = errors.New("repair requires handoff")
var stale = ticket.AnalysisError(412)

func id() string { return uuid.Must(uuid.NewV7()).String() }

type Key struct{ Ticket, Run, Plan, Digest string }

// Evidence is obtained independently of the approved plan. Authorize must
// recheck executor and reviewer visibility, grants, evidence, physical paths,
// tools and egress against the locked rows. No I/O outside tx in Authorize.
type Evidence struct {
	Revision  string
	Bases     map[string]string
	Authorize func(context.Context, pgx.Tx, platform.Scope, string, Execution) error
}
type group struct {
	Key
	Version, Revision, Policy, Input, PolicyRevision, Reviewer, Mode string
	Epoch                                                            int64
	Limit, Minutes                                                   int
	Targets                                                          []Execution
}

func (s Store) scope() platform.Scope {
	var p platform.Scope
	p.OrganizationID.Scan(s.Queue.Org)
	p.WorkspaceID.Scan(s.Queue.Workspace)
	p.UserID.Scan(s.Queue.User)
	return p
}

func lock(ctx context.Context, tx pgx.Tx, k Key, state, phase string) (string, error) {
	var v string
	if err := tx.QueryRow(ctx, "select id::text from workspaces where id=scope_id('app.workspace_id') for update").Scan(&v); err != nil {
		return "", err
	}
	if err := tx.QueryRow(ctx, "select id::text from tickets where id=$1 for update", k.Ticket).Scan(&v); err != nil {
		return "", err
	}
	err := tx.QueryRow(ctx, `select v.id::text from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join workflow_runs f on f.ticket_id=t.id and f.version_id=v.id join repair_plans p on p.run_id=f.id
 where t.id=$1 and f.id=$2 and p.id=$3 and p.digest=$4 and f.state=$5 and t.phase=$6
 and t.control='active' and t.closed_at is null and t.deleted_at is null and t.status not in ('closed','cancelled')
 and f.stopped_at is null and f.round=(select max(round) from workflow_runs where ticket_id=t.id)
 and p.version=(select max(version) from repair_plans where run_id=f.id) for update of f`, k.Ticket, k.Run, k.Plan, k.Digest, state, phase).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", stale
	}
	return v, err
}

func (s Store) load(ctx context.Context, tx pgx.Tx, k Key, e Evidence, j queue.Job) (group, error) {
	g := group{Key: k}
	state, phase := "paused", "repair"
	if j.ID != "" {
		state, phase = "running", j.Stage
	}
	v, err := lock(ctx, tx, k, state, phase)
	if err != nil {
		return g, err
	}
	g.Version = v
	var p analysis.Plan
	var risk, binding, external, instance string
	err = tx.QueryRow(ctx, `select v.source_revision,'i'||v.revision,b.writer_epoch,b.id::text,t.external_id,t.instance_key,
 a.id::text,a.version::text,a.mode,a.max_attempts,a.minutes,p.id::text,p.version::text,p.digest,'R'||p.risk,p.scope,p.strategy,p.verification,p.acceptance
 from workflow_runs f join tickets t on t.id=f.ticket_id join ticket_versions v on v.id=f.version_id
 join source_bindings b on b.id=t.binding_id join policies a on a.id=f.policy_id
 join repair_plans p on p.run_id=f.id join workspaces w on w.id=t.workspace_id join organizations o on o.id=w.organization_id
 where f.id=$1 and p.id=$2 and o.state='active' and w.state='active' and a.enabled and a.mode in ('controlled_repair','autonomous_repair')
 and p.risk between 1 and least(3,a.max_risk) for share of b,a,o`, k.Run, k.Plan).Scan(&g.Revision, &g.Input, &g.Epoch, &binding, &external, &instance, &g.Policy, &g.PolicyRevision, &g.Mode, &g.Limit, &g.Minutes, &p.PlanID, &p.PlanRevision, &p.Digest, &risk, &p.Scope, &p.Strategy, &p.Verification, &p.Acceptance)
	if err != nil {
		return g, err
	}
	b, err := s.Queue.Access(ctx, tx, binding, external, "read")
	if err != nil {
		return g, err
	}
	if b.Instance != instance || g.Revision != e.Revision || e.Authorize == nil {
		return g, ErrStopped
	}
	var approved analysis.Plan
	if j.ID == "" {
		approved, err = s.Approval.CheckExecution(ctx, tx, s.scope(), k.Ticket, k.Run, k.Plan, k.Digest, e.Revision)
	} else {
		if j.Version != v || j.Revision != g.Revision || j.Epoch != g.Epoch || j.Ticket != k.Ticket {
			return g, stale
		}
		w := ticket.Writer{TicketID: k.Ticket, InputID: v, JobID: j.ID, Owner: j.Owner, Token: j.Token, Epoch: j.Epoch}
		err = w.CheckWrite(ctx, tx)
		if err == nil {
			var ok bool
			err = tx.QueryRow(ctx, "select true from work_items where id=$1 and run_id=$2 and stage=$3 and lease_until>clock_timestamp()", j.ID, k.Run, phase).Scan(&ok)
		}
	}
	if err != nil {
		return g, err
	}
	rows, err := tx.Query(ctx, `select x.id::text,x.repo_id::text,x.base_commit,x.allowed_paths,x.rule_version,x.deploy_order,r.base_branch,
 a.id::text,u.id::text,a.created_at,a.reason,coalesce(h.id::text,''),coalesce(h.branch,'')
 from repair_targets x join repositories r on r.id=x.repo_id
 join repair_approvals a on a.target_id=x.id join workspace_members m on m.id=a.reviewer_id
 join organization_members om on om.id=m.member_id join users u on u.id=om.user_id
 left join repair_tasks h on h.target_id=x.id
 where x.plan_id=$1 and a.ticket_version_id=$2 and a.policy_id=$3 and a.plan_digest=$4 and a.decision='approve'
 and (select count(*) from repair_approvals where target_id=x.id)=1
 and m.state='active' and om.state='active' and u.kind='human' and u.disabled_at is null
 and exists(select from member_roles where member_id=m.id and role='reviewer' and created_at<=a.created_at)
 and x.rule_version=(select max(version) from repository_rules where repo_id=r.id)
 and (select count(distinct action)=2 and bool_and(effect='allow' and 'R'||risk_floor<=$5)
 from repository_rules where repo_id=r.id and version=x.rule_version and action in ('read','modify'))
 order by x.deploy_order,x.id for share of r,m,om,u`, k.Plan, v, g.Policy, k.Digest, risk)
	if err != nil {
		return g, err
	}
	defer rows.Close()
	var at time.Time
	var reason string
	for rows.Next() {
		x := Execution{WorkspaceID: s.Queue.Workspace, TicketID: k.Ticket, VersionID: v, SourceRevision: g.Revision, RunID: k.Run, PlanID: k.Plan, PlanDigest: k.Digest, PolicyID: g.Policy, WriterEpoch: g.Epoch, Risk: risk}
		t := &x.Target
		var user, why, branch string
		var when time.Time
		if err = rows.Scan(&x.TargetID, &t.RepositoryID, &t.BaseCommit, &t.AllowedPaths, &t.RuleVersion, &t.DeployOrder, &x.BaseBranch, &x.ApprovalID, &user, &when, &why, &x.RepairID, &branch); err != nil {
			return g, err
		}
		if len(g.Targets) == 0 {
			g.Reviewer, at, reason = user, when, why
		}
		if user != g.Reviewer || !when.Equal(at) || why != reason || t.DeployOrder != int64(len(g.Targets)) || !oid.MatchString(t.BaseCommit) || e.Bases[t.RepositoryID] != t.BaseCommit || !paths(t.AllowedPaths) {
			return g, ErrStopped
		}
		if j.ID == "" {
			if x.RepairID != "" {
				return g, stale
			}
			x.RepairID = id()
		} else if x.RepairID == "" || branch != "repair/"+x.RepairID {
			return g, ErrStopped
		}
		g.Targets = append(g.Targets, x)
		p.Targets = append(p.Targets, *t)
	}
	if err = rows.Err(); err != nil {
		return g, err
	}
	var count int
	if err = tx.QueryRow(ctx, "select count(*) from repair_targets where plan_id=$1", k.Plan).Scan(&count); err != nil {
		return g, err
	}
	r := analysis.Run{RunID: k.Run, Job: queue.Job{Version: v}, InputRevision: g.Input, PolicyID: g.Policy, PolicyRevision: g.PolicyRevision}
	digest, err := policy.Digest(r, risk, p)
	if err != nil || count == 0 || count != len(g.Targets) || digest != k.Digest || j.ID == "" && !reflect.DeepEqual(p, approved) {
		return g, ErrStopped
	}
	for _, x := range g.Targets {
		if err = e.Authorize(ctx, tx, s.scope(), g.Reviewer, x); err != nil {
			return g, err
		}
	}
	if j.ID != "" {
		var ok bool
		err = tx.QueryRow(ctx, "select true from workflow_events where run_id=$1 and stage='repair' and reason=$2", k.Run, g.seal()).Scan(&ok)
	}
	return g, err
}

func (g group) seal() string {
	b, _ := json.Marshal(g)
	return fmt.Sprintf("repair.approved/%x", sha256.Sum256(b))
}

func event(ctx context.Context, tx pgx.Tx, run, stage, reason string) error {
	return appendEvent(ctx, tx, id(), run, stage, reason)
}

func appendEvent(ctx context.Context, tx pgx.Tx, eventID, run, stage, reason string) error {
	_, err := tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason)
 select $1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,coalesce(max(sequence),0)+1,$3,scope_id('app.user_id')::text,$4
 from workflow_events where run_id=$2`, eventID, run, stage, reason)
	return err
}

func schedule(ctx context.Context, tx pgx.Tx, g group, stage string) error {
	job, err := queue.Schedule(ctx, tx, g.Version, stage, 0, 0)
	if err != nil {
		return err
	}
	var ok bool
	return tx.QueryRow(ctx, "select true from work_items where id=$1 and run_id=$2 and writer_epoch=$3 and state='pending' and attempts=0", job, g.Run, g.Epoch).Scan(&ok)
}

// Start consumes a trusted current-plan notification. A denial must survive
// the caller seeing an error, so invalidate in a separate successful commit.
func (s Store) Start(ctx context.Context, k Key) error {
	if s.Fetch == nil || s.Approval == nil {
		return ErrStopped
	}
	e, err := s.Fetch(ctx, k)
	if err != nil {
		return errors.Join(err, s.Invalidate(ctx, k))
	}
	var denied error
	err = s.Queue.Within(ctx, func(tx pgx.Tx) error {
		g, err := s.load(ctx, tx, k, e, queue.Job{})
		if err != nil {
			if g.Version == "" {
				return err
			}
			denied = err
			return s.Approval.Invalidate(ctx, tx, k.Ticket, k.Run, k.Plan, k.Digest)
		}
		for _, x := range g.Targets {
			_, err = tx.Exec(ctx, `insert into repair_tasks(id,organization_id,workspace_id,target_id,branch,state)
 values($1,$2,$3,$4,$5,'pending')`, x.RepairID, s.Queue.Org, x.WorkspaceID, x.TargetID, "repair/"+x.RepairID)
			if err != nil {
				return err
			}
		}
		if err = event(ctx, tx, k.Run, "repair", g.seal()); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "update workflow_runs set state='running' where id=$1", k.Run); err != nil {
			return err
		}
		return schedule(ctx, tx, g, "repair")
	})
	return errors.Join(denied, err)
}

func (s Store) Invalidate(ctx context.Context, k Key) error {
	return s.Queue.Within(ctx, func(tx pgx.Tx) error {
		if _, err := lock(ctx, tx, k, "paused", "repair"); err != nil {
			return err
		}
		return s.Approval.Invalidate(ctx, tx, k.Ticket, k.Run, k.Plan, k.Digest)
	})
}

type Passed struct {
	Execution
	Output           Output
	DiffID, ReportID string
}

// CheckReview revalidates the entire group in T21's leased transaction.
// Fetch evidence before opening tx. Stop on denial after rollback.
func (s Store) CheckReview(ctx context.Context, tx pgx.Tx, k Key, e Evidence, j queue.Job) ([]Passed, error) {
	if j.Stage != "review" || j.ID == "" {
		return nil, ErrStopped
	}
	g, err := s.load(ctx, tx, k, e, j)
	if err != nil {
		return nil, err
	}
	var out []Passed
	for _, x := range g.Targets {
		var b string
		var item Passed
		var attempt, diff, report string
		var number int
		err = tx.QueryRow(ctx, `select a.id::text,a.number,a.task_id::text,a.diff_id::text,a.test_report_id::text,d.digest,r.digest,e.reason
 from repair_tasks h join repair_attempts a on a.repair_id=h.id join workflow_events e on e.id=a.id and e.run_id=$2 and e.stage='repair'
 join objects d on d.id=a.diff_id join objects r on r.id=a.test_report_id
 where h.id=$1 and h.state in ('reviewing','completed') and a.result='passed'
 and a.number=(select max(number) from repair_attempts where repair_id=h.id)
 and d.state='available' and r.state='available' and d.deleted_at is null and r.deleted_at is null
 and (d.expires_at is null or d.expires_at>clock_timestamp()) and (r.expires_at is null or r.expires_at>clock_timestamp()) for share of h,d,r`, x.RepairID, k.Run).Scan(&attempt, &number, &x.TaskID, &item.DiffID, &item.ReportID, &diff, &report, &b)
		if err != nil {
			return nil, err
		}
		var rec outcome
		if json.Unmarshal([]byte(b), &rec) != nil || rec.Request.AttemptID != attempt || rec.Request.Number != number || rec.Request.BaseCommit != x.Target.BaseCommit ||
			!reflect.DeepEqual(rec.Request.AllowedPaths, x.Target.AllowedPaths) || rec.Output.AttemptID != attempt || rec.Output.Status != "passed" || !rec.Output.Reclaimed || rec.Output.DiffDigest != diff || rec.Output.ReportDigest != report {
			return nil, ErrStopped
		}
		x.Request = rec.Request
		item.Execution, item.Output = x, rec.Output
		out = append(out, item)
	}
	return out, nil
}

// Stop never changes a newer input, takeover, or closed ticket.
func (s Store) Stop(ctx context.Context, k Key, j queue.Job) error {
	if j.Stage != "repair" && j.Stage != "review" {
		return stale
	}
	return s.Queue.Within(ctx, func(tx pgx.Tx) error {
		v, err := lock(ctx, tx, k, "running", j.Stage)
		if err != nil {
			return err
		}
		if v != j.Version || k.Ticket != j.Ticket {
			return stale
		}
		var ok bool
		err = tx.QueryRow(ctx, `select true from work_items where id=$1 and run_id=$2 and stage=$3 and lease_token=$4 and writer_epoch=$5
 and (state='reconciling' or state='leased' and lease_owner=$6) for update`, j.ID, k.Run, j.Stage, j.Token, j.Epoch, j.Owner).Scan(&ok)
		if errors.Is(err, pgx.ErrNoRows) {
			return stale
		}
		if err != nil {
			return err
		}
		if err = queue.StopVersion(ctx, tx, v, "repair_stopped"); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update repair_tasks h set state=case when h.state='running' or receipt_id is not null then 'reconciling' else 'blocked' end
 from repair_targets x where x.plan_id=$1 and h.target_id=x.id and h.state in ('pending','running','reviewing')`, k.Plan)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "update tickets set control='blocked',phase='handoff' where id=$1", j.Ticket); err != nil {
			return err
		}
		return event(ctx, tx, k.Run, j.Stage, "repair.stopped")
	})
}

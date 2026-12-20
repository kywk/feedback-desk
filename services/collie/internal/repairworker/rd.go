package repairworker

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/corgi"
	"collie/internal/platform"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

func (w *worker) gateway() corgi.Config {
	c, q := w.cfg, w.store.Queue
	return corgi.Config{Origin: c.Origin, Parent: c.Parent, Organization: q.Org, Workspace: q.Workspace, Provider: c.Provider, Version: c.Version, PublicKey: c.PublicKey, Dir: c.Journal, Key: func(context.Context) (string, error) { return c.Key, nil }}
}

func (c config) approved(t agent.Task) string {
	var in struct {
		Role, Stage, Summary string
		Repositories         []string
		Approval             string   `json:"approval_ref"`
		Ticket               string   `json:"ticket_ref"`
		Instruction          string   `json:"instruction_revision"`
		Evidence             []string `json:"evidence_refs"`
		Criteria             []string `json:"acceptance_criteria"`
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(t.Input, &in) != nil || json.Unmarshal(t.Input, &fields) != nil || len(fields) != 14 || in.Role != "rd" || in.Stage != "repair" || in.Ticket != c.Plan.Ticket || in.Instruction != c.InstructionRevision || len(in.Repositories) != 1 || in.Evidence == nil || len(in.Evidence) != 0 || in.Criteria == nil || len(in.Criteria) != 0 {
		return ""
	}
	for _, name := range []string{"schema_version", "role", "stage", "ticket_ref", "task_ref", "attempt_ref", "input_revision", "instruction_revision", "policy_revision", "approval_ref", "repositories", "summary", "evidence_refs", "acceptance_criteria"} {
		if fields[name] == nil {
			return ""
		}
	}
	id := in.Repositories[0]
	p, ok := c.Targets[id]
	if !ok || in.Summary != p.Summary || in.Approval != p.Approval || !slices.Equal(t.Required, []string{"text", "read", "modify"}) || t.Currency != c.Currency || t.MaxTokens > c.Tokens || t.MaxCost > c.Cost || t.Deadline.After(c.Deadline) {
		return ""
	}
	return id
}
func (w *worker) check(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
	if w.review != nil {
		return w.checkReviewer(ctx, tx, s, t, e)
	}
	var deny authority.Decision
	c, j, r := w.cfg, w.job, t.Route
	if s != w.scope || t.Phase != "repair" || r.Source != "corgi" || r.Protocol != "a2a_1.0" || r.Provider != c.Provider || r.ProviderVersion != c.Version || r.Definition != c.Definition || r.Target != c.Alias || r.Instruction != c.Instruction || r.Instance != "" {
		return deny, agent.ErrDenied
	}
	var ok bool
	err := tx.QueryRow(ctx, `select true from work_items j join workflow_runs f on f.id=j.run_id join tickets t on t.id=f.ticket_id
 join repair_plans p on p.run_id=f.id join repair_targets x on x.plan_id=p.id join repair_tasks h on h.target_id=x.id
 where j.id=$1 and j.stage='repair' and f.version_id=$2 and f.id=$3 and t.id=$4 and t.binding_id=$5 and p.id=$6 and p.digest=$7 and 'repair:'||h.id=$8`, t.Work, t.Version, c.Plan.Run, c.Plan.Ticket, c.Binding, c.Plan.Plan, c.Plan.Digest, t.Key).Scan(&ok)
	if err != nil {
		return deny, err
	}
	switch e.Action {
	case "recover", "cancel", "cancelled":
		return authority.Decision{Caller: true, Recovery: true}, nil
	case "tool":
		return deny, agent.ErrDenied // no arbitrary remote tool arguments
	}
	repo := c.approved(t)
	if repo == "" || j.ID == "" || t.Work != j.ID || t.WorkLease != j.Token || t.WriterEpoch != j.Epoch || t.Version != j.Version {
		return deny, agent.ErrDenied
	}
	if err = w.liveGroup(ctx, tx, repo, t.Key, nil); err != nil {
		return deny, err
	}
	return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Approval: true, Recovery: true, Revision: w.revision, References: c.Targets[repo].DiffRefs, Repositories: map[string][]string{repo: {"read", "modify"}}}, nil
}

// Recheck all approval identities and T19 inspection evidence under R6's
// transaction. Never call CheckExecution on an already running plan.
func (w *worker) liveGroup(ctx context.Context, tx pgx.Tx, repo, key string, bases map[string]string) error {
	j, c := w.job, w.cfg
	if _, err := w.store.Queue.Access(ctx, tx, c.Binding, "", "read"); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `select f.policy_id::text,x.repo_id::text,x.base_commit,x.rule_version,x.allowed_paths,r.base_branch,
 a.id::text,u.id::text,h.id::text
 from work_items j join workflow_runs f on f.id=j.run_id join repair_plans p on p.run_id=f.id
 join repair_targets x on x.plan_id=p.id join repositories r on r.id=x.repo_id join repair_tasks h on h.target_id=x.id
 join repair_approvals a on a.target_id=x.id join workspace_members m on m.id=a.reviewer_id
 join organization_members o on o.id=m.member_id join users u on u.id=o.user_id
 where j.id=$1 and j.lease_owner=$2 and p.id=$3 and p.digest=$4 and f.state='running'
 and p.version=(select max(version) from repair_plans where run_id=f.id)
 and a.ticket_version_id=f.version_id and a.policy_id=f.policy_id and a.plan_digest=p.digest and a.decision='approve'
 and (select count(*) from repair_approvals where target_id=x.id)=1
 and m.state='active' and o.state='active' and u.disabled_at is null and u.kind='human'
 and exists(select from member_roles where member_id=m.id and role='reviewer' and created_at<=a.created_at)
 for share of m,o,u,r,h`, j.ID, j.Owner, c.Plan.Plan, c.Plan.Digest)
	if err != nil {
		return err
	}
	type item struct {
		x        repair.Execution
		reviewer string
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var v item
		x := &v.x
		x.RunID, x.PlanID, x.PlanDigest, x.TicketID, x.VersionID = c.Plan.Run, c.Plan.Plan, c.Plan.Digest, j.Ticket, j.Version
		err := row.Scan(&x.PolicyID, &x.Target.RepositoryID, &x.Target.BaseCommit, &x.Target.RuleVersion, &x.Target.AllowedPaths, &x.BaseBranch, &x.ApprovalID, &v.reviewer, &x.RepairID)
		return v, err
	})
	if err != nil {
		return err
	}
	if len(items) != len(c.Targets) {
		return agent.ErrDenied
	}
	found := false
	for _, v := range items {
		x := v.x
		if v.reviewer != items[0].reviewer || bases != nil && bases[x.Target.RepositoryID] != x.Target.BaseCommit {
			return agent.ErrDenied
		}
		if err = w.authorize(ctx, tx, w.scope, v.reviewer, x); err != nil {
			return err
		}
		if x.Target.RepositoryID == repo && key == "repair:"+x.RepairID {
			found = true
		}
	}
	if !found {
		return agent.ErrDenied
	}
	return nil
}

func (w *worker) task(ctx context.Context, h agent.Handle) (agent.Task, error) {
	var id string
	err := w.store.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "select task_id::text from agent_attempts where id=$1", h.Attempt).Scan(&id)
	})
	if err != nil {
		return agent.Task{}, err
	}
	t, err := w.store.Agents.Recover(ctx, w.scope, id)
	if err != nil || t.Handle() != h {
		return agent.Task{}, agent.ErrDenied
	}
	return t, nil
}
func (w *worker) live(ctx context.Context, t agent.Task, action string) error {
	if action == "cancel" {
		current, err := w.task(ctx, t.Handle())
		if err != nil || current.State != "cancelling" || current.Authorization != t.Authorization {
			return agent.ErrDenied
		}
		return nil
	}
	if err := w.store.Queue.Validate(ctx, w.job); err != nil {
		return err
	}
	e, err := w.store.Fetch(ctx, w.cfg.Plan)
	if err != nil || e.Revision != w.job.Revision {
		return agent.ErrDenied
	}
	return w.store.Queue.Within(ctx, func(tx pgx.Tx) error {
		if w.review == nil {
			if err := w.liveGroup(ctx, tx, w.cfg.approved(t), t.Key, e.Bases); err != nil {
				return err
			}
		}
		_, err := w.store.Agents.Auth.Authorize(ctx, tx, w.scope, t, agent.Event{Action: "heartbeat"})
		return err
	})
}
func (w *worker) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	t, err := w.task(ctx, a.Handle)
	if err != nil {
		return agent.Event{}, err
	}
	var original, stored any
	if t.State != "dispatched" || !time.Now().Before(t.Until) || json.Unmarshal(a.Input, &original) != nil || json.Unmarshal(t.Input, &stored) != nil || !reflect.DeepEqual(original, stored) || !a.Deadline.Equal(t.Deadline) {
		return agent.Event{}, agent.ErrDenied
	}
	t.Input, t.Deadline = a.Input, a.Deadline
	if !reflect.DeepEqual(t.Assignment(), a) {
		return agent.Event{}, agent.ErrDenied
	}
	if err = w.live(ctx, t, "send"); err != nil {
		return agent.Event{}, err
	}
	g, err := corgi.Open(ctx, w.gateway())
	if err != nil {
		return agent.Event{}, err
	}
	x, err := g.Bind(t, w.live)
	if err != nil {
		return agent.Event{}, err
	}
	return x.Send(ctx, a)
}
func (w *worker) restore(ctx context.Context, h agent.Handle) (agent.Executor, error) {
	t, err := w.task(ctx, h)
	if err != nil {
		return nil, err
	}
	g, err := corgi.Restore(w.gateway())
	if err != nil {
		return nil, err
	}
	return g.Bind(t, w.live)
}
func (w *worker) Lookup(ctx context.Context, h agent.Handle) (agent.Event, error) {
	x, err := w.restore(ctx, h)
	if err != nil {
		return agent.Event{}, err
	}
	return x.Lookup(ctx, h)
}
func (w *worker) Cancel(ctx context.Context, h agent.Handle) (agent.Event, error) {
	x, err := w.restore(ctx, h)
	if err != nil {
		return agent.Event{}, err
	}
	return x.Cancel(ctx, h)
}

package repair

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
)

// Route returns trusted, egress-approved RD configuration and remaining
// R6 budget in the caller's transaction. Never perform network I/O here.
type RD struct {
	Route                                  agent.Route
	InstructionRevision, Summary, Currency string
	Tokens, Cost                           int64
	Deadline                               time.Time
}
type Store struct {
	Queue    queue.Store
	Agents   agent.Store
	Executor agent.Executor
	Approval Approval
	Fetch    func(context.Context, Key) (Evidence, error)
	Route    func(context.Context, pgx.Tx, Execution) (RD, error)
	Sandbox  Sandbox
	Runner   Runner
}

type planner interface {
	Plan(context.Context, pgx.Tx, platform.Scope, agent.Request, agent.Route, int64) (string, error)
}

type step func(pgx.Tx, group) error

func (s Store) guard(ctx context.Context, k Key, j queue.Job, complete bool, apply step) error {
	if err := s.Queue.Validate(ctx, j); err != nil {
		return err
	}
	e, err := s.Fetch(ctx, k)
	if err != nil {
		return err
	}
	fn := func(tx pgx.Tx) error {
		g, err := s.load(ctx, tx, k, e, j)
		if err != nil {
			return err
		}
		if apply != nil {
			return apply(tx, g)
		}
		return nil
	}
	if complete {
		return s.Queue.Complete(ctx, j, fn)
	}
	return s.Queue.Within(ctx, fn)
}

// Process accepts only the repair job returned by the shared R7 Claim loop.
func (s Store) Process(ctx context.Context, j queue.Job) (err error) {
	if j.Stage != "repair" || j.ID == "" || s.Queue.TTL <= 0 {
		return ErrStopped
	}
	var k Key
	k.Ticket = j.Ticket
	err = s.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select f.id::text,p.id::text,p.digest from work_items w join workflow_runs f on f.id=w.run_id
 join repair_plans p on p.run_id=f.id where w.id=$1 and f.version_id=$2 and f.ticket_id=$3 order by p.version desc limit 1`, j.ID, j.Version, j.Ticket).Scan(&k.Run, &k.Plan, &k.Digest)
	})
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			c, done := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			defer done()
			err = errors.Join(err, s.Stop(c, k, j), s.Cleanup(c, j))
		}
	}()
	if s.Fetch == nil || s.Route == nil || s.Runner == nil || s.Sandbox == nil || s.Agents.DB == nil || s.Executor == nil {
		return ErrStopped
	}
	var targets []Execution
	err = s.guard(ctx, k, j, false, func(tx pgx.Tx, g group) error { targets = g.Targets; return nil })
	if err != nil {
		return err
	}
	work, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(max(time.Microsecond, min(time.Second, s.Queue.TTL/3)))
		defer tick.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-tick.C:
				pulse, done := context.WithTimeout(work, s.Queue.TTL/2)
				failed := s.Queue.Heartbeat(pulse, j) != nil || s.guard(pulse, k, j, false, nil) != nil
				done()
				if failed {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-finished }()
	for _, x := range targets {
		if err = s.processTarget(work, k, j, x); err != nil {
			return err
		}
	}
	if work.Err() != nil {
		return work.Err()
	}
	cancel()
	<-finished
	return s.guard(ctx, k, j, true, func(tx pgx.Tx, g group) error {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from repair_tasks h join repair_targets x on x.id=h.target_id where x.plan_id=$1
 and h.state='reviewing' and exists(select from repair_attempts a where a.repair_id=h.id and a.result='passed')`, k.Plan).Scan(&n); err != nil {
			return err
		}
		if n != len(g.Targets) {
			return ErrStopped
		}
		if _, err := tx.Exec(ctx, "update tickets set phase='review' where id=$1", j.Ticket); err != nil {
			return err
		}
		if err := event(ctx, tx, k.Run, "review", "repair.passed"); err != nil {
			return err
		}
		return schedule(ctx, tx, g, "review")
	})
}

func (s Store) dispatch(ctx context.Context, k Key, j queue.Job, x Execution) (agent.Task, error) {
	var req agent.Request
	var rd RD
	auth, ok := s.Agents.Auth.(planner)
	if !ok {
		return agent.Task{}, ErrStopped
	}
	err := s.guard(ctx, k, j, false, func(tx pgx.Tx, g group) error {
		var err error
		rd, err = s.Route(ctx, tx, x)
		if err != nil {
			return err
		}
		if rd.Tokens <= 0 || rd.Cost <= 0 || rd.Currency == "" {
			return ErrStopped
		}
		var first time.Time
		var tokens, cost int64
		err = tx.QueryRow(ctx, `select coalesce((select min(created_at) from workflow_events where run_id=$1 and reason='repair.begin'),now()),
 coalesce(sum(a.tokens),0)::bigint,coalesce(sum(a.cost)*100000000,0)::bigint
 from agent_tasks t join agent_attempts a on a.task_id=t.id where t.work_id=$2`, k.Run, j.ID).Scan(&first, &tokens, &cost)
		if err != nil {
			return err
		}
		var ready bool
		if err = tx.QueryRow(ctx, "select true from repair_tasks where id=$1 and state='pending' and not exists(select from agent_tasks where operation_key=$2) for update", x.RepairID, "repair:"+x.RepairID).Scan(&ready); err != nil {
			return err
		}
		if x.Target.DeployOrder == 0 {
			if err = event(ctx, tx, k.Run, "repair", "repair.begin"); err != nil {
				return err
			}
		}
		req = agent.Request{Task: id(), Key: "repair:" + x.RepairID, Work: j.ID, Version: j.Version, WorkLease: j.Token, WriterEpoch: j.Epoch, Policy: g.Policy, Phase: "repair",
			Required: []string{"text", "read", "modify"}, Currency: rd.Currency, Deadline: deadline(first, g, rd.Deadline).UTC().Truncate(time.Microsecond)}
		err = tx.QueryRow(ctx, `select least(token_budget-$2,$4::bigint),least((cost_limit*100000000)::bigint-$3,$5::bigint)
 from policies where id=$1 and token_budget>0 and cost_limit>0`, g.Policy, tokens, cost, rd.Tokens, rd.Cost).Scan(&req.MaxTokens, &req.MaxCost)
		if err != nil {
			return err
		}
		if req.MaxTokens <= 0 || req.MaxCost <= 0 || !time.Now().Before(req.Deadline) {
			return ErrStopped
		}
		req.Input, err = json.Marshal(map[string]any{"schema_version": "1.0", "role": "rd", "stage": "repair", "ticket_ref": j.Ticket, "task_ref": req.Task, "attempt_ref": id(),
			"policy_revision": g.PolicyRevision, "input_revision": strings.TrimPrefix(g.Input, "i"), "instruction_revision": rd.InstructionRevision,
			"summary": rd.Summary, "repositories": []string{x.Target.RepositoryID}, "approval_ref": x.ApprovalID, "acceptance_criteria": []string{}, "evidence_refs": []string{}})
		if err != nil {
			return err
		}
		req.Authorization, err = auth.Plan(ctx, tx, s.scope(), req, rd.Route, 1)
		return err
	})
	if err != nil {
		return agent.Task{}, err
	}
	t, err := s.Agents.Dispatch(ctx, s.scope(), req, rd.Route, "")
	if err != nil {
		return t, fmt.Errorf("RD Dispatch deployOrder=%d: %w", x.Target.DeployOrder, err)
	}
	c, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	if err = s.guard(c, k, j, false, nil); err != nil {
		return t, err
	}
	// External assignments are pulled only through the authenticated R6 endpoint.
	if t.Route.Source == "external" {
		for {
			select {
			case <-c.Done():
				return t, c.Err()
			case <-time.After(time.Second):
			}
			t, err = s.Agents.Recover(c, s.scope(), req.Task)
			if err != nil || t.State == "completed" {
				return t, err
			}
			if t.State != "running" && t.State != "dispatched" {
				return t, ErrStopped
			}
		}
	}
	ev, err := s.Executor.Send(c, t.Assignment())
	if err != nil {
		return t, err
	}
	for {
		if err = s.guard(c, k, j, false, nil); err != nil {
			return t, err
		}
		t, err = s.Agents.Apply(c, s.scope(), req.Task, ev)
		if err != nil || t.State == "completed" {
			return t, err
		}
		if t.State != "running" && t.State != "dispatched" && t.State != "reconciling" {
			return t, ErrStopped
		}
		select {
		case <-c.Done():
			return t, c.Err()
		case <-time.After(time.Second):
		}
		if err = s.guard(c, k, j, false, nil); err != nil {
			return t, err
		}
		if t.State != "reconciling" {
			t, err = s.Agents.Apply(c, s.scope(), req.Task, agent.Event{Action: "unknown", Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease})
			if err != nil || t.State != "reconciling" {
				return t, errors.Join(err, ErrStopped)
			}
		}
		ev, err = s.Executor.Lookup(c, t.Handle())
		if err != nil {
			return t, err
		}
	}
}

func refs(t agent.Task, x Execution) ([]string, error) {
	var result struct {
		Diff  []string `json:"diff_refs"`
		Repos []string `json:"repositories"`
		Stage string
		Risk  string `json:"risk_level"`
	}
	if t.State != "completed" || t.Proof == "" || t.ReceiptID == "" || json.Unmarshal(t.Result, &result) != nil || result.Stage != "repair" ||
		!slices.Equal(result.Repos, []string{x.Target.RepositoryID}) || result.Risk < "R1" || result.Risk > x.Risk || !unique(result.Diff) || len(result.Diff) == 0 {
		return nil, ErrStopped
	}
	return result.Diff, nil
}

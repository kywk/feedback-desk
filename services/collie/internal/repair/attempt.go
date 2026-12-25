package repair

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/queue"
	"github.com/jackc/pgx/v5"
)

// V1 attempts are append-only. A running task with an unmatched reservation
// must be reconciled, never considered a retry permit.
type reservation struct {
	Repair, Task, RDAttempt, Work, Attempt string
	Lease, Epoch                           int64
	Number                                 int
	Deadline                               time.Time
}

func record(ctx context.Context, tx pgx.Tx, k Key, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return event(ctx, tx, k.Run, "repair", string(b))
}
func reserve(ctx context.Context, tx pgx.Tx, g group, j queue.Job, t agent.Task, x Execution) error {
	r := x.Request
	if r.Number < 1 || r.Number > min(3, g.Limit) {
		return ErrStopped
	}
	var ok bool
	err := tx.QueryRow(ctx, `update repair_tasks h set state='running' where id=$1 and state='pending'
 and (select count(*) from repair_attempts where repair_id=h.id and result='failed')=$2
 and not exists(select from repair_targets x join repair_tasks prev on prev.target_id=x.id
 where x.plan_id=$3 and x.deploy_order<$4 and prev.state<>'reviewing')
 and exists(select from agent_tasks t join agent_attempts a on a.task_id=t.id join operation_receipts o on o.id=a.receipt_id
 where t.id=$5 and a.id=$6 and t.work_id=$7 and a.lease_token=$8 and t.role='rd' and t.cancelled_at is null
 and t.state='completed' and a.state='completed' and o.state='recorded' and t.deadline>clock_timestamp() and t.deadline=$9)
 returning true`, x.RepairID, r.Number-1, g.Plan, x.Target.DeployOrder, t.Task, t.Attempt, j.ID, j.Token, r.Deadline).Scan(&ok)
	if err != nil {
		return err
	}
	return record(ctx, tx, g.Key, reservation{x.RepairID, t.Task, t.Attempt, j.ID, r.AttemptID, j.Token, j.Epoch, r.Number, r.Deadline})
}

func finish(ctx context.Context, tx pgx.Tx, g group, x Execution, o Output, p Proof) error {
	r := x.Request
	next := "blocked"
	switch o.Status {
	case "passed":
		next = "reviewing"
	case "failed":
		if r.Number < min(g.Limit, 3) {
			next = "pending"
		}
	}
	for object, d := range map[string]string{p.DiffID: o.DiffDigest, p.ReportID: o.ReportDigest} {
		if object == "" {
			continue
		}
		var ok bool
		if err := tx.QueryRow(ctx, `select true from objects where id=$1 and digest=$2 and state='available' and deleted_at is null
 and (expires_at is null or expires_at>clock_timestamp()) for share`, object, d).Scan(&ok); err != nil {
			return err
		}
	}
	var ok bool
	err := tx.QueryRow(ctx, `update repair_tasks set state=$2 where id=$1 and state='running' and clock_timestamp()<$3::timestamptz returning true`, x.RepairID, next, r.Deadline).Scan(&ok)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into repair_attempts(id,organization_id,workspace_id,repair_id,number,task_id,result,diff_id,test_report_id,elapsed_ms)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$4,$5,nullif($6,'')::uuid,nullif($7,'')::uuid,$8)`,
		r.AttemptID, x.RepairID, r.Number, x.TaskID, o.Status, p.DiffID, p.ReportID, o.ElapsedMS)
	if err != nil {
		return err
	}
	b, err := json.Marshal(outcome{r, o})
	if err != nil {
		return err
	}
	return appendEvent(ctx, tx, r.AttemptID, g.Run, "repair", string(b))
}

// The event and append-only attempt share an ID for T21 lookup.
type outcome struct {
	Request Request
	Output  Output
}

func (s Store) processTarget(ctx context.Context, k Key, j queue.Job, x Execution) error {
	t, err := s.dispatch(ctx, k, j, x)
	if err != nil {
		return err
	}
	diff, err := refs(t, x)
	if err != nil {
		return err
	}
	x.TaskID = t.Task
	c, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	var previous Request
	for n := 1; n <= 3; n++ {
		x.Request = Request{Version: "1", AttemptID: id(), Number: n, BaseCommit: x.Target.BaseCommit, AllowedPaths: slices.Clone(x.Target.AllowedPaths), Deadline: t.Deadline.UTC(), Network: "none"}
		var limit int
		err = s.guard(c, k, j, false, func(tx pgx.Tx, g group) error {
			limit = min(3, g.Limit)
			return reserve(c, tx, g, j, t, x)
		})
		if err != nil {
			return err
		}
		patch, checks, err := s.Sandbox.Stage(c, x, slices.Clone(diff))
		if err != nil || !digest.MatchString(patch) || len(checks) == 0 || !unique(checks) || slices.ContainsFunc(checks, func(v string) bool { return !checkID.MatchString(v) }) ||
			n > 1 && (previous.PatchDigest != patch || !slices.Equal(previous.Checks, checks)) {
			return s.abandon(ctx, x)
		}
		x.Request.PatchDigest = patch
		x.Request.Checks = slices.Clone(checks)
		err = s.guard(c, k, j, false, func(tx pgx.Tx, g group) error {
			return record(c, tx, k, struct {
				AttemptID, Patch string
				Checks           []string
			}{x.Request.AttemptID, patch, checks})
		})
		if err != nil {
			return errors.Join(err, s.abandon(ctx, x))
		}
		o, p, err := s.run(c, x)
		if err != nil {
			return err
		}
		err = s.guard(c, k, j, false, func(tx pgx.Tx, g group) error { return finish(c, tx, g, x, o, p) })
		if err != nil {
			return err
		}
		if o.Status == "passed" {
			return nil
		}
		if o.Status != "failed" || n >= limit {
			return ErrStopped
		}
		previous = x.Request
	}
	return ErrStopped
}

func (s Store) abandon(ctx context.Context, x Execution) error {
	c, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	_, err := s.Sandbox.Inspect(c, x)
	return errors.Join(ErrStopped, err)
}

// Cleanup resumes only cancellation, including after takeover. Synchronize
// StopVersion's intent to the open R6 receipt before authenticating recovery.
func (s Store) Cleanup(ctx context.Context, j queue.Job) error {
	var t agent.Task
	err := s.Queue.Within(ctx, func(tx pgx.Tx) error {
		// A takeover may already have fenced this version. Only mark its
		// unfinished reservations for reconciliation, never touch the new ticket.
		_, err := tx.Exec(ctx, `update repair_tasks h set state=case when h.state='running' or h.receipt_id is not null then 'reconciling' else 'blocked' end
 from repair_targets x join repair_plans p on p.id=x.plan_id join workflow_runs f on f.id=p.run_id join work_items w on w.run_id=f.id
 where w.id=$1 and w.stage='repair' and f.version_id=$2 and f.state='cancelled' and h.target_id=x.id and h.state in ('pending','running','reviewing')`, j.ID, j.Version)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `select o.result from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts o on o.id=a.receipt_id where t.work_id=$1 and t.role='rd' and t.state='cancelling'
 and a.ended_at is null and o.action='agent.dispatch' and t.operation_key like 'repair:%' for update of t,a,o`, j.ID).Scan(&t)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if t.State == "cancelling" {
			return nil
		}
		t.State, t.Reason = "cancelling", "repair_stopped"
		if _, err = tx.Exec(ctx, "update agent_attempts set state='cancelling' where id=$1 and task_id=$2 and ended_at is null", t.Attempt, t.Task); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "update operation_receipts set state='reconciling',result=$2 where id=$1 and target_ref=$3 and operation_key=$4", t.ReceiptID, t, t.Task, t.Attempt)
		return err
	})
	if err == nil && t.Task == "" {
		return nil
	}
	if err != nil {
		return err
	}
	if s.Executor == nil || s.Agents.DB == nil {
		return ErrStopped
	}
	t, err = s.Agents.Recover(ctx, s.scope(), t.Task)
	if err != nil {
		return err
	}
	ev, err := s.Executor.Cancel(ctx, t.Handle())
	if err != nil || ev.Action != "cancelled" && ev.Action != "unaccepted" {
		return ErrStopped
	}
	t, err = s.Agents.Apply(ctx, s.scope(), t.Task, ev)
	if err != nil {
		return err
	}
	if t.State == "failed" && t.Reason == "unaccepted" && t.Proof != "" {
		return nil
	}
	if t.State != "cancelled" || t.Stop == "" || t.Release == "" {
		return ErrStopped
	}
	return nil
}

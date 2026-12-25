package analysis

import (
	"context"
	"errors"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/ticket"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Engine struct {
	Queue                queue.Store
	Currency             string
	Instance, RDInstance string
	Evidence             func(context.Context, pgx.Tx, Run, []string) ([]string, error)
	Scope                platform.Scope
	Agents               agent.Store
	Executor             agent.Executor
	Writer               source.Writer
	Conversation         Conversation
	Decision             Decision
	// SelectRepositories must return policy-approved read targets in this transaction.
	SelectRepositories func(context.Context, pgx.Tx, Run) ([]ID, error)
}

var _ Orchestrator = Engine{}

func id() string { return uuid.Must(uuid.NewV7()).String() }
func (e Engine) valid() bool {
	q := e.Queue
	return q.Pool != nil && q.Org == e.Scope.OrganizationID.String() && q.Workspace == e.Scope.WorkspaceID.String() && q.User == e.Scope.UserID.String() && q.TTL >= time.Millisecond
}

func (e Engine) Process(parent context.Context, j queue.Job) error {
	if !e.valid() {
		return agent.ErrDenied
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(e.Queue.TTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if e.Queue.Heartbeat(ctx, j) != nil {
					stop()
					return
				}
			}
		}
	}()
	uncertain, err := e.process(ctx, j)
	stop()
	<-done
	if err != nil {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
		defer cancel()
		return errors.Join(err, e.Queue.Fail(cleanup, j, uncertain))
	}
	return e.settle(parent, j.ID)
}

func (e Engine) process(ctx context.Context, j queue.Job) (bool, error) {
	if j.Stage == "analyze" {
		return false, e.Queue.Complete(ctx, j, func(tx pgx.Tx) error {
			r, err := e.run(ctx, tx, j)
			if err != nil {
				return err
			}
			return schedule(ctx, tx, r, "triage")
		})
	}
	if j.Stage != "triage" && j.Stage != "analysis" {
		return false, agent.ErrInvalid
	}
	if err := e.Queue.Validate(ctx, j); err != nil {
		return false, err
	}
	var req agent.Request
	var route agent.Route
	var binding source.Binding
	err := e.Queue.Within(ctx, func(tx pgx.Tx) error {
		r, err := e.run(ctx, tx, j)
		if err != nil {
			return err
		}
		var b, x string
		if err = tx.QueryRow(ctx, "select binding_id::text,external_id from tickets where id=$1", j.Ticket).Scan(&b, &x); err != nil {
			return err
		}
		binding, err = e.Queue.Access(ctx, tx, b, x, "read")
		if err != nil {
			return err
		}
		req, route, err = e.plan(ctx, tx, r, nil)
		return err
	})
	if errors.Is(err, errNoRepositories) {
		// R6 RD requires at least one repository. Retain the PM assessment.
		return false, e.Queue.Complete(ctx, j, func(tx pgx.Tx) error {
			r, err := e.run(ctx, tx, j)
			if err != nil {
				return err
			}
			if err = intent(ctx, tx, r, "repositories", ""); err != nil {
				return err
			}
			return intent(ctx, tx, r, "handoff", "")
		})
	}
	if errors.Is(err, errManual) {
		return false, e.handoff(ctx, j)
	}
	if err != nil {
		return false, err
	}
	if err = e.Queue.Validate(ctx, j); err != nil {
		return false, err
	}
	task, err := e.Agents.Dispatch(ctx, e.Scope, req, route, "")
	if err != nil {
		return true, err
	}
	for {
		task, err = e.execute(ctx, j, task)
		if err != nil || task.State != "failed" || task.Reason == "unaccepted" || !task.AllowFallback || task.Number >= int64(len(task.Route.Pin.Candidates)) {
			break
		}
		err = e.Queue.Within(ctx, func(tx pgx.Tx) error {
			r, err := e.run(ctx, tx, j)
			if err != nil {
				return err
			}
			req, route, err = e.plan(ctx, tx, r, &task)
			return err
		})
		if errors.Is(err, errManual) {
			return true, e.handoff(ctx, j)
		}
		if err != nil {
			return true, err
		}
		if err = e.Queue.Validate(ctx, j); err != nil {
			return true, err
		}
		task, err = e.Agents.Dispatch(ctx, e.Scope, req, route, task.Attempt)
		if err != nil {
			return true, err
		}
	}
	if err != nil {
		return true, err
	}
	if task.State != "completed" {
		return true, e.handoff(ctx, j)
	}
	var etag string
	if j.Stage == "triage" && binding.Kind != "builtin" {
		snap, err := e.Queue.Reader.Read(ctx, binding.Reference)
		if err != nil {
			return true, err
		}
		if snap.Version != j.Revision || snap.TicketID != binding.ExternalID || !snap.Writable() {
			return true, queue.ErrFenced
		}
		etag = snap.ETag
	}
	return true, e.Queue.Complete(ctx, j, func(tx pgx.Tx) error {
		r, err := e.run(ctx, tx, j)
		if err != nil {
			return err
		}
		// Ended attempts cannot be authorized as running. Rebuild the same plan
		// under lock and require its original receipt and grant digest.
		digest, err := e.digest(ctx, tx, task.Request, task.Route, task.Number)
		if err != nil {
			return err
		}
		if digest != task.Authorization || task.Work != j.ID || task.Version != j.Version || task.Policy != r.PolicyID || task.WorkLease != j.Token || task.WriterEpoch != j.Epoch || task.Phase != j.Stage {
			return agent.ErrDenied
		}
		var ok bool
		err = tx.QueryRow(ctx, `select true from agent_tasks t join agent_attempts a on a.task_id=t.id join operation_receipts o on o.id=a.receipt_id
 where t.id=$1 and a.id=$2 and t.work_id=$3 and t.state='completed' and a.state=t.state and o.state='recorded' and o.result=$4::jsonb for share`, task.Task, task.Attempt, j.ID, task).Scan(&ok)
		if err != nil {
			return err
		}
		return e.record(ctx, tx, r, task, etag)
	})
}

func (e Engine) run(ctx context.Context, tx pgx.Tx, j queue.Job) (Run, error) {
	r := Run{Job: j, Scope: e.Scope}
	w := ticket.Writer{TicketID: j.Ticket, InputID: j.Version, JobID: j.ID, Owner: j.Owner, Token: j.Token, Epoch: j.Epoch}
	if err := w.CheckWrite(ctx, tx); err != nil {
		return r, err
	}
	p := &r.Policy
	err := tx.QueryRow(ctx, `select f.id::text,p.id::text,'i'||v.revision,p.version::text,p.enabled,p.mode,p.max_rounds,p.questions_per_round,p.auto_score,p.max_risk,p.max_attempts,p.minutes,p.max_parallel,coalesce(p.token_budget,0),coalesce(p.cost_limit,0)::text
 from work_items j join workflow_runs f on f.id=j.run_id join ticket_versions v on v.id=f.version_id join policies p on p.id=f.policy_id
 where j.id=$1 and j.stage=$2 and v.id=$3 and v.source_revision=$4 and f.stopped_at is null for update of f`, j.ID, j.Stage, j.Version, j.Revision).Scan(&r.RunID, &r.PolicyID, &r.InputRevision, &r.PolicyRevision, &p.Enabled, &p.Mode, &p.MaxRounds, &p.QuestionsPerRound, &p.AutoScore, &p.MaxRisk, &p.MaxAttempts, &p.Minutes, &p.MaxParallel, &p.TokenBudget, &p.CostLimit)
	return r, err
}

func schedule(ctx context.Context, tx pgx.Tx, r Run, stage string) error {
	if _, err := tx.Exec(ctx, "update workflow_runs set state='running' where id=$1", r.RunID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "update tickets set phase=$2 where id=$1", r.Job.Ticket, stage); err != nil {
		return err
	}
	next, err := queue.Schedule(ctx, tx, r.Job.Version, stage, 0, 0)
	if err != nil {
		return err
	}
	var ok bool
	return tx.QueryRow(ctx, `select true from work_items where id=$1 and run_id=$2 and stage=$3 and writer_epoch=$4 and state='pending' and available_at<=clock_timestamp() and dedup_key='ticket:'||$5::text||':'||stage for update`, next, r.RunID, stage, r.Job.Epoch, r.Job.Version).Scan(&ok)
}

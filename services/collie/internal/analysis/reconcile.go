package analysis

import (
	"context"
	"errors"

	"collie/internal/agent"
	"collie/internal/queue"

	"github.com/jackc/pgx/v5"
)

// Reconcile performs bounded work. Call on startup and between claims.
func (e Engine) Reconcile(ctx context.Context) error {
	if !e.valid() {
		return agent.ErrDenied
	}
	var delivery error
	if e.Writer != nil {
		delivery = e.Queue.Deliver(ctx, e.Writer)
		if errors.Is(delivery, pgx.ErrNoRows) {
			delivery = nil
		}
	}
	return errors.Join(delivery, e.cleanup(ctx), e.recover(ctx), e.settle(ctx, ""))
}

func (e Engine) settle(ctx context.Context, job string) error {
	return e.Queue.Within(ctx, func(tx pgx.Tx) error {
		var run, ticket, phase, state, op, ref, binding, external, instance string
		err := tx.QueryRow(ctx, `select f.id::text,t.id::text,split_part(w.reason,'.',2),coalesce(o.state,''),coalesce(o.id::text,''),coalesce(o.external_ref,''),b.id::text,t.external_id,t.instance_key
 from workflow_events w join workflow_runs f on f.id=w.run_id
 join work_items j on j.run_id=f.id and j.stage=w.stage
 join tickets t on t.id=f.ticket_id join ticket_versions v on v.id=f.version_id and v.ticket_id=t.id and v.revision=t.current_revision
 join policies p on p.id=f.policy_id and p.enabled join source_bindings b on b.id=t.binding_id and b.writer_epoch=j.writer_epoch and b.enabled_at is not null
 left join operation_receipts o on o.id=w.receipt_id and o.action='postMessage' and o.target_ref=t.id::text
 where ($1::text='' or j.id::text=$1) and j.state='completed' and f.state='running' and f.stopped_at is null
 and t.control='active' and t.phase=j.stage and t.deleted_at is null and t.closed_at is null and t.status not in ('closed','cancelled')
 and w.reason in ('analysis.handoff','analysis.waiting_input','analysis.acceptance','analysis.approval')
 and (w.receipt_id is null or o.state in ('recorded','failed'))
 order by w.created_at limit 1 for update of t,f,j for share of p,b`, job).Scan(&run, &ticket, &phase, &state, &op, &ref, &binding, &external, &instance)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		b, err := e.Queue.Access(ctx, tx, binding, external, "read")
		if err != nil {
			return err
		}
		if b.Instance != instance {
			return queue.ErrFenced
		}
		if state == "failed" {
			phase = "handoff"
		}
		if phase == "waiting_input" || phase == "acceptance" {
			if e.Conversation == nil || state != "recorded" || ref == "" {
				return agent.ErrInvalid
			}
			if err = e.Conversation.RecordDelivery(ctx, tx, ticket, Delivery{OperationID: op, State: "delivered", ReceiptRef: ref}); err != nil {
				return err
			}
		}
		target := map[string]string{"handoff": "blocked", "waiting_input": "waiting_input", "acceptance": "completed", "approval": "paused"}[phase]
		if _, err = tx.Exec(ctx, "update tickets set phase=$2 where id=$1", ticket, phase); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "update workflow_runs set state=$2,stopped_at=case when $2='completed' then now() end where id=$1", run, target)
		return err
	})
}

func (e Engine) recover(ctx context.Context) error {
	j, err := e.Queue.Recovery(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.Stage != "analyze" && j.Stage != "triage" && j.Stage != "analysis" {
		return queue.ErrFenced
	}
	var task string
	err = e.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "select id::text from agent_tasks where work_id=$1 and input_version_id=$2", j.ID, j.Version).Scan(&task)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return e.Queue.Resolve(ctx, j, false)
	}
	if err != nil {
		return err
	}
	if e.Agents.DB == nil || e.Executor == nil {
		return agent.ErrDenied
	}
	t, err := e.Agents.Recover(ctx, e.Scope, task)
	if err != nil {
		return err
	}
	if t.Work != j.ID || t.Version != j.Version || t.WorkLease != j.Token || t.WriterEpoch != j.Epoch || t.Key != "analysis:"+j.ID {
		return queue.ErrFenced
	}
	// A lost lease cannot authorize a late result. Stop the original attempt
	// before retiring the work, including when lookup reports an unknown outcome.
	switch t.State {
	case "completed", "cancelled", "failed":
	case "cancelling":
		if err = e.cancel(ctx, t); err != nil {
			return err
		}
	default:
		_, lookupErr := e.Executor.Lookup(ctx, t.Handle())
		if err = e.cancel(ctx, t); err != nil {
			return errors.Join(lookupErr, err)
		}
	}
	// A completed attempt without a committed analysis is for manual review.
	// Persist this intent first so a restart after Resolve can still settle it.
	err = e.Queue.Within(ctx, func(tx pgx.Tx) error {
		r := Run{Scope: e.Scope, Job: j}
		var exists bool
		err := tx.QueryRow(ctx, `select f.id::text,exists(select from workflow_events where run_id=f.id and stage=j.stage and reason='analysis.handoff')
 from workflow_runs f join work_items j on j.run_id=f.id where j.id=$1 and j.state='reconciling' and j.lease_token=$2 and f.version_id=$3 and f.state='running' for update of f,j`, j.ID, j.Token, j.Version).Scan(&r.RunID, &exists)
		if err != nil || exists {
			return err
		}
		return intent(ctx, tx, r, "handoff", "")
	})
	if err != nil {
		return err
	}
	return e.Queue.Resolve(ctx, j, true)
}

func (e Engine) cancel(ctx context.Context, t agent.Task) error {
	var err error
	if t.State != "cancelling" {
		t, err = e.Agents.Apply(ctx, e.Scope, t.Task, event(t, "cancel"))
		if err != nil {
			return err
		}
	}
	ev, err := e.Executor.Cancel(ctx, t.Handle())
	if err != nil {
		return err
	}
	if ev.Action != "cancelled" && ev.Action != "unaccepted" {
		return agent.ErrConflict
	}
	t, err = e.Agents.Apply(ctx, e.Scope, t.Task, ev)
	if err != nil {
		return err
	}
	if t.State == "failed" && t.Reason == "unaccepted" && t.Proof != "" {
		return nil
	}
	if t.State != "cancelled" || t.Stop == "" || t.Release == "" {
		return agent.ErrConflict
	}
	return nil
}

// StopVersion fences agent_tasks immediately. Synchronize only the stop
// intent with the open attempt, so R6 can authenticate cleanup after takeover.
// No result, usage, lease or remote identifiers are accepted from the caller.
func (e Engine) cleanup(ctx context.Context) error {
	if e.Executor == nil || e.Agents.Auth == nil || e.Agents.DB == nil {
		return nil
	}
	var t agent.Task
	err := e.Queue.Within(ctx, func(tx pgx.Tx) error {
		var reason string
		err := tx.QueryRow(ctx, `select o.result,coalesce(t.reason,'superseded')
 from agent_tasks t join agent_attempts a on a.task_id=t.id join operation_receipts o on o.id=a.receipt_id
 join work_items j on j.id=t.work_id
 where t.state='cancelling' and a.ended_at is null and t.operation_key='analysis:'||j.id
 and j.stage in ('triage','analysis') and o.action='agent.dispatch'
 order by t.updated_at limit 1 for update of t,a,o skip locked`).Scan(&t, &reason)
		if err != nil {
			return err
		}
		if t.State != "cancelling" {
			t.State, t.Reason = "cancelling", reason
			if _, err = tx.Exec(ctx, "update agent_attempts set state='cancelling' where id=$1 and task_id=$2 and ended_at is null", t.Attempt, t.Task); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "update operation_receipts set state='reconciling',result=$2 where id=$1 and target_ref=$3 and operation_key=$4", t.ReceiptID, t, t.Task, t.Attempt); err != nil {
				return err
			}
		}
		grant, err := e.Agents.Auth.Authorize(ctx, tx, e.Scope, t, event(t, "recover"))
		if err != nil {
			return err
		}
		if !grant.Workspace || !grant.Recovery {
			return agent.ErrDenied
		}
		return agent.RecordStopIntent(ctx, tx, t)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return e.cancel(ctx, t)
}

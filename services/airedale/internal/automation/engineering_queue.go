package automation

import (
	"context"
	"errors"
	"time"

	"airedale/internal/engineering"
	"airedale/internal/gateway"
	"airedale/internal/intake"
	"airedale/internal/platform"
	"airedale/internal/repairobjects"
	"airedale/internal/review"
	"airedale/internal/routing"
	"github.com/jackc/pgx/v5"
)

type engineeringWorker struct{ pmWorker }

// RunEngineering reconciles persisted sends before claiming one new stage.
// Only the caller that committed the initial intent may dispatch it.
func RunEngineering(ctx context.Context, db platform.Database, scope platform.Scope) error {
	w := engineeringWorker{pmWorker{db, scope, gateway.Client{}}}
	var pending []string
	err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `SELECT a.id::text FROM task_attempts a JOIN engineering_steps e ON e.attempt_id=a.id
 WHERE a.holder_ref=$1 AND (a.phase IN ('running','stopping') OR
 (a.phase='sent_unknown' AND a.created_at<clock_timestamp()-interval '30 seconds'))
 AND (e.state='pending' OR (e.state='sandbox' AND (a.phase='stopping' OR a.lease_until<=clock_timestamp())))
 ORDER BY a.lease_until,a.id`, engineeringHolder)
		if e != nil {
			return e
		}
		pending, e = pgx.CollectRows(rows, pgx.RowTo[string])
		return e
	})
	if err != nil {
		return err
	}
	var first error
	for _, id := range pending {
		if e := w.process(ctx, id, false); e != nil && first == nil {
			first = e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	var id string
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		var e error
		id, e = w.claim(ctx, tx)
		return e
	})
	if err == nil && id != "" {
		err = w.process(ctx, id, true)
	}
	return errors.Join(first, err)
}

func (w engineeringWorker) job() engineeringJob {
	j := engineeringJob{scope: repairobjects.Scope{OrganizationID: w.scope.OrganizationID.String(), WorkspaceID: w.scope.WorkspaceID.String()}}
	j.Holder = engineeringHolder
	j.Token = 1
	return j
}

func (w engineeringWorker) claim(ctx context.Context, tx pgx.Tx) (string, error) {
	j := w.job()
	// Acquire the report first. Check the predecessor again after locking:
	// READ COMMITTED may have seen a just-completed competing claim.
	err := tx.QueryRow(ctx, `SELECT k.id,t.id`+pmSource+`
 JOIN tasks k ON k.ticket_id=t.id JOIN pm_results m ON m.task_id=k.id
 JOIN task_attempts a ON a.id=m.attempt_id AND a.phase='completed'
 WHERE m.decision='technical_analysis' AND `+intake.CurrentTask+` AND k.stage='pm' AND NOT k.write_blocked AND `+pmAllowed+`
 AND k.target='pm:'||t.control_version||':'||p.revision
 AND (k.round,k.input_revision,k.source_revision,k.binding_version)=(t.round,t.input_revision,t.source_revision,b.row_version)
 AND (SELECT count(*) FROM agent_charges WHERE state='reserved')<(p.policy->>'maxParallel')::int
 AND NOT EXISTS (SELECT FROM tasks x JOIN task_attempts y ON y.task_id=x.id
 WHERE x.work_item_id=k.work_item_id AND y.phase IN ('claimed','sent_unknown','running','stopping','committed_unacked'))
 AND NOT EXISTS (SELECT FROM engineering_steps e JOIN tasks z ON z.id=e.task_id
 LEFT JOIN repair_plans rp ON rp.id=e.plan_id WHERE e.pm_task_id=k.id AND
 (e.stage='qa' OR e.state<>'passed' OR z.write_blocked OR (e.stage='plan' AND NOT coalesce(rp.state='approved' OR
 (rp.state='pending' AND $1::text<>'' AND e.snapshot#>>'{Preauthorization,Digest}'=$1),false))))
 ORDER BY m.created_at,k.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`, review.CurrentGrant().Digest).Scan(&j.pm, &j.ticket)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	j.TaskID = j.pm
	if err = j.lock(ctx, tx); err != nil {
		return "", err
	}
	root := j.pmJob
	var n int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM engineering_steps e WHERE e.pm_task_id=$1`, j.pm).Scan(&n)
	if err != nil || n >= len(engineeringStages) {
		return "", err
	}
	// A pending claim seen after waiting for the lock belongs to another worker.
	var ready bool
	err = tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM engineering_steps e
 JOIN task_attempts a ON a.id=e.attempt_id LEFT JOIN repair_plans p ON p.id=e.plan_id
 WHERE e.pm_task_id=$1 AND (e.state<>'passed' OR a.phase<>'completed'
 OR (e.stage='plan' AND NOT coalesce(p.state='approved' OR
 (p.state='pending' AND $2::text<>'' AND e.snapshot#>>'{Preauthorization,Digest}'=$2),false))))`, j.pm, review.CurrentGrant().Digest).Scan(&ready)
	if err != nil || !ready {
		return "", err
	}
	j.stage = engineeringStages[n]
	j.TaskID = platform.NewID().String()
	j.AttemptID = platform.NewID().String()
	err = pgx.BeginFunc(ctx, tx, func(sub pgx.Tx) error {
		err := sub.QueryRow(ctx, `INSERT INTO tasks
 (organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target,
 work_item_id,visit_id,subtask_key,item_input_revision,item_control_version)
 SELECT organization_id,workspace_id,$2,ticket_id,round,input_revision,source_revision,control_version,binding_version,$3,
 'eng:'||$4::text||':'||id||':'||split_part(target,':',3),
 work_item_id,visit_id,'eng:'||$4::text,item_input_revision,item_control_version FROM tasks WHERE id=$1 AND NOT write_blocked RETURNING id`,
			j.pm, j.TaskID, roleFor(j.stage), j.stage).Scan(nil)
		if err != nil {
			return err
		}
		_, err = sub.Exec(ctx, `INSERT INTO task_attempts
 (organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$2,id,1,source_revision,control_version,binding_version,$3,clock_timestamp()+interval '120 seconds'
 FROM tasks WHERE id=$1`, j.TaskID, j.AttemptID, j.Holder)
		if err != nil {
			return err
		}
		if err = j.authorize(ctx, sub, true); err != nil {
			return err
		}
		if _, err = engineering.Encode(j.Input); err != nil {
			return ErrFenced
		}
		var plan any
		if n >= 2 {
			plan = j.Plan.ID
		}
		_, err = sub.Exec(ctx, `INSERT INTO engineering_steps
 (organization_id,workspace_id,ticket_id,pm_task_id,task_id,attempt_id,stage,snapshot,plan_id)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, j.scope.OrganizationID, j.scope.WorkspaceID, j.ticket, j.pm, j.TaskID, j.AttemptID, j.stage, j.engineeringSnapshot, plan)
		if err != nil {
			return err
		}
		if j.stage == "repair" && j.Preauthorization != nil {
			if _, err = sub.Exec(ctx, `UPDATE tickets SET progress='analysis' WHERE id=$1 AND progress='waiting_review'`, j.ticket); err != nil {
				return err
			}
		}
		return checked(sub.QueryRow(ctx, `UPDATE task_attempts SET phase='sent_unknown'
 WHERE id=$1 AND phase='claimed' AND lease_until>clock_timestamp() RETURNING id`, j.AttemptID).Scan(nil))
	})
	if deniedEngineering(err) {
		return "", root.manual(ctx, tx)
	}
	return j.AttemptID, err
}

// A sandbox intent is exclusive. A process lost after committing it cannot
// prove reclamation. Quarantine instead of dispatching another execution.
func (w engineeringWorker) locked(ctx context.Context, id string, fn func(pgx.Tx, *engineeringJob) error) error {
	return platform.WithScope(ctx, w.db, w.scope, func(tx pgx.Tx) error {
		j := w.job()
		j.AttemptID = id
		err := tx.QueryRow(ctx, `SELECT ticket_id,pm_task_id,task_id,stage FROM engineering_steps WHERE attempt_id=$1`, id).Scan(&j.ticket, &j.pm, &j.TaskID, &j.stage)
		if err != nil {
			return err
		}
		for _, q := range []string{"SELECT id FROM reports WHERE id=$1 FOR UPDATE", "SELECT id FROM tickets WHERE id=$1 FOR UPDATE"} {
			if err = tx.QueryRow(ctx, q, j.ticket).Scan(nil); err != nil {
				return err
			}
		}
		if err = tx.QueryRow(ctx, intake.LockItem, j.TaskID).Scan(nil); err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "SELECT id FROM tasks WHERE id=$1 FOR UPDATE", j.TaskID).Scan(nil); err != nil {
			return err
		}
		var expired bool
		err = tx.QueryRow(ctx, `SELECT e.snapshot,e.state,e.output,a.phase,a.lease_until<=clock_timestamp(),
 coalesce(a.execution_ref,(SELECT external_ref FROM operation_receipts WHERE actor_ref='worker'
 AND action='pm_lookup' AND target_ref=a.id::text AND operation_key='remote'),'')
 FROM engineering_steps e JOIN task_attempts a ON a.id=e.attempt_id
 WHERE a.id=$1 AND a.holder_ref=$2 AND a.task_id=$3 AND a.lease_token=1
 AND a.phase IN ('sent_unknown','running','stopping') FOR UPDATE OF a,e`, id, j.Holder, j.TaskID).Scan(&j.engineeringSnapshot, &j.state, &j.output, &j.phase, &expired, &j.execution)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if j.phase != "stopping" {
			if expired {
				err = ErrFenced
			} else {
				err = j.authorize(ctx, tx, false)
			}
			if deniedEngineering(err) {
				err = j.stop(ctx, tx)
			}
			if err != nil {
				return err
			}
		}
		return fn(tx, &j)
	})
}

func (w engineeringWorker) process(ctx context.Context, id string, send bool) error {
	var req gateway.Request
	var call func(context.Context, gateway.Request) (gateway.Receipt, error)
	err := w.locked(ctx, id, func(tx pgx.Tx, j *engineeringJob) error {
		if j.state != "pending" {
			return nil
		}
		s := j.route
		var e error
		if j.phase == "stopping" {
			s, e = routing.Lookup(ctx, tx, id)
			if errors.Is(e, routing.ErrUnavailable) {
				return nil
			}
			call = w.client.Cancel
		} else {
			req.Input, e = engineering.Encode(j.Input)
			call = w.client.Reconcile
			if send && j.phase == "sent_unknown" {
				call = w.client.Dispatch
			}
		}
		req.Connection, req.DefinitionID, req.Alias, req.MaxTokens = s.Connection, s.DefinitionID, s.Alias, s.MaxTokens
		req.Role, req.AttemptID, req.ExecutionRef = roleFor(j.stage), id, j.execution
		return e
	})
	if err != nil || call == nil {
		return err
	}
	remote, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result, err := call(remote, req)
	if err != nil && result.Status != "unsent" {
		result.Status = "unknown"
	}
	var run *engineeringJob
	err = w.locked(ctx, id, func(tx pgx.Tx, j *engineeringJob) error {
		if j.state != "pending" {
			return nil
		}
		if result.Status != "completed" || j.phase == "stopping" {
			if result.Status == "draft" && j.phase != "stopping" {
				return j.stop(ctx, tx)
			}
			// The shared observer handles transport states only, never PM adoption.
			if result.Status == "completed" {
				return nil
			}
			if e := j.observe(ctx, tx, w.scope, j.route, result); e != nil {
				return e
			}
			if result.Status == "unsent" && j.phase == "sent_unknown" {
				if err := j.manual(ctx, tx); err != nil {
					return err
				}
			}
			if result.Status == "unsent" || result.Status == "failed" || result.Status == "cancelled" {
				// Terminal bookkeeping requires a verified non-delivery or release.
				_, err := tx.Exec(ctx, `UPDATE engineering_steps e SET state='failed' FROM task_attempts a
 WHERE e.attempt_id=a.id AND a.id=$1 AND a.phase IN ('not_sent','released') AND e.state='pending'`, id)
				return err
			}
			return nil
		}
		if e := j.accept(ctx, tx, result); e != nil {
			return e
		}
		if j.state == "sandbox" {
			run = j
		}
		return nil
	})
	if err == nil && run != nil {
		return w.execute(ctx, run)
	}
	return err
}

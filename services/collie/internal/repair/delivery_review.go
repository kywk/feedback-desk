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

// ReviewRefs preserves approved order and sends shared objects only once.
func ReviewRefs(items []Passed) (diffs, reports []string) {
	for _, p := range items {
		if !slices.Contains(diffs, p.DiffID) {
			diffs = append(diffs, p.DiffID)
		}
		if !slices.Contains(reports, p.ReportID) {
			reports = append(reports, p.ReportID)
		}
	}
	return diffs, reports
}

func (r *deliveryRun) review(ctx context.Context) error {
	j, x := r.job, r.items[0]
	var req agent.Request
	var task agent.Task
	diffs, reports := ReviewRefs(r.items)
	seal := fingerprint([]any{r.items, r.instances, r.waiver, r.Queue.User})
	err := r.guardReview(ctx, false, func(tx pgx.Tx) error {
		if r.waiver != "" {
			var ok bool
			if err := tx.QueryRow(ctx, `select not exists(select from agent_tasks where work_id=$1) and
 not exists(select from workflow_events where run_id=$2 and reason like 'review.waived/%' and reason<>$3)`, j.ID, r.key.Run, "review.waived/"+r.waiver+"/"+seal).Scan(&ok); err != nil || !ok {
				return errors.Join(err, ErrStopped)
			}
			reason := "review.waived/" + r.waiver + "/" + seal
			if err := tx.QueryRow(ctx, "select exists(select from workflow_events where run_id=$1 and reason=$2)", r.key.Run, reason).Scan(&ok); err != nil || ok {
				return err
			}
			return event(ctx, tx, r.key.Run, "review", reason)
		}
		auth, ok := r.Agents.Auth.(planner)
		if !ok || r.Reviewer == nil || r.Agents.DB == nil || r.Executor == nil {
			return ErrStopped
		}
		err := tx.QueryRow(ctx, `select o.result from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts o on o.id=a.receipt_id where t.work_id=$1 and t.role='reviewer' and t.state='completed'
 and a.state='completed' and o.state='recorded' and o.action='agent.dispatch'`, j.ID).Scan(&task)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		rd := r.route
		req = agent.Request{Task: id(), Key: "review:" + seal, Work: j.ID, Version: j.Version, WorkLease: j.Token, WriterEpoch: j.Epoch, Policy: x.PolicyID, Phase: "review", Required: []string{"text"}, Currency: rd.Currency, MaxTokens: rd.Tokens, MaxCost: rd.Cost, Deadline: rd.Deadline.UTC().Truncate(time.Microsecond)}
		var policy, input string
		err = tx.QueryRow(ctx, `select p.version::text,v.revision::text from policies p,ticket_versions v where p.id=$1 and v.id=$2
 and not exists(select from workflow_events where run_id=$3 and reason like 'review.waived/%')`, x.PolicyID, j.Version, r.key.Run).Scan(&policy, &input)
		if err != nil {
			return err
		}
		if req.MaxCost <= 0 || req.MaxTokens <= 0 || !time.Now().Before(req.Deadline) {
			return ErrStopped
		}
		req.Input, err = json.Marshal(map[string]any{"schema_version": "1.0", "role": "reviewer", "ticket_ref": j.Ticket, "task_ref": req.Task, "attempt_ref": id(), "policy_revision": policy, "input_revision": input, "instruction_revision": rd.InstructionRevision, "summary": rd.Summary, "evidence_refs": []string{}, "requirement_ref": j.Version, "diff_refs": diffs, "verification_refs": reports})
		if err != nil {
			return err
		}
		req.Authorization, err = auth.Plan(ctx, tx, r.scope(), req, rd.Route, 1)
		return err
	})
	if err != nil || r.waiver != "" {
		return err
	}
	if task.Task == "" {
		task, err = r.runReviewer(ctx, req)
		if err != nil {
			return err
		}
	}
	var result struct {
		Verdict  string
		Findings []string
		Diffs    []string `json:"diff_refs"`
	}
	if task.State != "completed" || task.Proof == "" || task.Context == "" || task.Key != "review:"+seal || task.Work != j.ID || task.WorkLease != j.Token || task.WriterEpoch != j.Epoch || task.Route.Definition != r.route.Route.Definition || json.Unmarshal(task.Result, &result) != nil || !slices.Equal(result.Diffs, diffs) {
		return ErrStopped
	}
	err = r.guardReview(ctx, false, func(tx pgx.Tx) error {
		for _, p := range r.items {
			var ok bool
			err := tx.QueryRow(ctx, `select true from agent_tasks t join agent_attempts a on a.task_id=t.id join operation_receipts o on o.id=a.receipt_id
 join agent_tasks rd on rd.id=$5 join agent_attempts b on b.task_id=rd.id
 where t.id=$1 and t.work_id=$2 and a.id=$3 and o.id=$4 and t.role='reviewer' and t.state='completed'
 and t.cancelled_at is null and a.state='completed' and o.state='recorded' and o.action='agent.dispatch'
 and a.lease_token=$7 and t.operation_key=$8 and t.input=$9 and a.output=$10
 and t.policy_id=$11 and t.input_version_id=$12 and a.definition_id=$13
 and a.context_ref=$6 and b.context_ref<>a.context_ref and a.definition_id<>b.definition_id
 and (a.instance_id is null or a.instance_id is distinct from b.instance_id)
 and rd.role='rd' and rd.state='completed' and b.state='completed' for share of t,a,o,rd,b`, task.Task, j.ID, task.Attempt, task.ReceiptID, p.TaskID, task.Context, j.Token, task.Key, task.Input, task.Result, x.PolicyID, j.Version, task.Route.Definition).Scan(&ok)
			if err != nil {
				return err
			}
			v := Review{p.RepairID, p.Output.AttemptID, task.Task, p.Output.DiffDigest, p.Output.ReportDigest, result.Verdict, result.Findings}
			if err = r.Reviewer.Verify(ctx, tx, r.scope(), p.Execution, p.Output, v); err != nil {
				return err
			}
		}
		// R6 permits one task per review job. V1 reviews is unique by task.
		// Anchor the group verdict on the first repair and bind each member by event.
		var prior bool
		if err := tx.QueryRow(ctx, "select exists(select from reviews where task_id=$1)", task.Task).Scan(&prior); err != nil {
			return err
		}
		if prior {
			var ok bool
			if err := tx.QueryRow(ctx, `select true from reviews where task_id=$1 and repair_id=$2 and diff_digest=$3 and verdict=$4 and findings=$5`, task.Task, x.RepairID, x.Output.DiffDigest, result.Verdict, result.Findings).Scan(&ok); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `insert into reviews(id,organization_id,workspace_id,repair_id,task_id,diff_digest,verdict,findings)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$4,$5,$6)`, id(), x.RepairID, task.Task, x.Output.DiffDigest, result.Verdict, result.Findings); err != nil {
			return err
		}
		for _, p := range r.items {
			b, _ := json.Marshal(Review{p.RepairID, p.Output.AttemptID, task.Task, p.Output.DiffDigest, p.Output.ReportDigest, result.Verdict, result.Findings})
			if prior {
				var ok bool
				if err := tx.QueryRow(ctx, "select count(*)=1 from workflow_events where run_id=$1 and stage='review' and reason=$2 and receipt_id=$3", r.key.Run, string(b), task.ReceiptID).Scan(&ok); err != nil || !ok {
					return errors.Join(err, ErrStopped)
				}
				continue
			}
			if _, err := tx.Exec(ctx, `insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id)
 select $1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,coalesce(max(sequence),0)+1,
 'review',scope_id('app.user_id')::text,$3,$4 from workflow_events where run_id=$2`, id(), r.key.Run, string(b), task.ReceiptID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if result.Verdict != "pass" || len(result.Findings) > 0 {
		return ErrStopped
	}
	return nil
}

func (r *deliveryRun) runReviewer(ctx context.Context, req agent.Request) (agent.Task, error) {
	t, err := r.Agents.Dispatch(ctx, r.scope(), req, r.route.Route, "")
	if err != nil {
		return t, err
	}
	c, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	if len(t.Route.Commands)+len(t.Route.Tools)+len(t.Route.Knowledge) != 0 {
		return t, ErrStopped
	}
	external := t.Route.Claim()
	for first := true; ; first = false {
		if err = r.guardReview(c, false, nil); err != nil {
			return t, err
		}
		if external {
			t, err = r.Agents.Recover(c, r.scope(), req.Task)
		} else {
			var ev agent.Event
			if first {
				ev, err = r.Executor.Send(c, t.Assignment())
			} else {
				ev, err = r.Executor.Lookup(c, t.Handle())
			}
			if err != nil {
				return t, err
			}
			if err = r.guardReview(c, false, nil); err != nil {
				return t, err
			}
			t, err = r.Agents.Apply(c, r.scope(), req.Task, ev)
		}
		if err != nil || t.State == "completed" {
			return t, err
		}
		if t.State != "running" && t.State != "dispatched" && t.State != "reconciling" {
			return t, ErrStopped
		}
		if !external && t.State != "reconciling" {
			t, err = r.Agents.Apply(c, r.scope(), req.Task, agent.Event{Action: "unknown", Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease})
			if err != nil || t.State != "reconciling" {
				return t, errors.Join(err, ErrStopped)
			}
		}
		select {
		case <-c.Done():
			return t, c.Err()
		case <-time.After(time.Second):
		}
	}
}

// CleanupReview only cancels a reviewer already fenced by StopVersion.
func (d Delivery) CleanupReview(ctx context.Context, j queue.Job) error {
	if j.Stage != "review" || j.ID == "" {
		return ErrStopped
	}
	var t agent.Task
	err := d.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select o.result from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts o on o.id=a.receipt_id where t.work_id=$1 and t.input_version_id=$2
 and t.role='reviewer' and t.state='cancelling' and a.ended_at is null and o.action='agent.dispatch'`, j.ID, j.Version).Scan(&t)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if d.Executor == nil || d.Agents.DB == nil || d.Agents.Auth == nil || t.Work != j.ID || t.WorkLease != j.Token {
		return ErrStopped
	}
	t, err = d.Agents.Apply(ctx, d.scope(), t.Task, agent.Event{Action: "cancel", Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease})
	if err != nil || t.State != "cancelling" {
		return errors.Join(err, ErrStopped)
	}
	ev, err := d.Executor.Cancel(ctx, t.Handle())
	if err != nil || ev.Action != "cancelled" && ev.Action != "unaccepted" {
		return errors.Join(err, ErrStopped)
	}
	t, err = d.Agents.Apply(ctx, d.scope(), t.Task, ev)
	if err == nil && t.State == "failed" && t.Reason == "unaccepted" && t.Proof != "" {
		return nil
	}
	if err != nil || t.State != "cancelled" || t.Stop == "" || t.Release == "" {
		return errors.Join(err, ErrStopped)
	}
	return nil
}

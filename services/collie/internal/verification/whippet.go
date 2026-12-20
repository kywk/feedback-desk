package verification

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// QAKey is the R6 task operation key. Assess must recover this task on retry.
func QAKey(runs []Run) string { return "verification.qa/" + digest(runs) }

func checkQA(ctx context.Context, tx pgx.Tx, a snapshot, r round) error {
	refs, _ := r.refs()
	if r.QAIntent != QAKey(r.Runs) || len(r.Runs) != len(a.Published) || !same(refs, r.RunRefs) {
		return ErrBlocked
	}
	for i, x := range r.Runs {
		p := a.Published[i]
		if x.TestRef != p.TestRef || x.TestVersion != p.TestVersion || x.GrantID != a.Grant || x.ProjectRef != a.Project || x.TestPlanRef != a.Plan || x.DeploymentDigest != r.DeploymentDigest || x.AttemptRef == "" || !unique(x.ArtifactRefs) || !validResult(x.State) {
			return ErrBlocked
		}
		if r.State == "passed" && x.State != "passed" {
			return ErrBlocked
		}
		var ok bool
		if err := tx.QueryRow(ctx, `select true from outbox_events where event_key=$1 and topic='verification.whippet' and payload=$2 and delivered_at is not null`, x.OperationID, x.Test).Scan(&ok); err != nil {
			return err
		}
	}
	var task agent.Task
	err := tx.QueryRow(ctx, `select o.result from agent_tasks t join agent_attempts b on b.task_id=t.id
 join operation_receipts o on o.id=b.receipt_id join work_items w on w.id=t.work_id
 where t.id=$1 and o.id=$2 and t.input_version_id=$3 and t.policy_id=$4 and w.run_id=$5 and t.operation_key=$6
 and t.role='qa' and t.state='completed' and t.cancelled_at is null and b.state='completed'
 and b.number=(select max(number) from agent_attempts where task_id=t.id)
 and o.action='agent.dispatch' and o.actor_ref='agent' and o.operation_key=b.id::text and o.target_ref=t.id::text
 and o.state='recorded' and o.checked_at is not null and o.result->'Result'=b.output
 and w.stage='verification' and w.state in ('leased','completed') and o.result->>'Work'=w.id::text
 and b.output->>'schema_version'='1.0' and b.output->>'task_ref'=t.id::text and b.output->>'attempt_ref'=b.id::text
 and b.output->>'summary' ~ '\S' and b.output->>'input_revision' ~ '\S' and b.output->>'policy_revision' ~ '\S'
 and b.output->>'instruction_revision' ~ '\S' and jsonb_typeof(b.output->'gaps')='array'
 and o.result->>'Attempt'=b.id::text and o.result->'Input'=t.input for share of t,b,o,w`, r.TaskID, r.ReceiptID, a.VersionID, a.Policy, a.RunID, QAKey(r.Runs)).Scan(&task)
	if err != nil {
		return err
	}
	var out struct {
		Role, Outcome  string
		Coverage, Gaps []string
		Refs           []string `json:"run_refs"`
		Proofs         []string `json:"evidence_refs"`
	}
	if task.Key != r.QAIntent || task.Version != a.VersionID || task.Policy != a.Policy || task.Task != r.TaskID || task.ReceiptID != r.ReceiptID || task.State != "completed" || task.Proof == "" || json.Unmarshal(task.Result, &out) != nil || out.Role != "qa" || out.Outcome != r.Result || !same(out.Refs, refs) || !slices.Contains(out.Proofs, r.ProofID) || !slices.Equal(out.Gaps, r.Gaps) || !slices.Equal(out.Coverage, r.Coverage) {
		return ErrBlocked
	}
	if r.State == "passed" && (len(r.Gaps) != 0 || !same(r.Coverage, a.Conditions) || r.Result != "passed") {
		return ErrBlocked
	}
	return nil
}

func save(ctx context.Context, tx pgx.Tx, r round, state string) error {
	_, err := tx.Exec(ctx, `update operation_receipts set state=$2,result=$3,checked_at=clock_timestamp() where id=$1`, r.ID, state, r)
	if err != nil {
		return err
	}
	return event(ctx, tx, r)
}

// Resume never replays a claimed Start, even after a crash before receiving its Run.
func (e *Engine) Resume(ctx context.Context, s platform.Scope, u Subject, key string) (Receipt, error) {
	v := Receipt{key, u.TicketID, "reconciling"}
	var a snapshot
	var r round
	if e.Whippet == nil || e.QA == nil {
		return v, ErrBlocked
	}
	err := platform.WithScope(ctx, e.DB, s, func(tx pgx.Tx) error {
		var err error
		a, err = e.load(ctx, tx, s, Command{TicketID: u.TicketID, PlanID: u.PlanID, EnvironmentID: u.EnvironmentID})
		if err != nil {
			return err
		}
		r, v.State, err = latest(ctx, tx, a)
		if err != nil {
			return err
		}
		if a.Phase != "verification" || r.ID != key || r.Actor != s.UserID.String() || r.Mode != "whippet" || r.Subject != u || a.seal() != r.Seal {
			return ErrStale
		}
		return nil
	})
	if err != nil || v.State == "recorded" {
		return v, err
	}
	// Each remote step is fenced by the current round and another deployment observation.
	step := func(fn func(pgx.Tx, []Deployment, []string) error) error {
		ds, err := e.observe(ctx, s, a)
		if err != nil {
			return err
		}
		return e.guard(ctx, s, a, func(tx pgx.Tx) error {
			current, state, err := latest(ctx, tx, a)
			if err != nil {
				return err
			}
			if current.ID != key || current.Generation != r.Generation || current.State != "verifying" || state == "recorded" {
				return ErrStale
			}
			d, ids, err := e.deploy(ctx, tx, s, a, ds, false)
			if err != nil {
				return err
			}
			if d != r.DeploymentDigest {
				return ErrStale
			}
			r.Generation++
			return fn(tx, ds, ids)
		})
	}
	recovering := r.QAIntent != ""
	if !recovering {
		for i, x := range r.Runs {
			var start bool
			err = step(func(tx pgx.Tx, _ []Deployment, _ []string) error {
				var attempts int
				err := tx.QueryRow(ctx, `select attempts from outbox_events where event_key=$1 and topic='verification.whippet' and payload=$2 for update`, x.OperationID, x.Test).Scan(&attempts)
				if err != nil {
					return err
				}
				start = attempts == 0
				if start {
					_, err = tx.Exec(ctx, "update outbox_events set attempts=1 where event_key=$1", x.OperationID)
				}
				if err != nil {
					return err
				}
				return save(ctx, tx, r, "reconciling")
			})
			if err != nil {
				return v, err
			}
			v.State = "reconciling"
			call := e.Whippet.Lookup
			if start {
				call = e.Whippet.Start
			}
			found, err := call(ctx, s, u, x.Test)
			if err != nil || found.Test != x.Test || found.RunRef == "" || x.RunRef != "" && found.RunRef != x.RunRef {
				return v, nil
			}
			r.Runs[i] = found
			err = step(func(tx pgx.Tx, _ []Deployment, _ []string) error {
				if _, err := tx.Exec(ctx, "update outbox_events set delivered_at=clock_timestamp() where event_key=$1", x.OperationID); err != nil {
					return err
				}
				return save(ctx, tx, r, "reconciling")
			})
			if err != nil {
				return v, err
			}
			run, err := e.Whippet.Read(ctx, s, u, found)
			if err != nil || run.Test != x.Test || run.RunRef != found.RunRef || run.AttemptRef == "" || found.AttemptRef != "" && run.AttemptRef != found.AttemptRef {
				return v, nil
			}
			r.Runs[i] = run
			switch run.State {
			case "running", "pending", "cancelling":
				return v, nil
			case "cancelled", "error", "inconclusive":
				return e.inconclusive(ctx, v, r, step)
			case "passed", "failed":
				if !unique(run.ArtifactRefs) {
					return e.inconclusive(ctx, v, r, step)
				}
			default:
				return v, nil
			}
		}
	}
	refs, _ := r.refs()
	if !unique(refs) {
		return v, ErrBlocked
	}
	if err = step(func(tx pgx.Tx, ds []Deployment, _ []string) error {
		if err := e.Validate(ctx, tx, s, u, ds, r.Runs, Attestation{}); err != nil {
			return err
		}
		r.QAIntent = QAKey(r.Runs)
		return save(ctx, tx, r, "reconciling")
	}); err != nil {
		return v, err
	}
	var qa Assessment
	if recovering {
		if e.RecoverQA == nil {
			return v, nil
		}
		qa, err = e.RecoverQA(ctx, s, u, r.QAIntent)
	} else {
		qa, err = e.QA.Assess(ctx, s, u, r.Runs)
	}
	if err != nil {
		return v, nil
	}
	r.ExecutedAt = time.Now().UTC()
	r.Assessment = qa
	r.State = qa.Result
	if r.State != "failed" && (!validResult(r.State) || len(qa.Gaps) > 0 || !same(qa.Coverage, a.Conditions)) {
		r.State = "inconclusive"
	}
	for _, x := range r.Runs {
		if x.State == "failed" {
			r.State = "failed"
		}
	}
	err = step(func(tx pgx.Tx, ds []Deployment, ids []string) error {
		if qa.ProofID == "" || qa.TaskID == "" || qa.ReceiptID == "" || !same(qa.RunRefs, refs) {
			r.State = "inconclusive"
			return save(ctx, tx, r, "recorded")
		}
		if err := checkQA(ctx, tx, a, r); err != nil {
			if errors.Is(err, ErrBlocked) || errors.Is(err, pgx.ErrNoRows) {
				r.State = "inconclusive"
				return save(ctx, tx, r, "recorded")
			}
			return err
		}
		if err := e.persist(ctx, tx, s, a, r, ds, ids); err != nil {
			return err
		}
		if r.State == "failed" {
			if _, err := tx.Exec(ctx, "update tickets set phase='analysis' where id=$1", u.TicketID); err != nil {
				return err
			}
		}
		return save(ctx, tx, r, "recorded")
	})
	if err == nil {
		v.State = "recorded"
	}
	return v, err
}
func (e *Engine) inconclusive(ctx context.Context, v Receipt, r round, step func(func(pgx.Tx, []Deployment, []string) error) error) (Receipt, error) {
	r.State = "inconclusive"
	err := step(func(tx pgx.Tx, _ []Deployment, _ []string) error { return save(ctx, tx, r, "recorded") })
	if err == nil {
		v.State = "recorded"
	}
	return v, err
}

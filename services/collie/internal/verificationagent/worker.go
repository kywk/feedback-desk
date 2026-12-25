// Package verificationagent dispatches one R6 QA task per leased verification job.
package verificationagent

import (
	"collie-contracts/routing"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"collie/internal/queue"
	v "collie/internal/verification"
	proof "collie/internal/verificationproof"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrPending = errors.New("QA awaiting reconciliation")

type Binder func(context.Context, platform.Scope, agent.Task, bool) (agent.Executor, error)
type Worker struct {
	Bind               Binder
	AllowFallback      bool
	Job                queue.Job
	Proofs             proof.Store
	Authority          *authority.Authority
	Executor           agent.Executor
	Route              agent.Route
	Deadline           time.Time
	Currency           string
	MaxTokens, MaxCost int64
}

var _ v.QA = Worker{}
var pin = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func distinct(values []string) bool {
	seen := map[string]bool{}
	for _, s := range values {
		if strings.TrimSpace(s) == "" || seen[s] {
			return false
		}
		seen[s] = true
	}
	return len(values) > 0
}

func input(q v.Subject, runs []v.Run, criteria []string, task, revision, policy, instruction string) (json.RawMessage, error) {
	var refs, tests, ops []string
	for _, r := range runs {
		if !distinct(r.ArtifactRefs) || r.State != "passed" && r.State != "failed" || !pin.MatchString(r.DeploymentDigest) || r.DeploymentDigest != runs[0].DeploymentDigest ||
			r.GrantID != runs[0].GrantID || r.ProjectRef != runs[0].ProjectRef || r.TestPlanRef != runs[0].TestPlanRef {
			return nil, proof.ErrBlocked
		}
		for _, s := range []string{r.GrantID, r.ProjectRef, r.TestPlanRef, r.TestVersion, r.AttemptRef} {
			if strings.TrimSpace(s) == "" {
				return nil, proof.ErrBlocked
			}
		}
		refs = append(refs, r.RunRef)
		tests = append(tests, r.TestRef)
		ops = append(ops, r.OperationID)
	}
	if !distinct(refs) || !distinct(tests) || !distinct(ops) || !distinct(criteria) {
		return nil, proof.ErrBlocked
	}
	attempt, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(map[string]any{
		"schema_version": "1.0", "role": "qa", "task_ref": task, "attempt_ref": attempt.String(),
		"ticket_ref": q.TicketID, "input_revision": revision, "policy_revision": policy, "instruction_revision": instruction,
		"summary": "依部署版本與逐項實測結果核對驗收條件。", "evidence_refs": []string{},
		"acceptance_criteria": criteria, "deployment_ref": runs[0].DeploymentDigest, "run_refs": refs,
	})
	if err != nil {
		return nil, err
	}
	return v.QAInput(raw)
}

// prepare only plans a dispatch when the original key is absent. A concurrent
// winner is protected by R6's work lock and unique operation key.
func (w Worker) prepare(ctx context.Context, s platform.Scope, q v.Subject, runs []v.Run) (string, agent.Request, error) {
	j := w.Job
	var id string
	r := agent.Request{AllowFallback: w.AllowFallback, Work: j.ID, WorkLease: j.Token, WriterEpoch: j.Epoch, Phase: j.Stage, Version: j.Version, Key: v.QAKey(q, runs),
		Deadline: w.Deadline.UTC().Truncate(time.Microsecond), Required: []string{"text"}, Currency: w.Currency, MaxTokens: w.MaxTokens, MaxCost: w.MaxCost}
	if w.Authority == nil || w.Proofs.DB == nil || j.Stage != "verification" || j.ID == "" || j.Ticket != q.TicketID || j.Version != q.VersionID || j.Revision != q.SourceRevision || len(runs) == 0 {
		return "", r, agent.ErrDenied
	}
	err := platform.WithScope(ctx, w.Proofs.DB, s, func(tx pgx.Tx) error {
		if w.Proofs.Check == nil || w.Proofs.ProofTTL <= 0 {
			return agent.ErrDenied
		}
		criteria, err := w.Proofs.Check(ctx, tx, s, q, proof.Access{Runs: runs})
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `select id::text from agent_tasks where operation_key=$1 and role='qa'`, r.Key).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		route, ok := routing.Resolve(w.Route.Source, w.Route.Protocol)
		if !ok || (route.Executor == routing.Claim) != (w.Route.Instance != "") || w.Bind == nil && w.Executor == nil && route.Executor != routing.Claim || r.MaxTokens < 0 || r.MaxCost < 0 {
			return agent.ErrDenied
		}
		var revision, policy, instruction string
		err = tx.QueryRow(ctx, `select p.id::text,p.version::text,v.revision::text,i.version::text
 from work_items j join workflow_runs f on f.id=j.run_id
 join policies p on p.id=f.policy_id and p.enabled
 join ticket_versions v on v.id=f.version_id and v.ticket_id=f.ticket_id
 join agent_definitions d on d.id=$1 and d.role='qa'
 join instructions i on i.id=d.instruction_id and i.role='qa'
 where j.id=$2 and f.id=$3 and f.ticket_id=$4 and v.id=$5 and v.source_revision=$6
 and j.lease_owner=$7 and j.lease_token=$8 and j.writer_epoch=$9 and j.stage='verification'
 and j.state='leased' and j.lease_until>clock_timestamp() for share of j,f,p`,
			w.Route.Definition, j.ID, q.RunID, q.TicketID, q.VersionID, q.SourceRevision, j.Owner, j.Token, j.Epoch).Scan(&r.Policy, &policy, &revision, &instruction)
		if err != nil {
			return err
		}
		task, err := uuid.NewV7()
		if err != nil {
			return err
		}
		r.Task = task.String()
		r.Input, err = input(q, runs, criteria, r.Task, revision, policy, instruction)
		if err != nil {
			return err
		}
		r.Authorization, err = w.Authority.Plan(ctx, tx, s, r, w.Route, 1)
		return err
	})
	return id, r, err
}

func (w Worker) store() agent.Store { return agent.Store{DB: w.Proofs.DB, Auth: w.Authority} }

func (w Worker) Assess(ctx context.Context, s platform.Scope, q v.Subject, runs []v.Run) (v.Assessment, error) {
	id, r, err := w.prepare(ctx, s, q, runs)
	if err != nil {
		return v.Assessment{}, err
	}
	store := w.store()
	var t agent.Task
	fresh := id == ""
	if fresh {
		t, err = store.Dispatch(ctx, s, r, w.Route, "")
	} else {
		t, err = store.Recover(ctx, s, id)
	}
	if err != nil {
		return v.Assessment{}, err
	}
	if t.Key != r.Key || t.Work != r.Work || t.WorkLease != r.WorkLease || t.WriterEpoch != r.WriterEpoch || t.Version != r.Version || t.Phase != r.Phase {
		return v.Assessment{}, agent.ErrConflict
	}
	if fresh && !ClaimRoute(t.Route) {
		// Revalidate after the dispatch transaction and before projecting any input.
		err = platform.WithScope(ctx, w.Proofs.DB, s, func(tx pgx.Tx) error {
			if _, err := w.Proofs.Check(ctx, tx, s, q, proof.Access{Runs: runs}); err != nil {
				return err
			}
			g, err := w.Authority.Authorize(ctx, tx, s, t, event(t, "heartbeat"))
			if err != nil {
				return err
			}
			if g.Digest != t.Authorization || !time.Now().Before(t.Until) {
				return agent.ErrDenied
			}
			return nil
		})
		if err != nil {
			return v.Assessment{}, err
		}
	}
	t, err = w.advance(ctx, s, store, t, fresh)
	if err != nil {
		return v.Assessment{}, err
	}
	a, err := w.Proofs.Assess(ctx, s, q, runs)
	if err != nil {
		return v.Assessment{}, err
	}
	if a.TaskID != t.Task || a.ReceiptID != t.ReceiptID {
		return v.Assessment{}, proof.ErrBlocked
	}
	return a, nil
}

type applier interface {
	Apply(context.Context, platform.Scope, string, agent.Event) (agent.Task, error)
}

func event(t agent.Task, action string) agent.Event {
	return agent.Event{Action: action, Attempt: t.Attempt, Instance: t.Route.Instance, Lease: t.Lease}
}

func advance(ctx context.Context, s platform.Scope, store applier, exec agent.Executor, t agent.Task, fresh bool) (agent.Task, error) {
	return (Worker{Executor: exec}).advance(ctx, s, store, t, fresh)
}

// Reconcile has no send permit. The service scope must be explicitly approved
// for the original job, version and signed assignment.
func (w Worker) Reconcile(ctx context.Context, s platform.Scope, t agent.Task) (agent.Task, error) {
	if w.Bind == nil || t.Work != w.Job.ID || t.Version != w.Job.Version || t.Route.Definition != w.Route.Definition || t.Route.Source != w.Route.Source || t.Route.Protocol != w.Route.Protocol || t.Route.Claim() {
		return t, agent.ErrDenied
	}
	return w.advance(ctx, s, w.store(), t, false)
}
func (w Worker) advance(ctx context.Context, s platform.Scope, store applier, t agent.Task, fresh bool) (agent.Task, error) {
	exec := w.Executor
	switch t.State {
	case "completed":
		return t, nil
	case "running", "dispatched", "reconciling":
	default:
		return t, proof.ErrBlocked
	}
	route, ok := routing.Resolve(t.Route.Source, t.Route.Protocol)
	if !ok || (route.Executor == routing.Claim) != (t.Route.Instance != "") {
		return t, agent.ErrDenied
	}
	if route.Executor == routing.Claim {
		return t, ErrPending
	}
	if exec == nil && w.Bind == nil {
		return t, agent.ErrDenied
	}
	ctx, cancel := context.WithDeadline(ctx, t.Deadline)
	defer cancel()
	var e agent.Event
	var err error
	if fresh {
		if t.State != "dispatched" {
			return t, agent.ErrConflict
		}
		if w.Bind != nil {
			exec, err = w.Bind(ctx, s, t, true)
			if err != nil {
				return t, err
			}
		}
		e, err = exec.Send(ctx, t.Assignment())
		if err != nil {
			_, markErr := store.Apply(ctx, s, t.Task, event(t, "unknown"))
			return t, errors.Join(ErrPending, err, markErr)
		}
	} else {
		t, err = store.Apply(ctx, s, t.Task, event(t, "unknown"))
		if err != nil || t.State != "reconciling" {
			return t, errors.Join(err, proof.ErrBlocked)
		}
		if w.Bind != nil {
			exec, err = w.Bind(ctx, s, t, false)
			if err != nil {
				return t, err
			}
		}
		e, err = exec.Lookup(ctx, t.Handle())
	}
	if err != nil {
		return t, errors.Join(ErrPending, err)
	}
	t, err = store.Apply(ctx, s, t.Task, e)
	if err != nil {
		return t, err
	}
	switch t.State {
	case "completed":
		return t, nil
	case "running", "dispatched", "reconciling":
		return t, ErrPending
	default:
		return t, proof.ErrBlocked
	}
}

// Stop requires the original round, even after access or the lease is lost.
// Fence the queue job before cleanup to exclude a concurrent first dispatch.
func (w Worker) Stop(ctx context.Context, s platform.Scope, q v.Subject, runs []v.Run) error {
	j := w.Job
	if w.Authority == nil || w.Proofs.DB == nil || j.ID == "" || j.Stage != "verification" || j.Ticket != q.TicketID || j.Version != q.VersionID || j.Revision != q.SourceRevision || len(runs) == 0 {
		return agent.ErrDenied
	}
	store := w.store()
	var t agent.Task
	key := v.QAKey(q, runs)
	err := platform.WithScope(ctx, w.Proofs.DB, s, func(tx pgx.Tx) error {
		var state, reason, id string
		err := tx.QueryRow(ctx, `select t.id::text,t.state,coalesce(t.reason,'superseded'),o.result
 from agent_tasks t join agent_attempts a on a.task_id=t.id
 join operation_receipts o on o.id=a.receipt_id
 where t.work_id=$1 and t.operation_key=$2 and t.role='qa' and o.action='agent.dispatch'
 order by a.number desc limit 1 for update of t,a,o`, j.ID, key).Scan(&id, &state, &reason, &t)
		if err != nil {
			return err
		}
		if id != t.Task || t.Key != key || t.Work != j.ID || t.Version != j.Version || t.Phase != j.Stage {
			return agent.ErrConflict
		}
		// queue.StopVersion fences the task first. Align the active attempt and
		// snapshot in the same transaction as R6 recovery authorization.
		if state == "cancelling" && t.State != state {
			t.State, t.Reason = state, reason
			if _, err = tx.Exec(ctx, "update agent_attempts set state='cancelling' where id=$1 and task_id=$2 and ended_at is null", t.Attempt, id); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, "update operation_receipts set state='reconciling',result=$2 where id=$1 and target_ref=$3 and operation_key=$4", t.ReceiptID, t, id, t.Attempt); err != nil {
				return err
			}
		}
		g, err := w.Authority.Authorize(ctx, tx, s, t, event(t, "recover"))
		if err != nil {
			return err
		}
		if !g.Workspace || !g.Recovery {
			return agent.ErrDenied
		}
		return nil
	})
	if err != nil {
		return err
	}
	return w.stopTask(ctx, s, store, t)
}

func stopTask(ctx context.Context, s platform.Scope, store applier, exec agent.Executor, t agent.Task) error {
	return (Worker{Executor: exec}).stopTask(ctx, s, store, t)
}
func (w Worker) stopTask(ctx context.Context, s platform.Scope, store applier, t agent.Task) error {
	exec := w.Executor
	switch t.State {
	case "completed":
		return nil
	case "failed", "cancelled":
		if t.State == "failed" && t.Reason == "unaccepted" && t.Proof != "" {
			return nil
		}
		if t.Stop != "" && t.Release != "" {
			return nil
		}
		return proof.ErrBlocked
	}
	t, err := store.Apply(ctx, s, t.Task, event(t, "cancel"))
	if err != nil || t.State != "cancelling" {
		return errors.Join(err, proof.ErrBlocked)
	}
	if w.Bind != nil {
		exec, err = w.Bind(ctx, s, t, false)
		if err != nil {
			return err
		}
	}
	if exec == nil {
		return ErrPending
	}
	e, err := exec.Cancel(ctx, t.Handle())
	if err != nil || e.Action != "cancelled" && e.Action != "unaccepted" {
		return errors.Join(err, ErrPending)
	}
	t, err = store.Apply(ctx, s, t.Task, e)
	if err == nil && t.State == "failed" && t.Reason == "unaccepted" && t.Proof != "" {
		return nil
	}
	if err != nil || t.State != "cancelled" || t.Stop == "" || t.Release == "" {
		return errors.Join(err, ErrPending)
	}
	return nil
}

func ClaimRoute(r agent.Route) bool {
	route, ok := routing.Resolve(r.Source, r.Protocol)
	return ok && route.Executor == routing.Claim && r.Instance != ""
}

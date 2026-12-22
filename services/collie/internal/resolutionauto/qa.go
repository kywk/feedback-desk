package resolutionauto

import (
	"context"
	"slices"
	"time"

	"collie/internal/agent"
	"collie/internal/platform"
	v "collie/internal/verification"
	qa "collie/internal/verificationagent"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
)

func equalRun(x, y v.Run) bool {
	return x.Test == y.Test && x.RunRef == y.RunRef && x.AttemptRef == y.AttemptRef && x.State == y.State && slices.Equal(x.ArtifactRefs, y.ArtifactRefs)
}
func (o Observation) accepts(runs []v.Run) bool {
	if !o.published() || len(runs) != len(o.Tests) || len(runs) != len(o.Runs) {
		return false
	}
	refs, ops := map[string]bool{}, map[string]bool{}
	for i, x := range runs {
		p := o.Tests[i]
		if !o.matches(x.Test) || p.TestRef != x.TestRef || p.TestVersion != x.TestVersion || !equalRun(x, o.Runs[i]) ||
			!id.MatchString(x.RunRef) || !id.MatchString(x.AttemptRef) || refs[x.RunRef] || ops[x.OperationID] ||
			x.State != "passed" && x.State != "failed" || len(x.ArtifactRefs) == 0 {
			return false
		}
		refs[x.RunRef], ops[x.OperationID] = true, true
		seen := map[string]bool{}
		for _, ref := range x.ArtifactRefs {
			if !id.MatchString(ref) || seen[ref] {
				return false
			}
			seen[ref] = true
		}
	}
	return true
}

func (a *Adapter) ValidateRuns(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, runs []v.Run, att v.Attestation) error {
	r, err := latest(ctx, tx, u)
	if err != nil {
		return err
	}
	o, err := a.observe(ctx, tx, s, u, Request{Action: "validate"})
	if err != nil || !o.accepts(runs) {
		return v.ErrDenied
	}
	if r.DeploymentDigest != o.DeploymentDigest || len(r.Runs) != len(runs) {
		return v.ErrStale
	}
	for i, x := range runs {
		old := r.Runs[i]
		if old.Test != x.Test || old.RunRef != x.RunRef || old.AttemptRef != x.AttemptRef {
			return v.ErrStale
		}
	}
	// Before the intent is saved Resume has persisted only the lookup for
	// the last run. After that point the entire ordered payload is immutable.
	if r.QAIntent != "" && (r.QAIntent != v.QAKey(u, runs) || !slices.EqualFunc(r.Runs, runs, equalRun)) {
		return v.ErrStale
	}
	if att.ProofID == "" {
		if r.State != "verifying" || att.Actor != "" || att.Result != "" || len(att.Coverage) != 0 || !att.ExecutedAt.IsZero() {
			return v.ErrBlocked
		}
		return nil
	}
	if r.QAIntent == "" || r.State == "cancelling" || r.Actor != att.Actor || att.ExecutedAt.IsZero() || att.ExecutedAt.Location() != time.UTC {
		return v.ErrBlocked
	}
	_, err = v.VerifyQAProof(ctx, tx, u, runs, att)
	return err
}

func (a *Adapter) Assess(ctx context.Context, s platform.Scope, u v.Subject, runs []v.Run) (v.Assessment, error) {
	if len(runs) == 0 {
		return v.Assessment{}, v.ErrBlocked
	}
	return a.assess(ctx, s, u, v.QAKey(u, runs), false)
}
func (a *Adapter) RecoverQA(ctx context.Context, s platform.Scope, u v.Subject, key string) (v.Assessment, error) {
	return a.assess(ctx, s, u, key, true)
}

func (a *Adapter) assess(ctx context.Context, s platform.Scope, u v.Subject, key string, recovering bool) (v.Assessment, error) {
	var runs []v.Run
	err := platform.WithScope(ctx, a.opts.DB, s, func(tx pgx.Tx) error {
		r, err := latest(ctx, tx, u)
		if err != nil || r.Actor != s.UserID.String() || r.State != "verifying" || r.QAIntent != key || key != v.QAKey(u, r.Runs) {
			return v.ErrStale
		}
		runs = r.Runs
		return a.ValidateRuns(ctx, tx, s, u, runs, v.Attestation{})
	})
	if err != nil {
		return v.Assessment{}, err
	}
	worker, err := a.opts.Worker(ctx, s, u, runs)
	if err != nil {
		return v.Assessment{}, err
	}
	check := worker.Proofs.Check
	if check == nil {
		return v.Assessment{}, v.ErrDenied
	}
	worker.Proofs.DB = a.opts.DB
	worker.Proofs.Check = func(ctx context.Context, tx pgx.Tx, scope platform.Scope, q v.Subject, access proof.Access) ([]string, error) {
		if scope != s || q != u || v.QAKey(u, access.Runs) != key {
			return nil, v.ErrDenied
		}
		if err := a.ValidateRuns(ctx, tx, s, u, access.Runs, v.Attestation{}); err != nil {
			return nil, err
		}
		return check(ctx, tx, scope, q, access)
	}
	if !recovering {
		return worker.Assess(ctx, s, u, runs)
	}
	return a.recoverExternal(ctx, s, u, runs, key, worker)
}

// Never enter Worker.prepare on recovery. A missing task cannot authorize a dispatch.
func (a *Adapter) recoverExternal(ctx context.Context, s platform.Scope, u v.Subject, runs []v.Run, key string, worker qa.Worker) (v.Assessment, error) {
	var id string
	err := platform.WithScope(ctx, a.opts.DB, s, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select t.id::text from agent_tasks t join work_items j on j.id=t.work_id
 where t.operation_key=$1 and t.role='qa' and t.input_version_id=$2 and j.run_id=$3
 and j.id=$4 and j.stage='verification' for share of t`, key, u.VersionID, u.RunID, worker.Job.ID).Scan(&id)
		if err == pgx.ErrNoRows {
			return qa.ErrPending
		}
		if err != nil {
			return err
		}
		_, err = worker.Proofs.Check(ctx, tx, s, u, proof.Access{Runs: runs})
		return err
	})
	if err != nil {
		return v.Assessment{}, err
	}
	service := s
	if service.UserID.Scan(a.opts.RecoveryUser) != nil || service.UserID == s.UserID || worker.Authority == nil || (!qa.ClaimRoute(worker.Route) && worker.Bind == nil) {
		return v.Assessment{}, v.ErrDenied
	}
	store := agent.Store{DB: a.opts.DB, Auth: worker.Authority}
	t, err := store.Recover(ctx, service, id)
	if err != nil {
		return v.Assessment{}, err
	}
	if t.Task != id || t.Key != key || t.Work != worker.Job.ID || t.WorkLease != worker.Job.Token || t.WriterEpoch != worker.Job.Epoch || t.Version != u.VersionID || t.Phase != "verification" || t.Route.Source != worker.Route.Source || t.Route.Protocol != worker.Route.Protocol || t.Route.Instance != worker.Route.Instance || t.Route.Definition != worker.Route.Definition {
		return v.Assessment{}, agent.ErrConflict
	}
	switch t.State {
	case "running", "dispatched", "reconciling":
		if qa.ClaimRoute(t.Route) {
			return v.Assessment{}, qa.ErrPending
		}
		t, err = worker.Reconcile(ctx, service, t)
		if err != nil {
			return v.Assessment{}, err
		}
		if t.State != "completed" {
			return v.Assessment{}, qa.ErrPending
		}
	case "completed":
	default:
		return v.Assessment{}, proof.ErrBlocked
	}
	// Reject a replaced attempt inside the evidence transaction, before commit.
	check := worker.Proofs.Check
	worker.Proofs.Check = func(ctx context.Context, tx pgx.Tx, scope platform.Scope, q v.Subject, access proof.Access) ([]string, error) {
		if access.ProofID != "" && (access.Task.Task != id || access.Task.Attempt != t.Attempt || access.Task.ReceiptID != t.ReceiptID) {
			return nil, proof.ErrBlocked
		}
		return check(ctx, tx, scope, q, access)
	}
	result, err := worker.Proofs.Assess(ctx, s, u, runs)
	if err != nil {
		return v.Assessment{}, err
	}
	if result.TaskID != id || result.ReceiptID != t.ReceiptID {
		return v.Assessment{}, proof.ErrBlocked
	}
	return result, nil
}

// StopQA is only for an authorized reclamation worker after the job is
// fenced. The caller retains the original ordered runs even after drift.
func (a *Adapter) StopQA(ctx context.Context, s platform.Scope, u v.Subject, runs []v.Run) error {
	if len(runs) == 0 {
		return v.ErrDenied
	}
	worker, err := a.opts.Worker(ctx, s, u, runs)
	if err != nil {
		return err
	}
	worker.Proofs.DB = a.opts.DB
	return worker.Stop(ctx, s, u, runs)
}

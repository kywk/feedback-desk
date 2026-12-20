package resolutionauto

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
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
	if r.QAIntent != "" && (r.QAIntent != v.QAKey(runs) || !slices.EqualFunc(r.Runs, runs, equalRun)) {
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
	return verifyProof(ctx, tx, u, r.QAIntent, att)
}

// The engine validates task output and coverage. Bind the evidence itself
// to the same immutable receipt bytes used by verificationproof.Store.
func verifyProof(ctx context.Context, tx pgx.Tx, u v.Subject, key string, att v.Attestation) error {
	var t agent.Task
	var request, pin string
	err := tx.QueryRow(ctx, `select o.result,o.request_digest,e.digest from evidence e
 join operation_receipts o on e.source_ref=o.id::text
 join agent_attempts b on b.receipt_id=o.id
 join agent_tasks t on t.id=b.task_id join work_items j on j.id=t.work_id
 where e.id=$1 and e.ticket_id=$2 and e.revision=$3 and e.kind='qa'
 and e.visibility='internal' and e.expires_at>clock_timestamp()
 and e.created_at<=$4 and $4<=clock_timestamp() and b.ended_at<=$4
 and j.run_id=$5 and j.stage='verification' and t.role='qa' and t.operation_key=$6
 and t.state='completed' and t.cancelled_at is null and b.state='completed'
 and b.number=(select max(number) from agent_attempts where task_id=t.id)
 and o.action='agent.dispatch' and o.state='recorded' and o.checked_at between b.ended_at and clock_timestamp()
 and o.target_ref=t.id::text and o.operation_key=b.id::text and o.result->'Result'=b.output
 for share of o,b,t,j`, att.ProofID, u.TicketID, u.VersionID, att.ExecutedAt, u.RunID, key).Scan(&t, &request, &pin)
	if err != nil || t.Key != key || t.Version != u.VersionID || t.Proof == "" {
		return v.ErrBlocked
	}
	var output struct {
		Role, Outcome  string
		Coverage, Gaps []string
	}
	input, err := proof.QAInput(t.Input)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(input)) != request || json.Unmarshal(t.Result, &output) != nil ||
		output.Role != "qa" || output.Outcome != att.Result || output.Gaps == nil || len(output.Gaps) > 0 ||
		len(output.Coverage) == 0 || !slices.Equal(output.Coverage, att.Coverage) {
		return v.ErrBlocked
	}
	raw, err := json.Marshal([]any{t, request})
	if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != pin {
		return v.ErrBlocked
	}
	return nil
}

func (a *Adapter) Assess(ctx context.Context, s platform.Scope, u v.Subject, runs []v.Run) (v.Assessment, error) {
	if len(runs) == 0 {
		return v.Assessment{}, v.ErrBlocked
	}
	return a.assess(ctx, s, u, v.QAKey(runs), false)
}
func (a *Adapter) RecoverQA(ctx context.Context, s platform.Scope, u v.Subject, key string) (v.Assessment, error) {
	return a.assess(ctx, s, u, key, true)
}

func (a *Adapter) assess(ctx context.Context, s platform.Scope, u v.Subject, key string, recovering bool) (v.Assessment, error) {
	var runs []v.Run
	err := platform.WithScope(ctx, a.opts.DB, s, func(tx pgx.Tx) error {
		r, err := latest(ctx, tx, u)
		if err != nil || r.Actor != s.UserID.String() || r.State != "verifying" || r.QAIntent != key || key != v.QAKey(r.Runs) {
			return v.ErrStale
		}
		runs = r.Runs
		return a.ValidateRuns(ctx, tx, s, u, runs, v.Attestation{})
	})
	if err != nil {
		return v.Assessment{}, err
	}
	// Never create a task the invitation gate cannot locate.
	if !recovering && proof.QAKey(u, runs) != key {
		return v.Assessment{}, v.ErrBlocked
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
		if scope != s || q != u || v.QAKey(access.Runs) != key {
			return nil, v.ErrDenied
		}
		if err := a.ValidateRuns(ctx, tx, s, u, access.Runs, v.Attestation{}); err != nil {
			return nil, err
		}
		// Worker.prepare calls Check before deciding whether to dispatch.
		// Lock the original task here so recovery cannot fall through to Send.
		if recovering {
			var found bool
			if tx.QueryRow(ctx, `select true from agent_tasks t join work_items j on j.id=t.work_id
 where t.operation_key=$1 and t.role='qa' and t.input_version_id=$2 and j.run_id=$3
 and j.id=$4 and j.stage='verification' for share of t`, proof.QAKey(u, access.Runs), u.VersionID, u.RunID, worker.Job.ID).Scan(&found) != nil {
				return nil, qa.ErrPending
			}
		}
		return check(ctx, tx, scope, q, access)
	}
	result, err := worker.Assess(ctx, s, u, runs)
	if err != nil {
		return v.Assessment{}, err
	}
	if proof.QAKey(u, runs) != key {
		return v.Assessment{}, v.ErrBlocked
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

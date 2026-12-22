package verificationproof

import (
	"context"
	"regexp"
	"slices"

	"collie/internal/agent"
	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

var pinPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func covers(values, required []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !nonempty(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	for _, v := range required {
		if !seen[v] {
			return false
		}
		delete(seen, v)
	}
	return len(required) > 0
}
func exact(values, required []string) bool {
	return len(values) == len(required) && covers(values, required)
}

func runRefs(env environment, runs []v.Run) ([]string, error) {
	var refs, tests, ops []string
	for _, r := range runs {
		if !nonempty(r.OperationID, r.GrantID, r.ProjectRef, r.TestPlanRef, r.TestRef, r.TestVersion, r.AttemptRef, r.RunRef) ||
			r.GrantID != env.grant || r.ProjectRef != env.project || r.TestPlanRef != env.plan ||
			!pinPattern.MatchString(r.DeploymentDigest) || r.DeploymentDigest != runs[0].DeploymentDigest ||
			!slices.Contains([]string{"passed", "failed"}, r.State) || slices.Contains(refs, r.RunRef) || slices.Contains(tests, r.TestRef) || slices.Contains(ops, r.OperationID) {
			return nil, ErrBlocked
		}
		refs = append(refs, r.RunRef)
		tests = append(tests, r.TestRef)
		ops = append(ops, r.OperationID)
	}
	if len(refs) == 0 {
		return nil, ErrBlocked
	}
	return refs, nil
}

func (s Store) Assess(ctx context.Context, scope platform.Scope, q v.Subject, runs []v.Run) (v.Assessment, error) {
	var out v.Assessment
	err := s.scoped(ctx, scope, q, Access{Runs: runs}, func(tx pgx.Tx, env environment) error {
		refs, err := runRefs(env, runs)
		if err != nil {
			return err
		}

		rec, err := v.CompletedQA(ctx, tx, q, runs)
		if err == v.ErrBlocked {
			return ErrBlocked
		}
		if err != nil {
			return err
		}
		t := rec.Task
		if t.Route.Pin.Rule == "" {
			return ErrBlocked
		}
		if _, _, err = agent.ResolveRoute(ctx, tx, t); err != nil {
			return ErrBlocked
		}
		var pinned bool
		if err = tx.QueryRow(ctx, `select not trial and message_id=id::text and dispatch_snapshot->'route'=$2::jsonb and dispatch_snapshot->>'authorizationDigest'=$3 from agent_attempts where id=$1`, t.Attempt, t.Route, t.Authorization).Scan(&pinned); err != nil || !pinned {
			return ErrBlocked
		}
		id, err := record(ctx, tx, scope, q, "qa", t.ReceiptID, q.VersionID, rec.Pin, rec.Ended.Add(s.ProofTTL))
		if err != nil {
			return err
		}
		criteria, err := s.Check(ctx, tx, scope, q, Access{Runs: runs, Task: t, ProofID: id})
		if err != nil {
			return err
		}
		if !exact(rec.Criteria, criteria) || !covers(rec.Coverage, criteria) {
			return ErrBlocked
		}
		out = v.Assessment{Evidence: v.Evidence{ProofID: id, Result: rec.Outcome, Coverage: rec.Coverage}, TaskID: t.Task, ReceiptID: t.ReceiptID, RunRefs: refs, Gaps: []string{}}
		return nil
	})
	if err != nil {
		return v.Assessment{}, err
	}
	return out, nil
}

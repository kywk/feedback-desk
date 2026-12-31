package automation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"airedale/internal/repairobjects"
	"airedale/internal/repairsandbox"
	"github.com/jackc/pgx/v5"
)

type engineeringProof struct {
	RepositoryID string   `json:"repositoryId"`
	AttemptID    string   `json:"attemptId"`
	Status       string   `json:"status"`
	DiffID       string   `json:"diffId"`
	ReportID     string   `json:"reportId"`
	DiffDigest   string   `json:"diffDigest"`
	ReportDigest string   `json:"reportDigest"`
	ChangedPaths []string `json:"changedPaths"`
	PassedChecks []string `json:"passedChecks"`
	Reclaimed    bool     `json:"reclaimed"`
}

func (p engineeringProof) passed(t repairobjects.Target, id string) bool {
	if p.RepositoryID != t.RepositoryID || p.AttemptID != id || p.Status != "passed" || !p.Reclaimed ||
		p.DiffID == "" || p.ReportID == "" || p.DiffID == p.ReportID || p.DiffDigest == "" || p.ReportDigest == "" ||
		!slices.Equal(p.PassedChecks, []string{"unit", "regression"}) || len(p.ChangedPaths) == 0 {
		return false
	}
	for _, file := range p.ChangedPaths {
		if !slices.Contains(t.AllowedPaths, file) {
			return false
		}
	}
	return true
}

func (j engineeringJob) executionFor(t repairobjects.Target, task, id string) repairsandbox.Execution {
	return repairsandbox.Execution{WorkspaceID: j.scope.WorkspaceID, RepositoryID: t.RepositoryID, TaskID: task, Risk: j.Plan.Risk,
		Target:  repairsandbox.Target{BaseCommit: t.BaseCommit, AllowedPaths: t.AllowedPaths},
		Request: repairsandbox.Request{Version: "1", AttemptID: id, Number: 1, BaseCommit: t.BaseCommit, AllowedPaths: t.AllowedPaths, Network: "none", Deadline: time.Now().UTC().Add(29 * time.Minute)}}
}

// Re-open both sealed objects under the current transaction's authorization.
// Historical success flags alone cannot establish continued access.
func (j engineeringJob) verifyProofs(ctx context.Context, step engineeringHistory) error {
	if len(step.Proofs) != len(j.Targets) {
		return ErrFenced
	}
	for i, t := range j.Targets {
		p := step.Proofs[i]
		if !p.passed(t, step.Attempt) {
			return ErrFenced
		}
		x := j.executionFor(t, step.Snapshot.Input.TaskRef, step.Attempt)
		objects, err := repairobjects.New(j.scope, func(_ context.Context, y repairsandbox.Execution) error {
			if y.RepositoryID != x.RepositoryID || y.TaskID != x.TaskID || y.Request.AttemptID != x.Request.AttemptID {
				return ErrFenced
			}
			return nil
		})
		if err != nil {
			return ErrFenced
		}
		for id, want := range map[string]string{p.DiffID: p.DiffDigest, p.ReportID: p.ReportDigest} {
			b, e := objects.Read(ctx, x, id)
			if e != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != want {
				return ErrFenced
			}
		}
	}
	return nil
}

func (w engineeringWorker) heartbeat(ctx context.Context, id string) error {
	renewed := false
	err := w.locked(ctx, id, func(tx pgx.Tx, j *engineeringJob) error {
		if j.phase != "running" || j.state != "sandbox" {
			return nil
		}
		err := tx.QueryRow(ctx, `UPDATE task_attempts SET lease_until=least(deadline_at,clock_timestamp()+make_interval(secs=>lease_seconds))
 WHERE id=$1 AND phase='running' AND lease_until>clock_timestamp() RETURNING true`, id).Scan(&renewed)
		return checked(err)
	})
	if err != nil {
		return err
	}
	if !renewed {
		return ErrFenced
	}
	return nil
}

func (w engineeringWorker) execute(ctx context.Context, j *engineeringJob) error {
	active, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-active.Done():
				return
			case <-tick.C:
				probe, stop := context.WithTimeout(active, 4*time.Second)
				err := w.heartbeat(probe, j.AttemptID)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	proofs, pass, confirmed := w.runTargets(active, j)
	cancel()
	<-done
	return w.locked(ctx, j.AttemptID, func(tx pgx.Tx, current *engineeringJob) error {
		if current.phase != "running" || current.state != "sandbox" {
			return nil
		}
		if !confirmed {
			return current.stop(ctx, tx)
		}
		if pass {
			step := engineeringHistory{Snapshot: current.engineeringSnapshot, Attempt: current.AttemptID, Proofs: proofs}
			if current.verifyProofs(ctx, step) != nil {
				return current.stop(ctx, tx)
			}
		}
		return current.finish(ctx, tx, pass, nil, proofs)
	})
}

func (w engineeringWorker) runTargets(ctx context.Context, j *engineeringJob) ([]engineeringProof, bool, bool) {
	var rd struct {
		Refs []string `json:"diff_refs"`
	}
	root := os.Getenv("AIREDALE_REPAIR_ROOT")
	real, err := filepath.EvalSymlinks(root)
	info, statErr := os.Stat(root)
	if err != nil || statErr != nil || !filepath.IsAbs(root) || root == "/" || real != root || info.Mode() != os.ModeDir|0700 ||
		json.Unmarshal(j.output, &rd) != nil || len(rd.Refs) != len(j.Targets) {
		return nil, false, true
	}
	var proofs []engineeringProof
	for i, t := range j.Targets {
		x := j.executionFor(t, j.TaskID, j.AttemptID)
		objects, e := repairobjects.New(j.scope, func(c context.Context, y repairsandbox.Execution) error {
			if y.TaskID != j.TaskID || y.Request.AttemptID != j.AttemptID || y.RepositoryID != t.RepositoryID {
				return ErrFenced
			}
			return w.heartbeat(c, j.AttemptID)
		})
		if e != nil {
			return proofs, false, true
		}
		dir := filepath.Join(root, j.AttemptID+"-"+t.RepositoryID)
		if os.Mkdir(dir, 0700) != nil {
			return proofs, false, false
		}
		adapter, e := repairsandbox.New(dir, os.Getenv("AIREDALE_REPAIR_RUNNER"), os.Getenv("AIREDALE_REPAIR_DIGEST"), objects)
		if e != nil {
			return proofs, false, true
		}
		out, p, e := adapter.Execute(ctx, x, []string{rd.Refs[i]})
		if e != nil || !p.Reclaimed || !out.Reclaimed {
			return proofs, false, false
		}
		proof := engineeringProof{RepositoryID: t.RepositoryID, AttemptID: p.Attempt, Status: out.Status, DiffID: p.DiffID, ReportID: p.ReportID,
			DiffDigest: out.DiffDigest, ReportDigest: out.ReportDigest, ChangedPaths: p.Changed, PassedChecks: p.Passed, Reclaimed: p.Reclaimed}
		proofs = append(proofs, proof)
		if !proof.passed(t, j.AttemptID) || p.TestFailed || !p.OriginalIntact || !p.NoSideEffects || !p.ChecksIntact || p.Base != t.BaseCommit {
			return proofs, false, true
		}
	}
	return proofs, true, true
}

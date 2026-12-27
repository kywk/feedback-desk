package repairsandbox

import (
	"context"
	"time"
)

// Execution binds a single Worker lease to its independently approved target.
type Execution struct {
	WorkspaceID, RepositoryID, TaskID, Risk string
	Target                                  Target
	Request                                 Request
}
type Target struct {
	BaseCommit   string
	AllowedPaths []string
}
type Proof struct {
	Attempt, Base, Patch, DiffID, ReportID                             string
	OriginalIntact, Reclaimed, NoSideEffects, ChecksIntact, TestFailed bool
	Changed, Passed                                                    []string
	Diff, Report                                                       []byte
}
type Request struct {
	Version      string    `json:"version"`
	AttemptID    string    `json:"attemptId"`
	Number       int       `json:"number"`
	BaseCommit   string    `json:"baseCommit"`
	AllowedPaths []string  `json:"allowedPaths"`
	PatchDigest  string    `json:"patchDigest"`
	Checks       []string  `json:"checks"`
	Deadline     time.Time `json:"deadline"`
	Network      string    `json:"network"`
}
type Output struct {
	Version      string   `json:"version"`
	AttemptID    string   `json:"attemptId"`
	BaseCommit   string   `json:"baseCommit"`
	Status       string   `json:"status"`
	ChangedPaths []string `json:"changedPaths"`
	DiffDigest   string   `json:"diffDigest,omitempty"`
	ReportDigest string   `json:"reportDigest,omitempty"`
	PassedChecks []string `json:"passedChecks"`
	ElapsedMS    int64    `json:"elapsedMs"`
	Reclaimed    bool     `json:"reclaimed"`
}

// Execute runs one attempt. A failed test is an observed outcome with evidence.
// Only a nil error and status "passed" qualify for further Worker review.
func (a *Adapter) Execute(ctx context.Context, x Execution, refs []string) (Output, Proof, error) {
	patch, suite, err := a.stage(ctx, x, refs)
	if err != nil {
		return Output{}, Proof{}, err
	}
	x.Request.PatchDigest, x.Request.Checks = patch, suite
	out, runErr := a.run(ctx, x.Request)
	// Reconcile even after lease cancellation. No business writes here.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	proof, err := a.inspect(cleanup, x)
	if err != nil {
		return Output{}, Proof{}, err
	}
	if runErr != nil {
		return Output{}, proof, runErr
	}
	if ctx.Err() != nil {
		return out, proof, ctx.Err()
	}
	if out.Status == "passed" && (!time.Now().Before(x.Request.Deadline) || a.objects.Authorize(ctx, x) != nil) {
		return out, proof, denied
	}
	return out, proof, nil
}

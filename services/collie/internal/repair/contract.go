// Package repair defines the R8 v1 worker, isolated runner and delivery ports.
package repair

import (
	"context"
	"time"

	"collie/internal/analysis"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Approval is implemented by workflow.Reviews. Only while paused in repair.
type Approval interface {
	CheckExecution(ctx context.Context, tx pgx.Tx, scope platform.Scope, ticketID, runID, planID, digest, sourceRevision string) (analysis.Plan, error)
	Invalidate(ctx context.Context, tx pgx.Tx, ticketID, runID, planID, digest string) error
}

// Execution is internal. Never send the authorization snapshot to the runner.
type Execution struct {
	WorkspaceID    string          `json:"workspaceId"`
	TicketID       string          `json:"ticketId"`
	VersionID      string          `json:"versionId"`
	SourceRevision string          `json:"sourceRevision"`
	RunID          string          `json:"runId"`
	PlanID         string          `json:"planId"`
	PlanDigest     string          `json:"planDigest"`
	PolicyID       string          `json:"policyId"`
	WriterEpoch    int64           `json:"writerEpoch"`
	BaseBranch     string          `json:"baseBranch"`
	TargetID       string          `json:"targetId"`
	Target         analysis.Target `json:"target"`
	ApprovalID     string          `json:"approvalId"`
	RepairID       string          `json:"repairId"`
	TaskID         string          `json:"taskId"`
	Risk           analysis.Risk   `json:"risk"`
	Request        Request         `json:"request"`
}

// Request and Output are the only stdin and stdout messages.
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

type Review struct {
	RepairID     string   `json:"repairId"`
	AttemptID    string   `json:"attemptId"`
	TaskID       string   `json:"taskId"`
	DiffDigest   string   `json:"diffDigest"`
	ReportDigest string   `json:"reportDigest"`
	Verdict      string   `json:"verdict"`
	Findings     []string `json:"findings"`
}

// Lookup identifies the immutable intent persisted before Create.
type Lookup struct {
	OperationID   string `json:"operationId"`
	RequestDigest string `json:"requestDigest"`
	RepositoryID  string `json:"repositoryId"`
	BaseBranch    string `json:"baseBranch"`
	Branch        string `json:"branch"`
	BaseCommit    string `json:"baseCommit"`
	Commit        string `json:"commit"`
}

type Receipt struct {
	Lookup Lookup `json:"lookup"`
	State  string `json:"state"`
	MRRef  string `json:"mrRef,omitempty"`
}

// Runner is a process adapter. Cancellation must stop and reclaim the sandbox.
type Runner interface {
	Run(context.Context, Request) (Output, error)
}

// Reviewer verifies an already authenticated R6 result inside the caller's transaction.
type Reviewer interface {
	Verify(context.Context, pgx.Tx, platform.Scope, Execution, Output, Review) error
}

// Git runs outside transactions. Prepare builds a local commit only.
type Git interface {
	Prepare(context.Context, Execution, Output) (Lookup, error)
	Create(context.Context, Lookup) (Receipt, error)
	Lookup(context.Context, Lookup) (Receipt, error)
}

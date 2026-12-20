// Package verification defines R9 deployment and post-deployment evidence ports.
package verification

import (
	"context"
	"time"

	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Subject identifies the recipient. The plan may belong to another linked ticket.
type Subject struct {
	TicketID, VersionID, RunID, SourceRevision string
	PlanID, PlanDigest, EnvironmentID          string
}

type Target struct {
	RepositoryID, RepairID, ReceiptID, Commit, MRRef string
}

type Deployment struct {
	Target
	CommitRef, ReleaseRef, ProofID string
	DeployedAt                     time.Time
}

type DeploymentSource interface {
	Current(context.Context, platform.Scope, Subject, Target) (Deployment, error)
}

type Test struct {
	OperationID, GrantID, ProjectRef, TestPlanRef, TestRef, TestVersion, DeploymentDigest string
}

type Run struct {
	Test
	RunRef, AttemptRef, State string
	ArtifactRefs              []string
}

// Whippet is called outside transactions. An uncertain Start must never be replayed.
type Whippet interface {
	Start(context.Context, platform.Scope, Subject, Test) (Run, error)
	Lookup(context.Context, platform.Scope, Subject, Test) (Run, error)
	Read(context.Context, platform.Scope, Subject, Run) (Run, error)
	Cancel(context.Context, platform.Scope, Subject, Run) (Run, error)
}

type Evidence struct {
	ProofID, Result string
	Coverage        []string
}

type Command struct {
	TicketID, IfMatch, IdempotencyKey string
	PlanID, EnvironmentID, Mode       string
	Manual                            *Manual
}

type Manual struct {
	Evidence
	DeploymentDigest string
	ExecutedAt       time.Time
}

type Receipt struct {
	OperationID, ResourceID, State string
}

type Service interface {
	Verify(context.Context, platform.Scope, Command) (Receipt, error)
}

type Clearance struct {
	Subject
	DeploymentDigest, EvidenceDigest string
	VerificationIDs                  []string
}

// Gate rechecks persisted evidence in the invitation owner's locked transaction.
// The caller supplies fresh source and deployment observations for comparison.
type Gate interface {
	Check(context.Context, pgx.Tx, platform.Scope, Subject, []Deployment) (Clearance, error)
}

// Sharing is implemented by cases. It checks the plan owner and recipient.
type Sharing interface {
	CheckShare(context.Context, pgx.Tx, platform.Scope, Subject) error
}

type Assessment struct {
	Evidence
	TaskID, ReceiptID string
	RunRefs, Gaps     []string
}

type QA interface {
	Assess(context.Context, platform.Scope, Subject, []Run) (Assessment, error)
}

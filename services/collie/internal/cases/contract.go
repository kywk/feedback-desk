package cases

import (
	"context"

	"collie/internal/platform"
	"collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

type Write struct {
	TicketID, IfMatch, IdempotencyKey string
}

type Link struct {
	Write
	Action, Title, CaseID string
}

type Invitation struct {
	Write
	PlanID, EnvironmentID, EvidenceDigest, Summary, Version string
	Steps                                                   []string
}

type Resolution struct {
	TicketID, ETag string
	Cases          []CaseView
	Checks         []Check
}

type CaseView struct {
	CaseID    string
	TicketIDs []string
}

type Check struct {
	PlanID, EnvironmentID, State, DeploymentDigest, EvidenceDigest string
}

type Service interface {
	Read(context.Context, platform.Scope, string) (Resolution, error)
	Link(context.Context, platform.Scope, Link) (verification.Receipt, error)
	Invite(context.Context, platform.Scope, Invitation) (verification.Receipt, error)
}

// Response is populated by the trusted original-ticket handler after authorization.
type Response struct {
	TicketID, VersionID, SourceRevision, ReceiptID, ReporterRef, Outcome, Comment string
}

type Reanalysis struct {
	TicketID, PreviousRunID, NewVersionID, EvidenceDigest string
}

// Lifecycle participates in the source handler's transaction. No remote calls.
type Lifecycle interface {
	Accept(context.Context, pgx.Tx, platform.Scope, Response) error
	Reopen(context.Context, pgx.Tx, platform.Scope, Reanalysis) error
}

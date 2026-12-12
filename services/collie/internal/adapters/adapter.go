// Package adapters defines the contract for a single authenticated source connection.
package adapters

import "context"

type Scope struct {
	OrganizationID, ProjectID, SourceInstance string
}

type Connection struct {
	Scope
	ID, ServiceAccountID string
}

type Capabilities struct {
	ReadTicket, ReadComments, Attachments               bool
	PublicComment, InternalComment, Fields, Transitions bool
	Events, Polling, ConditionalWrite                   bool
}

type Visibility string

const (
	Public   Visibility = "public"
	Internal Visibility = "internal"
)

func (v Visibility) Known() bool { return v == Public || v == Internal }

type Ticket struct {
	Scope
	ExternalID, Revision, AuthorID, Status, Type string
	Labels, AllowedTransitions                   []string
	Visibility                                   Visibility
	// Only set when the source confirms the ticket is open and not taken over.
	Active bool
}

type Item struct {
	Scope
	ExternalID, ID, Revision, AuthorID, Reference string
	Visibility                                    Visibility
}

type Page[T any] struct {
	Items      []T
	NextCursor string
}

type Event struct {
	SchemaVersion  string `json:"schema_version"`
	EventID        string `json:"event_id"`
	Type           string `json:"type"`
	ExternalID     string `json:"external_id"`
	SourceRevision string `json:"source_revision"`
	OccurredAt     string `json:"occurred_at"`
	CommentID      string `json:"comment_id,omitempty"`
}

// Actor is verified against the specific event at the source. For comments
// use the visible, non-withdrawn comment author, never the ticket author.
// CanRequestAnalysis requires an independent Collie role check.
type Actor struct {
	Scope
	AccountID          string
	Visibility         Visibility
	CanRequestAnalysis bool
}

type Reader interface {
	Connection() Connection
	GetCapabilities(context.Context) (Capabilities, error)
	GetTicket(context.Context, string) (Ticket, error)
	ResolveActor(context.Context, Event) (Actor, error)
}

// Target is persisted before sending. Use ExpectedRevision as a precondition
// when supported, otherwise record the race risk and verify after writing.
type Target struct {
	Scope
	ExternalID, ExpectedRevision, OperationKey string
}

// Missing external ID or ambiguous errors require reconciliation before retry.
type Receipt struct{ ExternalID string }

type Writer interface {
	Reader
	PostComment(context.Context, Target, Visibility, string) (Receipt, error)
	TransitionStatus(context.Context, Target, string) (Receipt, error)
	UpdateFields(context.Context, Target, map[string]string) (Receipt, error)
}

type Adapter interface {
	Writer
	// Only visible, non-withdrawn items with controlled references.
	ListComments(ctx context.Context, externalID, cursor string) (Page[Item], error)
	GetAttachments(ctx context.Context, externalID, cursor string) (Page[Item], error)
	// Verify provider authentication before returning standard events.
	ReceiveEvents(ctx context.Context, envelope []byte) (Page[Event], error)
	// Use an overlapping window. Persist the cursor with the accepted batch.
	ReconcileChanges(ctx context.Context, cursor string) (Page[Event], error)
}

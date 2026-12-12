package intake

import (
	"context"
	"slices"
	"strings"
	"time"

	"collie/internal/adapters"
)

type Mode string

const (
	Tagged    Mode = "tagged"
	Automatic Mode = "automatic"
	Manual    Mode = "manual"
)

type Rules struct {
	Connection                                      adapters.Connection
	EnabledAt                                       time.Time
	IncludeHistory                                  bool
	Mode                                            Mode
	Marker                                          string
	Types, Statuses, RequiredLabels, ExcludedLabels []string
}

func matches(list []string, value string) bool { return len(list) == 0 || slices.Contains(list, value) }

func (r Rules) eligible(t adapters.Ticket, kind string) bool {
	if !matches(r.Types, t.Type) || !matches(r.Statuses, t.Status) {
		return false
	}
	for _, label := range r.RequiredLabels {
		if !slices.Contains(t.Labels, label) {
			return false
		}
	}
	for _, label := range r.ExcludedLabels {
		if slices.Contains(t.Labels, label) {
			return false
		}
	}
	switch r.Mode {
	case Automatic:
		return true
	case "", Tagged:
		return valid(r.Marker) && slices.Contains(t.Labels, r.Marker)
	case Manual:
		return kind == "analysis.requested"
	default:
		return false
	}
}

type Decision struct {
	Analyze           bool
	Revision, ActorID string
}

// Evaluate re-reads the ticket for dispatch. Use the current revision for
// stage deduplication. A decision grants no write or repair permissions.
func Evaluate(ctx context.Context, src adapters.Reader, n Normalized, r Rules) (Decision, error) {
	c, e := n.Connection, n.Event
	if c != src.Connection() || c != r.Connection || !validate(e, false) || n.Digest != digest(e) {
		return Decision{}, ErrDenied
	}
	at, _ := time.Parse(time.RFC3339Nano, e.OccurredAt)
	if r.EnabledAt.IsZero() || (!r.IncludeHistory && at.Before(r.EnabledAt)) {
		return Decision{}, nil
	}
	switch e.Type {
	case "ticket.created", "ticket.reopened", "comment.created", "comment.updated", "analysis.requested":
	case "ticket.updated":
		// Adding a marker can trigger analysis on an existing ticket.
		if r.Mode != "" && r.Mode != Tagged {
			return Decision{}, nil
		}
	default:
		return Decision{}, nil
	}
	caps, err := src.GetCapabilities(ctx)
	if err != nil {
		return Decision{}, err
	}
	if !caps.ReadTicket || e.CommentID != "" && !caps.ReadComments {
		return Decision{}, ErrDenied
	}
	t, err := src.GetTicket(ctx, e.ExternalID)
	if err != nil {
		return Decision{}, err
	}
	if t.Scope != c.Scope || t.ExternalID != e.ExternalID || !t.Visibility.Known() || !valid(t.Revision, t.AuthorID, t.Status) {
		return Decision{}, ErrDenied
	}
	if !t.Active || !r.eligible(t, e.Type) {
		return Decision{}, nil
	}
	a, err := src.ResolveActor(ctx, e)
	if err != nil {
		return Decision{}, err
	}
	if a.Scope != c.Scope || !valid(a.AccountID) || !a.Visibility.Known() {
		return Decision{}, ErrDenied
	}
	if a.AccountID == c.ServiceAccountID || strings.HasPrefix(e.Type, "comment.") && a.AccountID != t.AuthorID ||
		e.Type == "analysis.requested" && !a.CanRequestAnalysis {
		return Decision{}, nil
	}
	return Decision{Analyze: true, Revision: t.Revision, ActorID: a.AccountID}, nil
}

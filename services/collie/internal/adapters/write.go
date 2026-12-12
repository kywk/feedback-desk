package adapters

import (
	"context"
	"errors"
	"slices"
	"strings"
)

var ErrDenied = errors.New("source write denied")

// WriteAccess must be supplied by the workflow after checking the lease,
// unique writer, actor permissions and persisted intent for this operation.
type WriteAccess struct {
	Connection                     Connection
	PublicComment, InternalComment bool
	Transitions, Fields            []string
}

func (w WriteAccess) check(ctx context.Context, s Reader, target Target) (Capabilities, Ticket, error) {
	c := w.Connection
	if s.Connection() != c || target.Scope != c.Scope {
		return Capabilities{}, Ticket{}, ErrDenied
	}
	for _, v := range []string{c.ID, c.OrganizationID, c.ProjectID, c.SourceInstance, c.ServiceAccountID, target.ExternalID, target.ExpectedRevision, target.OperationKey} {
		if strings.TrimSpace(v) == "" {
			return Capabilities{}, Ticket{}, ErrDenied
		}
	}
	caps, err := s.GetCapabilities(ctx)
	if err != nil {
		return Capabilities{}, Ticket{}, err
	}
	if !caps.ReadTicket {
		return Capabilities{}, Ticket{}, ErrDenied
	}
	t, err := s.GetTicket(ctx, target.ExternalID)
	if err != nil {
		return Capabilities{}, Ticket{}, err
	}
	if t.Scope != c.Scope || t.ExternalID != target.ExternalID || t.Revision != target.ExpectedRevision ||
		!t.Active || strings.TrimSpace(t.Status) == "" || !t.Visibility.Known() {
		return Capabilities{}, Ticket{}, ErrDenied
	}
	return caps, t, nil
}

// PostComment accepts only content approved for the requested audience.
func (w WriteAccess) PostComment(ctx context.Context, s Writer, target Target, v Visibility, body string) (Receipt, error) {
	caps, t, err := w.check(ctx, s, target)
	if err != nil {
		return Receipt{}, err
	}
	switch v {
	case Public:
		if !w.PublicComment || !caps.PublicComment || t.Visibility != Public {
			return Receipt{}, ErrDenied
		}
	case Internal:
		if !w.InternalComment || !caps.InternalComment {
			return Receipt{}, ErrDenied
		}
	default:
		return Receipt{}, ErrDenied
	}
	return s.PostComment(ctx, target, v, body)
}

func (w WriteAccess) TransitionStatus(ctx context.Context, s Writer, target Target, id string) (Receipt, error) {
	caps, t, err := w.check(ctx, s, target)
	if err != nil {
		return Receipt{}, err
	}
	if !caps.Transitions || strings.TrimSpace(id) == "" || !slices.Contains(w.Transitions, id) || !slices.Contains(t.AllowedTransitions, id) {
		return Receipt{}, ErrDenied
	}
	return s.TransitionStatus(ctx, target, id)
}

func (w WriteAccess) UpdateFields(ctx context.Context, s Writer, target Target, changes map[string]string) (Receipt, error) {
	caps, _, err := w.check(ctx, s, target)
	if err != nil {
		return Receipt{}, err
	}
	if !caps.Fields || len(changes) == 0 {
		return Receipt{}, ErrDenied
	}
	for field := range changes {
		if strings.TrimSpace(field) == "" || !slices.Contains(w.Fields, field) {
			return Receipt{}, ErrDenied
		}
	}
	return s.UpdateFields(ctx, target, changes)
}

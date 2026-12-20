package intake

import (
	"context"

	"collie/internal/source"
	"collie/internal/source/native"
)

// QueryMatcher must check the exact visible issue and snapshot revision under
// the delegated account and project. An uncertain result must return an error.
type QueryMatcher interface {
	MatchesQuery(context.Context, source.Binding, source.Snapshot, string) (bool, error)
}

func isNative(b source.Binding) bool { return b.Kind == "jira" || b.Kind == "gitlab" }

func (s Sync) matches(ctx context.Context, b source.Binding, r source.Snapshot) (bool, error) {
	if !admits(b.Filters, r) {
		return false, nil
	}
	v, exists := b.Filters["query"]
	if !exists {
		return true, nil
	}
	q, ok := v.(string)
	m, supported := s.Reader.(QueryMatcher)
	if !ok || !valid(q) || !isNative(b) || !supported {
		return false, source.Hidden
	}
	return m.MatchesQuery(ctx, b, r, q)
}

func (s Sync) adapter(b source.Binding) (native.Adapter, error) {
	a, ok := s.Reader.(native.Adapter)
	if !ok || a.Kind() != b.Kind {
		return nil, source.Hidden
	}
	return a, nil
}

// NativePoller returns a complete overlapping window with one trusted decision
// per change. Changes alone drops the authorization and cannot stand in for it.
type NativePoller interface {
	native.Adapter
	PollAuthorized(context.Context, source.Reference, string) (source.Page, []bool, error)
}

type decision = struct {
	Change     source.Change
	Authorized bool
}

type provider[T ~decision] interface {
	native.Adapter
	Poll(context.Context, source.Reference, string) ([]T, string, error)
}

type pollingAdapter[T ~decision] struct {
	provider[T]
}

// WithPoll adapts both Jira Decision and GitLab Event without coupling
// intake to provider packages. Use WithPoll(adapter) as Sync.Reader.
func WithPoll[T ~decision](a provider[T]) NativePoller {
	return pollingAdapter[T]{a}
}

func (a pollingAdapter[T]) PollAuthorized(ctx context.Context, ref source.Reference, cursor string) (source.Page, []bool, error) {
	events, next, err := a.Poll(ctx, ref, cursor)
	if err != nil {
		return source.Page{}, nil, err
	}
	page := source.Page{NextCursor: next, Changes: make([]source.Change, len(events))}
	auth := make([]bool, len(events))
	for i, event := range events {
		d := decision(event)
		page.Changes[i], auth[i] = d.Change, d.Authorized
	}
	return page, auth, nil
}

func (a pollingAdapter[T]) MatchesQuery(ctx context.Context, b source.Binding, r source.Snapshot, q string) (bool, error) {
	m, ok := a.provider.(QueryMatcher)
	if !ok {
		return false, source.Hidden
	}
	return m.MatchesQuery(ctx, b, r, q)
}

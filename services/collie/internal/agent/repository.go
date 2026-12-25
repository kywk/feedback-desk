package agent

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

type repositoryKey struct{}

// WithRepositoryRoute carries the worker's selection through callbacks whose
// signatures predate multiple candidates. The hint never grants access.
func WithRepositoryRoute(ctx context.Context, r Route) context.Context {
	return context.WithValue(ctx, repositoryKey{}, r)
}

// RepositoryRoute checks the live rule, grant and catalog before returning the
// tools and repository scope for a concrete RD selection.
func RepositoryRoute(ctx context.Context, tx pgx.Tx, version string) (Route, []string, error) {
	hint, pinned := ctx.Value(repositoryKey{}).(Route)
	return repositoryRoute(ctx, tx, version, hint, pinned, replay{})
}

// ReviewRepositoryRoute is only for the locked, completed attempt read by
// repository.ReviewPaths. It does not issue a dispatch or tool permit.
func ReviewRepositoryRoute(ctx context.Context, tx pgx.Tx, version string, saved Route) (Route, []string, error) {
	return completedRoute(ctx, tx, version, saved, false)
}

// HistoryRepositoryRoute rechecks the same live authority for an older input.
// Only the read-only history projection may use it.
func HistoryRepositoryRoute(ctx context.Context, tx pgx.Tx, version string, saved Route) (Route, []string, error) {
	return completedRoute(ctx, tx, version, saved, true)
}

type replay struct {
	selectionVersion int64
	history          bool
}

func completedRoute(ctx context.Context, tx pgx.Tx, version string, saved Route, history bool) (Route, []string, error) {
	if saved.Pin.Rule == "" || saved.Pin.Connection == "" || saved.Pin.Reason == "manual_selection" && saved.Pin.SelectionVersion <= 0 {
		return Route{}, nil, ErrDenied
	}
	return repositoryRoute(ctx, tx, version, saved, true, replay{selectionVersion: saved.Pin.SelectionVersion, history: history})
}

func repositoryRoute(ctx context.Context, tx pgx.Tx, version string, hint Route, pinned bool, review replay) (Route, []string, error) {
	chain, err := candidates(ctx, tx, "rd", "analysis", version, nil, review)
	if err != nil {
		return Route{}, nil, err
	}
	for i, c := range chain {
		if pinned && (hint.Definition != c.Definition || hint.Pin.Rule != "" && hint.Pin.Rule != c.ID) {
			continue
		}
		if !pinned && i != 0 {
			break
		}
		r := Route{Definition: c.Definition, Protocol: hint.Protocol, Instance: hint.Instance}
		if !pinned {
			err = tx.QueryRow(ctx, `select a.kind,coalesce(a.endpoint_mode,'') from agent_definitions d join ai_providers a on a.id=d.provider_id where d.id=$1`, c.Definition).Scan(&r.Source, &r.Protocol)
			if err != nil {
				return Route{}, nil, err
			}
			if r.Claim() {
				err = tx.QueryRow(ctx, `select id::text from agent_instances where definition_id=$1 and revoked_at is null and credential_hash is not null order by id limit 1 for share`, c.Definition).Scan(&r.Instance)
				if err != nil {
					return Route{}, nil, err
				}
			}
		}
		r, caps, err := c.resolve(ctx, tx, "rd", r)
		if err != nil {
			return Route{}, nil, err
		}
		if pinned && (r.Source != hint.Source || hint.Pin.Connection != "" && !sameAuthority(hint, r)) {
			return Route{}, nil, ErrDenied
		}
		r.Tools = slices.DeleteFunc(r.Tools, func(tool string) bool { return !slices.Contains(caps, tool) })
		return r, c.Conditions.RepositoryIds, nil
	}
	return Route{}, nil, pgx.ErrNoRows
}

func sameAuthority(old, live Route) bool {
	a, b := old.Pin, live.Pin
	return a.SelectionVersion == b.SelectionVersion && old.Provider == live.Provider && old.ProviderVersion == live.ProviderVersion && a.Version == b.Version && a.Revision == b.Revision && a.Connection == b.Connection && a.ConnectionVersion == b.ConnectionVersion && a.Grant == b.Grant && a.GrantVersion == b.GrantVersion
}

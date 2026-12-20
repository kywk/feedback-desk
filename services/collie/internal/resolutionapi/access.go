package resolutionapi

import (
	"context"
	"errors"
	"net/http"

	"collie/internal/identity"
	"collie/internal/platform"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type accessKey struct{}
type access struct {
	scope              platform.Scope
	credential, ticket string
	origin             origin
	related            map[string]origin
}
type origin struct {
	binding, instance, revision, reporter string
	reference                             source.Reference
	version                               string
	epoch                                 int64
	bindingRow                            int64
}

// Recheck is for injection into the service's locked WithScope transaction.
// It binds the request to the same session, member and observed source.
// Services still own live policy, related tickets, evidence and write eligibility.
func Recheck(ctx context.Context, tx pgx.Tx, s platform.Scope, id string) error {
	a, ok := ctx.Value(accessKey{}).(access)
	if !ok || a.scope != s {
		return source.Hidden
	}
	if a.ticket != id {
		a.origin, ok = a.related[id]
		if !ok {
			return source.Hidden
		}
		a.ticket = id
	}
	current, err := a.lookup(ctx, tx)
	if err != nil {
		return err
	}
	if current != a.origin {
		return source.Hidden
	}
	return nil
}

func (a access) lookup(ctx context.Context, tx pgx.Tx) (origin, error) {
	var o origin
	s := a.scope
	var live bool
	err := tx.QueryRow(ctx, `select true from workspaces
 where id=$1 and organization_id=$2 and state='active' for share`, s.WorkspaceID, s.OrganizationID).Scan(&live)
	if err != nil {
		return o, err
	}
	err = tx.QueryRow(ctx, `select true from credentials c join users u on u.id=c.user_id
 where c.id=$1 and u.id=$2 and c.kind='session' and c.revoked_at is null
 and c.expires_at>clock_timestamp() and u.kind='human' and u.disabled_at is null for share`, a.credential, s.UserID).Scan(&live)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, problem("unauthorized")
	}
	if err != nil {
		return o, err
	}
	var external string
	err = tx.QueryRow(ctx, `select t.binding_id::text,t.external_id,t.instance_key,v.source_revision,t.reporter_ref,v.id::text,b.row_version
 from tickets t join source_bindings b on b.id=t.binding_id join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 where t.id=$1 and t.workspace_id=$2 and t.organization_id=$3 and t.deleted_at is null for share of t,b`, a.ticket, s.WorkspaceID, s.OrganizationID).Scan(&o.binding, &external, &o.instance, &o.revision, &o.reporter, &o.version, &o.bindingRow)
	if err != nil {
		return o, err
	}
	actor := source.Scope{Org: s.OrganizationID.String(), Workspace: s.WorkspaceID.String(), User: s.UserID.String()}
	b, err := actor.Access(ctx, tx, o.binding, external, "read")
	if err != nil {
		return o, err
	}
	if !b.Staff || b.Instance != o.instance || o.revision == "" || b.Kind != "builtin" && b.Actor == "" {
		return o, source.Hidden
	}
	o.reference, o.epoch = b.Reference, b.Epoch
	return o, nil
}

func (c Config) authorize(r *http.Request, p identity.Principal) (context.Context, platform.Scope, error) {
	ctx := r.Context()
	var s platform.Scope
	if s.UserID.Scan(p.UserID) != nil || s.WorkspaceID.Scan(r.PathValue("workspaceId")) != nil {
		return ctx, s, source.Hidden
	}
	// Session principals carry no tenant hint. Probe active organizations under
	// RLS, as in ticket.authorize, releasing the query connection before WithScope.
	rows, err := c.Pool.Query(ctx, "select id from organizations where state='active'")
	if err != nil {
		return ctx, s, err
	}
	orgs, err := pgx.CollectRows(rows, pgx.RowTo[pgtype.UUID])
	if err != nil {
		return ctx, s, err
	}
	for _, org := range orgs {
		s.OrganizationID = org
		a := access{scope: s, credential: p.CredentialID, ticket: r.PathValue("ticketId")}
		err = platform.WithScope(ctx, c.Pool, s, func(tx pgx.Tx) error {
			var e error
			a.origin, e = a.lookup(ctx, tx)
			return e
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return ctx, s, err
		}
		if err = c.checkSource(ctx, s, a.origin); err != nil {
			return ctx, s, err
		}
		a.related = make(map[string]origin)
		ctx, err = c.observeRelated(ctx, a, "")
		return ctx, s, err
	}
	return ctx, s, source.Hidden
}

// No database transaction is held across a source read.
func (c Config) checkSource(ctx context.Context, s platform.Scope, o origin) error {
	if o.reference.Kind == "builtin" {
		return nil
	}
	if c.Reader == nil {
		return source.Hidden
	}
	reader := c.Reader(s)
	if reader == nil {
		return source.Hidden
	}
	snap, err := reader.Read(ctx, o.reference)
	if err != nil {
		return err
	}
	if snap.TicketID != o.reference.ExternalID || snap.Version != o.revision || snap.ReporterRef != o.reporter {
		return source.Hidden
	}
	return nil
}

// Discover candidates under RLS. Only successful observations are available
// to Recheck. The locked service independently selects the live links.
func (c Config) observeRelated(ctx context.Context, a access, confirm string) (context.Context, error) {
	var candidates []access
	err := platform.WithScope(ctx, c.Pool, a.scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select distinct ticket_id::text from case_links
 where released_at is null and ticket_id<>$1 and workspace_id=$2 and organization_id=$3
 and (case_id=nullif($4,'')::uuid or ($4='' and case_id in
 (select case_id from case_links where ticket_id=$1 and released_at is null)))
 order by 1`, a.ticket, a.scope.WorkspaceID, a.scope.OrganizationID, confirm)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, seen := a.related[id]; seen {
				continue
			}
			other := a
			other.ticket = id
			other.origin, err = other.lookup(ctx, tx)
			if errors.Is(err, source.Hidden) || errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			candidates = append(candidates, other)
		}
		return nil
	})
	if err != nil {
		return ctx, err
	}
	for _, other := range candidates {
		if c.checkSource(ctx, a.scope, other.origin) == nil {
			a.related[other.ticket] = other.origin
		}
	}
	return context.WithValue(ctx, accessKey{}, a), nil
}

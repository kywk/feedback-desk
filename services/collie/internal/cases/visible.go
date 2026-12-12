// Package cases projects confirmed links through independent ticket permissions.
package cases

import (
	"context"
	"database/sql"
	"log/slog"

	"collie/internal/auth"
)

type Ticket struct {
	ID, ConnectionID, SourceInstance, ExternalID string
}

// CanRead must verify current source visibility for this identity and ticket.
// A project membership or a link by itself grants no ticket access.
type CanRead func(context.Context, auth.VerifiedIdentity, Ticket) bool

func Visible(ctx context.Context, db *sql.DB, actor auth.VerifiedIdentity, org, project, caseID string, canRead CanRead) ([]Ticket, error) {
	if _, err := auth.ReadProject(ctx, db, actor, org, project); err != nil {
		return nil, err
	}
	if canRead == nil {
		slog.WarnContext(ctx, "case visibility unavailable")
		return nil, auth.ErrDenied
	}
	rows, err := db.QueryContext(ctx, `SELECT t.id,c.id,c.source_instance,t.external_id
 FROM public.case_links l JOIN public.tickets t
 ON (t.organization_id,t.project_id,t.id)=(l.organization_id,l.project_id,l.ticket_id)
 JOIN public.source_connections c
 ON (c.organization_id,c.project_id,c.id)=(t.organization_id,t.project_id,t.connection_id)
 WHERE l.organization_id=$1 AND l.project_id=$2 AND l.case_id=$3
 AND l.confirmed_by IS NOT NULL AND l.valid_from<=now()
 AND (l.valid_until IS NULL OR l.valid_until>now()) ORDER BY t.id`, org, project, caseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []Ticket
	for rows.Next() {
		var t Ticket
		if err = rows.Scan(&t.ID, &t.ConnectionID, &t.SourceInstance, &t.ExternalID); err != nil {
			return nil, err
		}
		candidates = append(candidates, t)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	visible := []Ticket{}
	for _, t := range candidates {
		if canRead(ctx, actor, t) {
			visible = append(visible, t)
		}
	}
	return visible, ctx.Err()
}

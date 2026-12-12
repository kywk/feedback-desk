package auth

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
)

var ErrDenied = errors.New("project access denied")

// VerifiedIdentity comes from the trusted authentication layer, never request fields.
type VerifiedIdentity struct {
	OrganizationID string
	SourceInstance string
	AccountID      string
}

type Project struct {
	OrganizationID string
	ID             string
	Name           string
	CanReview      bool
	CanManage      bool
}

type Queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func deny(ctx context.Context, reason string) (Project, error) {
	slog.WarnContext(ctx, "project read denied", "reason", reason)
	return Project{}, ErrDenied
}

// ReadProject uses the requested organization only to reject scope mismatches.
// The returned permissions describe this read and must be rechecked before writes.
func ReadProject(ctx context.Context, db Queryer, actor VerifiedIdentity, requestedOrg, projectID string) (Project, error) {
	if strings.TrimSpace(actor.OrganizationID) == "" || strings.TrimSpace(actor.SourceInstance) == "" || strings.TrimSpace(actor.AccountID) == "" {
		return deny(ctx, "missing identity")
	}
	if requestedOrg != actor.OrganizationID || strings.TrimSpace(projectID) == "" {
		return deny(ctx, "invalid scope")
	}
	const query = `
        SELECT p.organization_id, p.id, p.name, m.can_review, m.can_manage
        FROM public.projects p
        JOIN public.project_members m
          ON m.organization_id = p.organization_id AND m.project_id = p.id
        WHERE p.organization_id = $1 AND p.id = $2
          AND m.source_instance = $3 AND m.account_id = $4 AND m.can_read`
	var p Project
	err := db.QueryRowContext(ctx, query, actor.OrganizationID, projectID, actor.SourceInstance, actor.AccountID).
		Scan(&p.OrganizationID, &p.ID, &p.Name, &p.CanReview, &p.CanManage)
	if errors.Is(err, sql.ErrNoRows) {
		return deny(ctx, "no readable membership")
	}
	if err != nil {
		if ctx.Err() != nil {
			return Project{}, ctx.Err()
		}
		return Project{}, errors.New("cannot check project membership")
	}
	return p, nil
}

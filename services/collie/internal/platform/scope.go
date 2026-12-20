package platform

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Scope must come from a verified lookup. The caller still checks membership,
// source visibility and current authorization before performing an operation.
type Scope struct {
	OrganizationID, WorkspaceID, UserID pgtype.UUID
}

type Beginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

func validID(id pgtype.UUID) bool {
	return id.Valid && id.Bytes[6]>>4 == 7 && id.Bytes[8]>>6 == 2
}

// WithScope requires a top-level connection or pool. Do not pass a transaction:
// releasing a savepoint would leave local settings on the outer transaction.
func WithScope(ctx context.Context, db Beginner, s Scope, fn func(pgx.Tx) error) error {
	if !validID(s.OrganizationID) || !validID(s.WorkspaceID) || !validID(s.UserID) {
		return errors.New("invalid Collie scope")
	}
	if _, nested := db.(pgx.Tx); nested {
		return errors.New("nested Collie scope")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup)
	}()
	// set_config(..., true) is the parameterized equivalent of SET LOCAL.
	_, err = tx.Exec(ctx, `SELECT set_config('app.organization_id', $1, true),
        set_config('app.workspace_id', $2, true), set_config('app.user_id', $3, true),
        set_config('app.route_id', '', true)`, s.OrganizationID.String(), s.WorkspaceID.String(), s.UserID.String())
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

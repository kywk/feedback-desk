package platform

import (
	"context"
	"database/sql"
	"dbcheck"
	"errors"

	"github.com/jackc/pgx/v5/stdlib"
)

// CheckSchema verifies the actual application pool used for intake and claims.
// Keep the driver connection inside Raw and never expose driver errors or DSNs.
func CheckSchema(ctx context.Context, db *sql.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if db == nil {
		return errors.New("missing Collie database")
	}
	conn, err := db.Conn(ctx)
	if err == nil {
		defer conn.Close()
		err = conn.Raw(func(raw any) error {
			driver, ok := raw.(*stdlib.Conn)
			if !ok {
				return errors.New("expected pgx connection")
			}
			return dbcheck.Verify(ctx, driver.Conn(), databaseName, manifestPath())
		})
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errors.New("Collie database check failed")
	}
	return nil
}

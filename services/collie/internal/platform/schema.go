package platform

import (
	"context"
	"database/sql"
	"errors"
)

// Append each versioned migration in installation order.
var schemaVersions = []string{"1", "2", "3", "4"}

// CheckSchema accepts only the expected successful Flyway history and readable C1 tables.
func CheckSchema(ctx context.Context, db *sql.DB) error {
	const query = `
		SELECT COALESCE(bool_and(success AND type = 'SQL')
		    AND array_agg(version::text ORDER BY installed_rank) = $1::text[], false)
		    AND has_table_privilege('public.organizations', 'SELECT')
		    AND has_table_privilege('public.projects', 'SELECT')
		    AND has_table_privilege('public.project_members', 'SELECT')
		FROM public.flyway_schema_history`
	var compatible bool
	if err := db.QueryRowContext(ctx, query, schemaVersions).Scan(&compatible); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("cannot read Collie schema")
	}
	if !compatible {
		return errors.New("incompatible Collie migration history")
	}
	return nil
}

package platform

import (
	"context"
	"database/sql"
	"errors"
)

// Pin the Flyway CRC and the PostgreSQL 17 catalog independently. Refresh both
// only from a fresh isolated Compose install (TestCheckSchema).
const initChecksum = -1222786953
const catalogSHA256 = "be04bf78b5dc31c05b47db74f1497f263a1d5a139abb7db3aaf6d72db3c660f8"

// Use definitions and effective grants, never installation-specific OIDs,
// statistics or row counts. Include partial predicates and deferred FKs.
const schemaQuery = `
WITH tables AS (
    SELECT oid, relname FROM pg_catalog.pg_class
    WHERE relnamespace = 'public'::regnamespace AND relkind = 'r'
), objects(definition) AS (
    SELECT ROW(t.relname, a.attname, format_type(a.atttypid, a.atttypmod),
               a.attnotnull, pg_get_expr(d.adbin, d.adrelid),
               has_column_privilege(t.oid, a.attnum, 'SELECT'),
               has_column_privilege(t.oid, a.attnum, 'INSERT'),
               has_column_privilege(t.oid, a.attnum, 'UPDATE'))::text
    FROM tables t JOIN pg_attribute a ON a.attrelid = t.oid
    LEFT JOIN pg_attrdef d ON d.adrelid = t.oid AND d.adnum = a.attnum
    WHERE a.attnum > 0 AND NOT a.attisdropped
    UNION ALL
    SELECT ROW(t.relname, c.convalidated, pg_get_constraintdef(c.oid))::text
    FROM tables t JOIN pg_constraint c ON c.conrelid = t.oid
    UNION ALL
    SELECT ROW(i.indisvalid, i.indisready, pg_get_indexdef(i.indexrelid))::text
    FROM tables t JOIN pg_index i ON i.indrelid = t.oid
)
SELECT (SELECT count(*) = 1 AND bool_and(
            (installed_rank = 1 AND version = '1' AND type = 'SQL'
             AND script = 'V1__init.sql' AND checksum = $1 AND success) IS TRUE)
        FROM public.flyway_schema_history)
    AND current_user = 'collie_app'
    AND has_database_privilege(current_database(), 'CONNECT')
    AND NOT has_database_privilege(current_database(), 'CREATE,TEMP')
    AND has_schema_privilege('public', 'USAGE')
    AND NOT has_schema_privilege('public', 'CREATE')
    AND NOT EXISTS (SELECT FROM tables WHERE has_table_privilege(oid, 'DELETE,TRUNCATE,TRIGGER,REFERENCES')),
    encode(sha256(convert_to(string_agg(definition, E'\n' ORDER BY definition COLLATE "C"), 'UTF8')), 'hex')
FROM objects`

// CheckSchema gates both readiness and work acquisition without modifying the database.
func CheckSchema(ctx context.Context, db *sql.DB) error {
	var compatible bool
	var fingerprint string
	if err := db.QueryRowContext(ctx, schemaQuery, initChecksum).Scan(&compatible, &fingerprint); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("cannot read Collie schema")
	}
	if !compatible || fingerprint != catalogSHA256 {
		return errors.New("incompatible Collie schema or privileges")
	}
	return nil
}

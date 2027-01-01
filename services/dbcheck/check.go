// Package dbcheck verifies a database before serving traffic or claiming work.
package dbcheck

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

// DB accepts a pgx connection or pool. Use the service's actual app connection.
type DB interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

type manifest struct {
	Database    string `json:"database"`
	Checksum    int32  `json:"flywayV1Checksum"`
	V2          *int32 `json:"flywayV2Checksum,omitempty"`
	Fingerprint string `json:"sha256"`
}

//go:embed guard.sql
var guard string

//go:embed catalog.sql
var catalog string

// Verify must succeed before enabling reads, writes or workers.
func Verify(ctx context.Context, db DB, name, path string) error {
	return verify(ctx, db, name, path, false)
}

// VerifyMigration also permits a verified pre-upgrade main database. API
// servers and workers must never use this to start against the V1 schema.
func VerifyMigration(ctx context.Context, db DB, name, path string) error {
	return verify(ctx, db, name, path, true)
}

func verify(ctx context.Context, db DB, name, path string, migration bool) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return errors.New("cannot read database manifest")
	}
	// Require the exact snapshot format, allowing whitespace changes only.
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return errors.New("invalid database manifest")
	}
	live, err := inspect(ctx, db, name)
	if err != nil {
		return err
	}
	if !migration && name == "airedale" && live.V2 == nil {
		return errors.New("Airedale requires the Duke V2 migration")
	}
	expected, err := json.Marshal(live)
	if err != nil || !bytes.Equal(compact.Bytes(), expected) {
		return errors.New("database, Flyway checksum or catalog fingerprint mismatch")
	}
	return nil
}

// Readiness performs a fresh verification per request without exposing diagnostics.
func Readiness(db DB, name, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		if Verify(ctx, db, name, path) != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// Snapshot is for explicit development use on a freshly migrated isolated DB.
// Never replace the trusted reference, even if invoked twice concurrently.
func Snapshot(ctx context.Context, db DB, name, path string) error {
	live, err := inspect(ctx, db, name)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(live, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return errors.New("cannot create new manifest")
	}
	_, err = f.Write(append(raw, '\n'))
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return errors.New("cannot finish manifest")
	}
	return nil
}

func inspect(ctx context.Context, db DB, service string) (manifest, error) {
	var m manifest
	database, err := physicalDatabase(service)
	if err != nil {
		return m, err
	}
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return m, errors.New("cannot start database check")
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL search_path = pg_catalog"); err != nil {
		return m, errors.New("cannot isolate catalog lookup")
	}
	var ok bool
	if err = tx.QueryRow(ctx, guard, service, database).Scan(&ok); err != nil {
		return m, errors.New("cannot inspect database permissions")
	}
	if !ok {
		return m, errors.New("unsafe database identity, privileges or schema")
	}
	history, err := tx.Query(ctx, `
 SELECT installed_rank, version, description, type, script, checksum, installed_by, success
 FROM public.flyway_schema_history ORDER BY installed_rank LIMIT 3`)
	if err != nil {
		return m, errors.New("cannot read Flyway history")
	}
	entries, err := pgx.CollectRows(history, pgx.RowToStructByPos[migration])
	if err != nil || !m.acceptHistory(service, entries) {
		return m, errors.New("unexpected Flyway history")
	}
	rows, err := tx.Query(ctx, catalog, service)
	if err != nil {
		return m, errors.New("cannot read catalog")
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var row string
		if rows.Scan(&row) != nil {
			return m, errors.New("cannot decode catalog")
		}
		fmt.Fprintln(h, row)
	}
	if rows.Err() != nil || ctx.Err() != nil {
		return m, errors.New("incomplete catalog")
	}
	if tx.Commit(ctx) != nil {
		return m, errors.New("cannot finish database check")
	}
	m.Database = service
	m.Fingerprint = fmt.Sprintf("%x", h.Sum(nil))
	return m, nil
}

type migration struct {
	Rank                               int32
	Version, Description, Type, Script string
	Checksum                           int32
	Installer                          string
	Success                            bool
}

// Only the main database can advance beyond the frozen V1. Verify compares
// the resulting exact sequence (including a possible zero CRC) to the manifest.
func (m *manifest) acceptHistory(service string, rows []migration) bool {
	if len(rows) < 1 || len(rows) > 2 {
		return false
	}
	installer := service + "_migrator"
	first := rows[0].Checksum
	if rows[0] != (migration{1, "1", "init", "SQL", "V1__init.sql", first, installer, true}) ||
		service == "airedale" && first != -1977506686 || service == "receiver" && first != -196038191 {
		return false
	}
	m.Checksum = first
	if len(rows) == 2 {
		second := rows[1].Checksum
		if service != "airedale" || rows[1] != (migration{2, "2", "duke", "SQL", "V2__duke.sql", second, installer, true}) {
			return false
		}
		m.V2 = &second
	}
	return true
}

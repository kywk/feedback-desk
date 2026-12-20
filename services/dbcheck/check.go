// Package dbcheck verifies a V1 database before serving traffic or claiming work.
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
	Fingerprint string `json:"sha256"`
}

//go:embed guard.sql
var guard string

//go:embed catalog.sql
var catalog string

// Verify must succeed before enabling reads, writes or workers.
func Verify(ctx context.Context, db DB, name, path string) error {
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

func inspect(ctx context.Context, db DB, name string) (manifest, error) {
	var m manifest
	switch name {
	case "airedale", "collie", "receiver":
	default:
		return m, errors.New("unknown database")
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
	if err = tx.QueryRow(ctx, guard, name).Scan(&ok); err != nil {
		return m, errors.New("cannot inspect database permissions")
	}
	if !ok {
		return m, errors.New("unsafe database identity, privileges or schema")
	}
	err = tx.QueryRow(ctx, `
 SELECT checksum FROM public.flyway_schema_history
 WHERE installed_rank=1 AND version='1' AND type='SQL' AND success
 AND script='V1__init.sql' AND description='init' AND installed_by=current_database()||'_migrator'
 AND (SELECT count(*) FROM public.flyway_schema_history)=1`).Scan(&m.Checksum)
	if err != nil {
		return m, errors.New("expected exactly one successful Flyway V1")
	}
	rows, err := tx.Query(ctx, catalog)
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
	m.Database = name
	m.Fingerprint = fmt.Sprintf("%x", h.Sum(nil))
	return m, nil
}

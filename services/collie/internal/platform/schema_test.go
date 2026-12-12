package platform

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Use PG* connection settings for an isolated PostgreSQL instance.
func TestCheckSchema(t *testing.T) {
	want := os.Getenv("COLLIE_TEST_SCHEMA")
	if want == "" {
		t.Skip("set COLLIE_TEST_SCHEMA to pass or fail for the expected migration state")
	}
	if want != "pass" && want != "fail" {
		t.Fatal("invalid COLLIE_TEST_SCHEMA")
	}
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal("open failed")
	}
	defer db.Close()
	if err = db.Ping(); err != nil {
		t.Fatal("ping failed")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(CheckSchema(ctx, db), context.Canceled) {
		t.Fatal("not canceled")
	}
	err = CheckSchema(t.Context(), db)
	if (err == nil) != (want == "pass") {
		var compatible bool
		var fingerprint string
		if db.QueryRowContext(t.Context(), schemaQuery, initChecksum).Scan(&compatible, &fingerprint) == nil {
			t.Logf("history and role valid=%t, catalog SHA-256=%s", compatible, fingerprint)
		}
		t.Fatalf("expected %s, got %v", want, err)
	}
}

func TestInitMigration(t *testing.T) {
	const dir = "../../db/migrations"
	files, err := filepath.Glob(dir + "/*.sql")
	if err != nil || len(files) != 1 || filepath.Base(files[0]) != "V1__init.sql" {
		t.Fatalf("expected only V1__init.sql, got %v", files)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Flyway checksums SQL lines without their line terminators.
	crc := crc32.NewIEEE()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		crc.Write(lines.Bytes())
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	if got := int32(crc.Sum32()); got != initChecksum {
		t.Fatalf("V1 checksum %d differs from CheckSchema, verify a fresh installation", got)
	}
}

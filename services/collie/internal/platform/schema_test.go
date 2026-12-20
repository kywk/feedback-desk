package platform

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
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
	path := os.Getenv("DB_MANIFEST")
	if path == "" {
		path = dir + "/../manifest.json"
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && os.Getenv("DB_MANIFEST") == "" {
		t.Skip("manifest pending isolated installation")
	}
	var m struct {
		Database string
		Checksum *int32 `json:"flywayV1Checksum"`
	}
	if err != nil || json.Unmarshal(data, &m) != nil || m.Database != databaseName || m.Checksum == nil || *m.Checksum != int32(crc.Sum32()) {
		t.Fatal("V1 migration differs from trusted Collie manifest or manifest invalid")
	}
}

func TestSchemaFailsClosed(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(CheckSchema(ctx, nil), context.Canceled) {
		t.Fatal("lost cancellation")
	}
	if CheckSchema(t.Context(), nil) == nil {
		t.Fatal("accepted missing database")
	}
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal("open failed")
	}
	db.Close()
	if CheckSchema(t.Context(), db) == nil {
		t.Fatal("accepted closed pool")
	}
}

package platform

import (
	"context"
	"database/sql"
	"errors"
	"os"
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

package dbcheck

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReadiness(t *testing.T) {
	path := t.TempDir() + "/manifest.json"
	var db DB
	probe := func(want int) {
		r := httptest.NewRecorder()
		Readiness(db, "collie", path).ServeHTTP(r, httptest.NewRequest("GET", "/", nil))
		if r.Code != want || r.Body.Len() != 0 {
			t.Fatalf("readiness returned %d, want %d", r.Code, want)
		}
	}
	probe(503)
	if os.Getenv("DBCHECK_TEST") != "1" {
		return
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal("connection failed")
	}
	defer conn.Close(ctx)
	db = conn
	if err := Snapshot(ctx, db, "collie", path); err != nil {
		t.Fatal(err)
	}
	probe(200)
	if err := Verify(ctx, db, "receiver", path); err == nil {
		t.Fatal("accepted wrong database")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	probe(503)
}

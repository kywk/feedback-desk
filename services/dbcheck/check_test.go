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

func TestMigrationHistory(t *testing.T) {
	v1 := migration{1, "1", "init", "SQL", "V1__init.sql", -1977506686, "airedale_migrator", true}
	v2 := migration{2, "2", "duke", "SQL", "V2__duke.sql", 0, "airedale_migrator", true}
	var target manifest
	if !target.acceptHistory("airedale", []migration{v1, v2}) || target.V2 == nil || *target.V2 != 0 {
		t.Fatal("rejected valid V2 with zero checksum")
	}
	for _, rows := range [][]migration{nil, {v2}, {v2, v1}, {v1, v1}, {v1, v2, v2}} {
		if new(manifest).acceptHistory("airedale", rows) {
			t.Fatal("accepted invalid history", rows)
		}
	}
	for _, change := range []func(*migration){
		func(m *migration) { m.Rank++ }, func(m *migration) { m.Version = "3" },
		func(m *migration) { m.Description = "other" }, func(m *migration) { m.Script = "V2__other.sql" },
		func(m *migration) { m.Installer = "postgres" }, func(m *migration) { m.Type = "BASELINE" },
		func(m *migration) { m.Success = false },
	} {
		other := v2
		change(&other)
		if new(manifest).acceptHistory("airedale", []migration{v1, other}) {
			t.Fatal("accepted", other)
		}
	}
	v1.Checksum++
	if new(manifest).acceptHistory("airedale", []migration{v1, v2}) {
		t.Fatal("accepted rewritten V1")
	}
	v1.Checksum, v1.Installer, v2.Installer = -196038191, "receiver_migrator", "receiver_migrator"
	if !new(manifest).acceptHistory("receiver", []migration{v1}) || new(manifest).acceptHistory("receiver", []migration{v1, v2}) {
		t.Fatal("receiver must stay at V1")
	}
}

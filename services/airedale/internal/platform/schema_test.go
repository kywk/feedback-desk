package platform

import (
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestReadinessWithoutManifest(t *testing.T) {
	path := t.TempDir() + "/absent.json"
	t.Setenv("DB_MANIFEST", path)
	if manifestPath() != path || serviceName != "airedale" {
		t.Fatal("incorrect service configuration")
	}
	w := httptest.NewRecorder()
	Readiness(nil).ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 503 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected uncached, sanitized refusal")
	}
}

// Run against a synthetic V1 installation called support_qa, as airedale_app.
func TestConfiguredReadiness(t *testing.T) {
	dsn := os.Getenv("AIREDALE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires an isolated support_qa database")
	}
	db, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal("cannot connect to synthetic database")
	}
	defer db.Close(t.Context())
	if os.Getenv("DB_MANIFEST") == "" {
		t.Setenv("DB_MANIFEST", "../../db/manifest.json")
	}
	file := t.TempDir() + "/database.json"
	t.Setenv("AIREDALE_DB_CONFIG", file)
	probe := Readiness(db)
	for _, tc := range []struct {
		config string
		status int
	}{
		{`{"database":"airedale"}`, 503},
		{`{"database":"support_qa"}`, 200},
		{`{"database":"other"}`, 503},
		{`{}`, 503},
	} {
		if err := os.WriteFile(file, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		if err := CheckSchema(t.Context(), db); (err == nil) != (tc.status == 200) {
			t.Fatalf("unexpected startup result for %s: %v", tc.config, err)
		}
		w := httptest.NewRecorder()
		probe.ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
		if w.Code != tc.status || w.Body.Len() != 0 {
			t.Fatalf("readiness for %s: got %d, want %d", tc.config, w.Code, tc.status)
		}
	}
}

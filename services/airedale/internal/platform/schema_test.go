package platform

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// Flyway computes CRC32 over the UTF-8 lines without line terminators.
// Only a live catalog comparison can verify the structural fingerprint.
func TestInitMigration(t *testing.T) {
	const dir = "../../db/migrations"
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "V1__init.sql" || !entries[0].Type().IsRegular() {
		t.Fatalf("expected a single regular V1__init.sql: %v, %v", entries, err)
	}
	file, err := os.Open(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	crc := crc32.NewIEEE()
	lines := bufio.NewScanner(file)
	for lines.Scan() {
		crc.Write(lines.Bytes())
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	path := "../../db/manifest.json"
	if os.Getenv("AIREDALE_SYNTHETIC") == "1" {
		path = manifestPath()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Database    string
		Checksum    *int32 `json:"flywayV1Checksum"`
		Fingerprint string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	digest, err := hex.DecodeString(manifest.Fingerprint)
	if err != nil || len(digest) != 32 || manifest.Database != serviceName || manifest.Checksum == nil || *manifest.Checksum != int32(crc.Sum32()) {
		t.Fatalf("expected trusted Airedale catalog manifest for V1 checksum %d", int32(crc.Sum32()))
	}
}

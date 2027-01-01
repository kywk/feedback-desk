package platform

import (
	"bytes"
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

// Run against a synthetic migrated installation called support_qa, as airedale_app.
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
	if err != nil || len(entries) < 1 || len(entries) > 2 {
		t.Fatalf("invalid migration set: %v, %v", entries, err)
	}
	var checksums [2]*int32
	for i, entry := range entries {
		if !entry.Type().IsRegular() || entry.Name() != []string{"V1__init.sql", "V2__duke.sql"}[i] {
			t.Fatalf("unexpected migration %s", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		crc := int32(crc32.ChecksumIEEE(bytes.ReplaceAll(bytes.ReplaceAll(data, []byte("\r"), nil), []byte("\n"), nil)))
		checksums[i] = &crc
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
		V2          *int32 `json:"flywayV2Checksum"`
		Fingerprint string `json:"sha256"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	digest, err := hex.DecodeString(manifest.Fingerprint)
	if err != nil || len(digest) != 32 || manifest.Database != serviceName ||
		manifest.Checksum == nil || *manifest.Checksum != *checksums[0] ||
		(manifest.V2 == nil) != (checksums[1] == nil) ||
		manifest.V2 != nil && *manifest.V2 != *checksums[1] {
		t.Fatalf("expected trusted Airedale catalog manifest for %v", entries)
	}
}

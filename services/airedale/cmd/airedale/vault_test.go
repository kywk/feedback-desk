package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestVaultStartup(t *testing.T) {
	app, err := pgxpool.ParseConfig("host=127.0.0.1 user=airedale_app dbname=synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if v, p, err := loadVault(t.Context(), app, "", ""); err != nil || v != nil || p != nil {
		t.Fatal("unexpected vault")
	}
	path := filepath.Join(t.TempDir(), "config")
	const reader = "host=127.0.0.1 user=airedale_vault dbname=synthetic"
	for _, test := range [][2]string{{path, ""}, {"", reader}, {path, "host=127.0.0.1 user=airedale_app dbname=synthetic"}, {path, reader + " dbname=other"}} {
		if _, _, err := loadVault(t.Context(), app, test[0], test[1]); err != invalidVault {
			t.Fatal("accepted unsafe configuration")
		}
	}
	const sample = `{"MAC":"AQ==","Keys":{"v1":"Ag=="}}`
	for _, raw := range []string{sample + "{}", `{"Pool":{},"Keys":{},"MAC":"AQ=="}`, "null", sample} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readVaultConfig(path); (err == nil) != (raw == sample) {
			t.Fatal("unexpected config decoding result")
		}
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := readVaultConfig(path); err == nil {
		t.Fatal("accepted public config")
	}
}

package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"airedale/internal/secrets"
	"github.com/jackc/pgx/v5/pgxpool"
)

var invalidVault = errors.New("vault configuration refused")

// Only the API process receives the separate reader credentials. A partial
// configuration must never fall back to the application role.
func loadVault(ctx context.Context, app *pgxpool.Config, path, dsn string) (*secrets.Vault, *pgxpool.Pool, error) {
	if path == "" && dsn == "" {
		return nil, nil, nil
	}
	reader, err := pgxpool.ParseConfig(dsn)
	if dsn == "" || err != nil || reader.ConnConfig.User != "airedale_vault" || !filepath.IsAbs(path) {
		return nil, nil, invalidVault
	}
	a, b := app.ConnConfig, reader.ConnConfig
	if a.Host != b.Host || a.Port != b.Port || a.Database != b.Database {
		return nil, nil, invalidVault
	}
	cfg, err := readVaultConfig(path)
	if err != nil {
		return nil, nil, invalidVault
	}
	cfg.Pool, err = pgxpool.NewWithConfig(ctx, reader)
	if err != nil {
		return nil, nil, invalidVault
	}
	vault, err := secrets.New(cfg)
	if err != nil {
		cfg.Pool.Close()
		return nil, nil, invalidVault
	}
	return vault, cfg.Pool, nil
}

func readVaultConfig(path string) (secrets.Config, error) {
	var cfg secrets.Config
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return cfg, invalidVault
	}
	f, err := os.Open(path)
	if err != nil {
		return cfg, invalidVault
	}
	defer f.Close()
	opened, err := f.Stat()
	const maxSize = 1 << 20
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm()&0077 != 0 || opened.Size() > maxSize {
		return cfg, invalidVault
	}
	r := io.LimitedReader{R: f, N: maxSize + 1}
	dec := json.NewDecoder(&r)
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || r.N == 0 || cfg.Keys == nil || cfg.MAC == nil {
		return secrets.Config{}, invalidVault
	}
	return cfg, nil
}

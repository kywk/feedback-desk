package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"collie/internal/observability"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if !run() {
		fmt.Fprintln(os.Stderr, "health check unavailable")
		os.Exit(1)
	}
}

func run() bool {
	dsn := os.Getenv("DATABASE_URL")
	if len(os.Args) != 1 || dsn == "" {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 512))
	if err != nil || len(raw) == 512 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return false
	}
	defer pool.Close()
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if dbcheck.Verify(ctx, pool, "collie", manifest) != nil {
		return false
	}
	report, err := observability.Snapshot(ctx, pool, os.Getenv("COLLIE_ORG_ID"), os.Getenv("COLLIE_WORKSPACE_ID"), strings.TrimSpace(string(raw)))
	if err != nil {
		return false
	}
	_, err = os.Stdout.Write(append(report, '\n'))
	return err == nil
}

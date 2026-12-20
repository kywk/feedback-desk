package main

import (
	"collie/internal/identity"
	"context"
	"dbcheck"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	url := os.Getenv("COLLIE_DATABASE_URL")
	info, e := os.Stdin.Stat()
	if e != nil || info.Mode()&os.ModeCharDevice != 0 || len(os.Args) != 3 || os.Args[1] != "bootstrap" || url == "" {
		fmt.Fprintln(os.Stderr, "usage: COLLIE_DATABASE_URL=... collie-admin bootstrap LOGIN < password-file")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	b, e := io.ReadAll(io.LimitReader(os.Stdin, 4099))
	if e == nil {
		pool, err := pgxpool.New(ctx, url)
		if err == nil {
			defer pool.Close()
			manifest := os.Getenv("DB_MANIFEST")
			if manifest == "" {
				manifest = "db/manifest.json"
			}
			if dbcheck.Verify(ctx, pool, "collie", manifest) != nil {
				fmt.Fprintln(os.Stderr, "database verification failed")
				os.Exit(1)
			}
			org, err := identity.Bootstrap(ctx, pool, os.Args[2], strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"))
			if err == nil {
				fmt.Println(org)
				return
			}
		}
	}
	fmt.Fprintln(os.Stderr, "bootstrap failed or already initialized")
	os.Exit(1)
}

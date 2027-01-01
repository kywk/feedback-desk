package main

import (
	"context"
	"dbcheck"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
)

func main() {
	if err := run(os.Args[1:], os.Getenv("DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, dsn string) error {
	if len(args) != 3 || (args[0] != "snapshot" && args[0] != "verify") || args[2] == "" {
		return errors.New("usage: dbcheck [snapshot|verify] <db> <manifest>")
	}
	if dsn == "" {
		return errors.New("DATABASE_URL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return errors.New("database connection failed")
	}
	defer conn.Close(ctx)
	if args[0] == "snapshot" {
		return dbcheck.Snapshot(ctx, conn, args[1], args[2])
	}
	return dbcheck.VerifyMigration(ctx, conn, args[1], args[2])
}

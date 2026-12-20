package main

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"time"

	"collie/internal/inspection"
	"collie/internal/source"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if !run(os.Args[1:]) {
		os.Stderr.WriteString("inspection denied\n")
		os.Exit(1)
	}
}

func run(args []string) bool {
	if len(args) < 7 || os.Getenv("DATABASE_URL") == "" || os.Getenv("COLLIE_REPOSITORY_ROOT") == "" {
		return false
	}
	version, e := strconv.ParseInt(args[4], 10, 32)
	if e != nil {
		return false
	}
	q := inspection.Request{Ticket: args[0], Version: args[1], Policy: args[2], Repository: args[3], RuleVersion: version, BaseCommit: args[5], Paths: args[6:]}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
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
	pins, e := inspection.Issue(ctx, source.Scope{Pool: pool, Org: os.Getenv("COLLIE_ORG_ID"), Workspace: os.Getenv("COLLIE_WORKSPACE_ID"), User: os.Getenv("COLLIE_WORKER_USER")}, q)
	return e == nil && json.NewEncoder(os.Stdout).Encode(pins) == nil
}

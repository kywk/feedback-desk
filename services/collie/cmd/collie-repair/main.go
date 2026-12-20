// collie-repair consumes one trusted deployment notification.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"collie/internal/repair"
	"collie/internal/repairworker"
	"collie/internal/source"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if err := run(); err != nil {
		log.Fatal("repair unavailable or requires reconciliation")
	}
}
func run() error {
	mode := os.Getenv("COLLIE_REPAIR_MODE")
	if mode == "review" && (os.Getenv("COLLIE_REPAIR_ROOT") == "" || os.Getenv("COLLIE_REPAIR_CONFIG") == "") {
		return repair.ErrStopped
	}
	if mode != "review" && mode != "recover" && mode != "execute" {
		return repair.ErrStopped
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("missing database")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if err = dbcheck.Verify(ctx, pool, "collie", manifest); err != nil {
		return err
	}
	scope := source.Scope{Pool: pool, Org: os.Getenv("COLLIE_ORG_ID"), Workspace: os.Getenv("COLLIE_WORKSPACE_ID"), User: os.Getenv("COLLIE_WORKER_USER")}
	return dispatch(ctx, scope, mode)
}

func dispatch(ctx context.Context, scope source.Scope, mode string) error {
	config := os.Getenv("COLLIE_REPAIR_CONFIG")
	if mode == "review" {
		return repairworker.RunReview(ctx, scope, config, os.Getenv("COLLIE_REPAIR_ROOT"))
	}
	if mode == "recover" {
		return repairworker.Run(ctx, scope, config, mode, nil, nil)
	}
	a, err := repairworker.NewSandbox(scope, os.Getenv("COLLIE_REPAIR_ROOT"))
	if err != nil {
		return err
	}
	return repairworker.Run(ctx, scope, config, mode, a, a)
}

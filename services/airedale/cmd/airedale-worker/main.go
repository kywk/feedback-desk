// Command airedale-worker reconciles and executes PM and engineering work in one workspace.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"airedale/internal/automation"
	"airedale/internal/delivery"
	"airedale/internal/platform"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var scope platform.Scope
	if os.Getenv("DATABASE_URL") == "" || scope.OrganizationID.Scan(os.Getenv("AIREDALE_ORGANIZATION_ID")) != nil ||
		scope.WorkspaceID.Scan(os.Getenv("AIREDALE_WORKSPACE_ID")) != nil {
		log.Fatal("DATABASE_URL, AIREDALE_ORGANIZATION_ID and AIREDALE_WORKSPACE_ID required")
	}
	scope.UserID = platform.NewID()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer pool.Close()
	startup, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = platform.CheckSchema(startup, pool)
	cancel()
	if err != nil {
		log.Fatal("database verification failed")
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		if err := automation.Sweep(ctx, pool, scope); err != nil && ctx.Err() == nil {
			log.Print("workspace reconciliation failed")
		}
		if err := automation.RunPM(ctx, pool, scope); err != nil && ctx.Err() == nil {
			log.Print("PM processing failed")
		}
		if err := automation.RunEngineering(ctx, pool, scope); err != nil && ctx.Err() == nil {
			log.Print("engineering processing failed")
		}
		if err := delivery.Run(ctx, pool, scope); err != nil && ctx.Err() == nil {
			log.Print("repair delivery blocked")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

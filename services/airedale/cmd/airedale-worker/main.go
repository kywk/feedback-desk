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
	"airedale/internal/sourcesync"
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
	syncOnly := os.Getenv("AIREDALE_SOURCE_SYNC") == "1"
	if syncOnly {
		vault, reader, err := loadVault(ctx, pool.Config(), os.Getenv("AIREDALE_VAULT_CONFIG_FILE"), os.Getenv("AIREDALE_VAULT_DATABASE_URL"))
		if err != nil || vault == nil {
			log.Fatal("source synchronization requires a dedicated vault reader")
		}
		defer reader.Close()
		for {
			if err := sourcesync.Run(ctx, pool, scope, vault); err != nil && ctx.Err() == nil {
				log.Print("source synchronization incomplete")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(15 * time.Second):
			}
		}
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

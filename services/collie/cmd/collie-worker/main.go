// collie-worker drains the V1 comment outbox and optionally consumes a
// configured source changes page. Analysis execution belongs to R7.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"collie/internal/intake"
	"collie/internal/integration/airedale"
	"collie/internal/queue"
	"collie/internal/source"
	"dbcheck"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func required(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatal(key + " required")
	}
	return v
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	pool, e := pgxpool.New(ctx, required("DATABASE_URL"))
	if e != nil {
		log.Fatal("invalid database configuration")
	}
	defer pool.Close()
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if dbcheck.Verify(ctx, pool, "collie", manifest) != nil {
		log.Fatal("database verification failed")
	}
	scope := source.Scope{Pool: pool, Org: required("COLLIE_ORG_ID"), Workspace: required("COLLIE_WORKSPACE_ID"), User: required("COLLIE_WORKER_USER")}
	for _, v := range []string{scope.Org, scope.Workspace, scope.User} {
		if uuid.Validate(v) != nil {
			log.Fatal("invalid worker scope")
		}
	}
	adapter := airedale.Reader{Origin: required("COLLIE_AIREDALE_ORIGIN"), TokenDir: required("COLLIE_AIREDALE_TOKEN_DIR")}
	q := queue.Store{Scope: scope, TTL: 30 * time.Second, MaxAttempts: 5}
	sync := intake.Sync{Scope: scope, Reader: adapter, Binding: os.Getenv("COLLIE_BINDING_ID")}
	for ctx.Err() == nil {
		if err := q.Deliver(ctx, adapter); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			log.Print("comment delivery pending or blocked")
		}
		if sync.Binding != "" {
			if err := sync.Due(ctx); err != nil {
				log.Print("source sync pending or blocked")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

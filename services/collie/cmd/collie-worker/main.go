// collie-worker drains the V1 comment outbox and optionally consumes a
// configured source changes page. Analysis is opt-in.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"collie/internal/analysisworker"
	"collie/internal/intake"
	"collie/internal/integration/airedale"
	"collie/internal/native"
	"collie/internal/queue"
	"collie/internal/resolutionconfig"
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
	adapter := airedale.Reader{Origin: os.Getenv("COLLIE_AIREDALE_ORIGIN"), TokenDir: os.Getenv("COLLIE_AIREDALE_TOKEN_DIR")}
	var writer source.Writer
	if adapter.Origin != "" {
		writer = adapter
	}
	q := queue.Store{Scope: scope, Reader: writer, Limit: 1, TTL: 30 * time.Second, MaxAttempts: 5}
	sync := intake.Sync{Scope: scope, Reader: adapter, Binding: os.Getenv("COLLIE_BINDING_ID")}
	if (adapter.Origin == "") != (adapter.TokenDir == "") || sync.Binding != "" && adapter.Origin == "" {
		log.Fatal("incomplete Airedale configuration")
	}
	path := os.Getenv("COLLIE_ANALYSIS_CONFIG")
	if path != "" {
		if file := os.Getenv("COLLIE_NATIVE_CONFIG"); file != "" {
			reader, err := native.New(scope, file, writer)
			if err != nil {
				log.Fatal("invalid native configuration")
			}
			q.Reader = reader.Analysis()
		}
		worker, err := analysisworker.New(ctx, q, writer, path)
		if err != nil {
			log.Fatal("invalid analysis configuration or principal")
		}
		worker.AuthorizeComparison, err = resolutionconfig.ComparisonFromEnv()
		if err != nil {
			log.Fatal("invalid comparison authorization configuration")
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			runSources(ctx, sync, nil, adapter)
		}()
		err = worker.Run(ctx)
		cancel()
		<-done
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Fatal("analysis worker stopped")
		}
		return
	}
	runSources(ctx, sync, &q, adapter)
}

func runSources(ctx context.Context, sync intake.Sync, q *queue.Store, adapter airedale.Reader) {
	for ctx.Err() == nil {
		if q != nil && adapter.Origin != "" {
			if err := q.Deliver(ctx, adapter); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				log.Print("comment delivery pending or blocked")
			}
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

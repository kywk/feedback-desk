package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"collie/internal/source"
	"collie/internal/source/worker"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if run() != nil {
		log.Fatal("native worker operation failed")
	}
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if os.Getenv("DATABASE_URL") == "" {
		return source.Hidden
	}
	pool, e := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if e != nil {
		return e
	}
	defer pool.Close()
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if e = dbcheck.Verify(ctx, pool, "collie", manifest); e != nil {
		return e
	}
	s := source.Scope{Pool: pool, Org: os.Getenv("COLLIE_ORG_ID"), Workspace: os.Getenv("COLLIE_WORKSPACE_ID"), User: os.Getenv("COLLIE_WORKER_USER")}
	w, e := worker.New(s, os.Getenv("COLLIE_NATIVE_CONFIG"))
	if e != nil {
		return e
	}
	if len(os.Args) > 1 {
		if len(os.Args) != 3 || os.Args[1] != "write" {
			return source.Hidden
		}
		ctx, stop := context.WithTimeout(ctx, 90*time.Second)
		defer stop()
		state, e := w.Write(ctx, os.Args[2])
		if state != "" {
			log.Print(state)
		}
		return e
	}
	if !w.Direct() {
		w.Run(ctx)
		return nil
	}
	addr, cert, key := os.Getenv("COLLIE_NATIVE_ADDR"), os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")
	if addr == "" || cert == "" || key == "" {
		return source.Hidden
	}
	srv := http.Server{Addr: addr, Handler: w, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: time.Minute, ErrorLog: log.New(io.Discard, "", 0)}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServeTLS(cert, key); cancel() }()
	w.Run(ctx)
	stop, finish := context.WithTimeout(context.Background(), 15*time.Second)
	defer finish()
	if e = srv.Shutdown(stop); e != nil {
		return e
	}
	if e = <-done; errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}

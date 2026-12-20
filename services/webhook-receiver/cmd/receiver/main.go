package main

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"log"
	"net/http"
	"os"
	"time"
	"webhook-receiver/internal/platform"
	"webhook-receiver/internal/relay"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	pool, e := pgxpool.New(ctx, dsn)
	if dsn == "" || e != nil || platform.CheckSchema(ctx, pool) != nil {
		log.Fatal("receiver database unavailable")
	}
	defer pool.Close()
	var routes []relay.Route
	b, e := os.ReadFile(os.Getenv("RECEIVER_ROUTES"))
	if e != nil || json.Unmarshal(b, &routes) != nil {
		log.Fatal("invalid route file")
	}
	handler, e := relay.New(pool, routes)
	if e != nil {
		log.Fatal("invalid routes")
	}
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", platform.Readiness(pool))
	mux.Handle("/", handler)
	addr := os.Getenv("RECEIVER_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8443"
	}
	srv := http.Server{Addr: addr, Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	if srv.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")) != nil {
		log.Fatal("receiver stopped")
	}
}

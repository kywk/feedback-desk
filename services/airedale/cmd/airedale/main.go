// Command airedale serves the unified API or initializes an empty installation.
package main

import (
	"airedale/internal/api"
	"airedale/internal/telemetry"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatal("invalid database configuration")
	}
	defer pool.Close()
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || os.Args[1] != "bootstrap" {
			log.Fatal("usage: airedale [bootstrap]")
		}
		dec := json.NewDecoder(io.LimitReader(os.Stdin, 1<<20))
		dec.DisallowUnknownFields()
		var setup api.Setup
		if dec.Decode(&setup) != nil || dec.Decode(new(any)) != io.EOF {
			log.Fatal("invalid bootstrap input")
		}
		result, err := api.Bootstrap(ctx, pool, setup)
		if err != nil {
			log.Fatal("bootstrap refused")
		}
		json.NewEncoder(os.Stdout).Encode(result)
		return
	}
	vault, reader, err := loadVault(ctx, pool.Config(), os.Getenv("AIREDALE_VAULT_CONFIG_FILE"), os.Getenv("AIREDALE_VAULT_DATABASE_URL"))
	if err != nil {
		log.Fatal("vault configuration refused")
	}
	if reader != nil {
		defer reader.Close()
	}
	handler, err := api.NewWithVault(ctx, pool, vault)
	if err != nil {
		log.Fatal("database verification failed")
	}
	addr := os.Getenv("AIREDALE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := http.Server{Addr: addr, Handler: api.WithDirect(handler, pool, vault), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	telemetry.Instrument(&server)
	retention, err := parseRetention(os.Getenv("AIREDALE_RETENTION_WORKSPACE_ID"), os.Getenv("AIREDALE_RETENTION_SESSION_FILE"))
	if err != nil {
		log.Fatal(err)
	}
	if retention != nil {
		go retention.run(context.Background(), pool)
	}
	scopes, err := parseSchedule(os.Getenv("AIREDALE_SCHEDULE_WORKSPACES"))
	if err != nil {
		log.Fatal(err)
	}
	if len(scopes) == 0 {
		log.Print("AIREDALE_SCHEDULE_WORKSPACES unset: run scans, reminders and notification dispatch disabled")
	} else {
		// Recover each configured tenant before accepting any HTTP writes.
		for _, s := range scopes {
			if err := api.ScanRuns(ctx, pool, s.org, s.ws, time.Time{}, true); err != nil {
				log.Fatal("initial run reconciliation failed")
			}
		}
		go schedule(context.Background(), pool, scopes)
	}
	if cert, key := os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY"); cert != "" || key != "" {
		if cert == "" || key == "" {
			log.Fatal("TLS_CERT and TLS_KEY must be provided together")
		}
		log.Fatal(server.ListenAndServeTLS(cert, key))
	}
	log.Fatal(server.ListenAndServe())
}

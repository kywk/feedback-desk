package app

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"collie/internal/agents"
	"collie/internal/config"
)

// SchemaCheck returns nil only for a compatible, successfully migrated schema.
// It must honor cancellation and may be called concurrently by probes and workers.
type SchemaCheck func(context.Context, *sql.DB) error

type gate struct {
	db    *sql.DB
	check SchemaCheck
}

func (g gate) reason(ctx context.Context) string {
	if g.check == nil || g.db == nil {
		return "schema_check_unconfigured"
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := g.check(ctx, g.db); err != nil || ctx.Err() != nil {
		return "schema_check_failed"
	}
	return ""
}

func (g gate) probes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if reason := g.reason(r.Context()); reason != "" {
			http.Error(w, reason, http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}

func (g gate) worker(ctx context.Context, log *slog.Logger, bindings []agents.Recovery) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	previous := "unknown"
	for ctx.Err() == nil {
		reason := g.reason(ctx)
		if reason != previous {
			if reason != "" {
				log.Warn("worker blocked", "reason", reason)
			} else if len(bindings) == 0 {
				log.Info("worker idle")
			} else {
				log.Info("worker recovering")
			}
			previous = reason
		}
		if reason == "" {
			for _, binding := range bindings {
				if err := binding.ReplayPending(ctx); err != nil && ctx.Err() == nil {
					log.Warn("agent recovery deferred")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func Run(ctx context.Context, cfg config.Config, db *sql.DB, check SchemaCheck, log *slog.Logger, bindings ...agents.Recovery) error {
	for _, binding := range bindings {
		if cfg.Mode == config.Serve || !binding.Valid(db) {
			return errors.New("invalid worker recovery binding")
		}
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	g := gate{db, check}
	srv := &http.Server{Handler: g.probes(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}
	log.Info("starting", "mode", cfg.Mode, "sources", "disabled", "recovery_bindings", len(bindings), "schema_check_configured", check != nil)
	if cfg.Mode == config.Worker || cfg.Mode == config.All {
		done := make(chan struct{})
		go func() { defer close(done); g.worker(ctx, log, bindings) }()
		defer func() { cancel(); <-done }()
	}
	result := make(chan error, 1)
	go func() { result <- srv.Serve(ln) }()
	select {
	case err := <-result:
		srv.Close()
		return err
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := srv.Shutdown(shutdown); err != nil {
			srv.Close()
			return err
		}
		if err := <-result; err != http.ErrServerClosed {
			return err
		}
		return nil
	}
}

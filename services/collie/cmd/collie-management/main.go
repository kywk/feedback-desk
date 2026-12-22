package main

import (
	"collie/internal/telemetry"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"collie/internal/agentadmin"
	"collie/internal/analysisapi"
	"collie/internal/identity"
	"collie/internal/integration/airedale"
	"collie/internal/native"
	"collie/internal/platform"
	"collie/internal/repository"
	"collie/internal/resolution"
	"collie/internal/resolutionconfig"
	"collie/internal/retention"
	"collie/internal/secrets"
	"collie/internal/source"
	"collie/internal/template"
	"collie/internal/ticket"
	"collie/internal/workflow"
	"collie/internal/workspace"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
	manifest := os.Getenv("DB_MANIFEST")
	if manifest == "" {
		manifest = "db/manifest.json"
	}
	if len(os.Args) > 1 {
		if dbcheck.Verify(ctx, pool, "collie", manifest) != nil {
			log.Fatal("database verification failed")
		}
		reader, err := sourceReader(pool)
		if err != nil {
			log.Fatal("source configuration invalid")
		}
		job, stop := context.WithTimeout(context.Background(), 5*time.Minute)
		defer stop()
		cfg, err := resolutionconfig.FromEnv(pool, reader)
		if err != nil || runConfigured(job, pool, cfg, os.Args[1:]) != nil {
			log.Fatal("R9 operation incomplete")
		}
		return
	}
	mux, err := managementMux(ctx, pool, manifest)
	if err != nil {
		log.Fatal("database or source configuration invalid")
	}
	addr := os.Getenv("COLLIE_MANAGEMENT_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	server := http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	telemetry.Instrument(&server)
	if raw := os.Getenv("COLLIE_RETENTION_INTERVAL"); raw != "" {
		interval, e := time.ParseDuration(raw)
		org, ws, user := os.Getenv("COLLIE_ORG_ID"), os.Getenv("COLLIE_WORKSPACE_ID"), os.Getenv("COLLIE_RETENTION_USER")
		if e != nil || interval < time.Minute || org == "" || ws == "" || user == "" {
			log.Fatal("invalid retention schedule")
		}
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for range ticker.C {
				job, stop := context.WithTimeout(context.Background(), time.Minute)
				err := retention.RunScheduled(job, pool, org, ws, user)
				stop()
				if err != nil {
					log.Print("retention pass failed")
				}
			}
		}()
	}
	log.Fatal(server.ListenAndServe())
}

func managementMux(ctx context.Context, pool *pgxpool.Pool, manifest string) (*http.ServeMux, error) {
	if err := dbcheck.Verify(ctx, pool, "collie", manifest); err != nil {
		return nil, err
	}
	reader, err := sourceReader(pool)
	if err != nil {
		return nil, err
	}
	mux := managementRoutes(pool, reader)
	if mux == nil {
		return nil, source.Hidden
	}
	return mux, nil
}
func airedaleReader() airedale.Reader {
	return airedale.Reader{Origin: os.Getenv("COLLIE_AIREDALE_ORIGIN"), TokenDir: os.Getenv("COLLIE_AIREDALE_TOKEN_DIR")}
}
func sourceReader(pool *pgxpool.Pool) (source.Reader, error) {
	var reader source.Reader = airedaleReader()
	if path := os.Getenv("COLLIE_NATIVE_CONFIG"); path != "" {
		s := source.Scope{Pool: pool, Org: os.Getenv("COLLIE_ORG_ID"), Workspace: os.Getenv("COLLIE_WORKSPACE_ID"), User: os.Getenv("COLLIE_WORKER_USER")}
		r, err := native.New(s, path, reader)
		if err != nil {
			return nil, err
		}
		reader = r
	}
	return reader, nil
}

func managementRoutes(pool *pgxpool.Pool, reader source.Reader) *http.ServeMux {
	r, err := resolutionconfig.FromEnv(pool, reader)
	if err != nil {
		return nil
	}
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", platform.Readiness(pool))
	identity.Register(mux, pool)
	cfg := ticket.Config{
		Origin:    os.Getenv("COLLIE_PUBLIC_ORIGIN"),
		UploadDir: os.Getenv("COLLIE_UPLOAD_DIR"),
		Reader:    reader,
	}
	var pins workflow.Pins
	if raw := os.Getenv("COLLIE_REVIEW_PROOFS"); raw != "" {
		if json.Unmarshal([]byte(raw), &pins) != nil {
			log.Print("invalid COLLIE_REVIEW_PROOFS, reviews disabled")
		} else if len(pins) > 0 {
			cfg.Reviews = pins.Reviews()
		}
	}
	if pool != nil {
		cfg.Lifecycle = resolution.Register(mux, pool, r)
	}
	ticket.Register(mux, pool, cfg)
	analysisapi.Register(mux, pool, cfg)
	repository.Register(mux, pool, cfg)
	workspace.Register(mux, pool)
	services := agentadmin.Services{Reader: reader}
	pullFile := os.Getenv("COLLIE_TRIAL_PULL")
	if pullFile != "" && os.Getenv("COLLIE_AGENT_SERVICES") == "" {
		return nil
	}
	if file := os.Getenv("COLLIE_AGENT_SERVICES"); file != "" {
		integration, e := agentadmin.Load(pool, file)
		if e != nil {
			return nil
		}
		if pullFile != "" {
			if err := registerTrialPull(mux, pool, integration, pullFile); err != nil {
				return nil
			}
		}
		services.Discovery, services.Trials = integration, integration
		integration.Schedule(context.Background(), func() { log.Print("agent catalog refresh incomplete") })
	}
	agentadmin.RegisterServices(mux, pool, services)
	retention.Register(mux, pool)
	template.Register(mux, pool)
	workspace.RegisterConnections(mux, pool)
	secrets.Register(mux, pool)
	return mux
}

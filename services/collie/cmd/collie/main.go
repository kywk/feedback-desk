package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"collie/internal/app"
	"collie/internal/config"
	"collie/internal/platform"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, slog.New(slog.NewJSONHandler(os.Stderr, nil))))
}

func run(args []string, getenv func(string) string, log *slog.Logger) int {
	cfg, err := config.Load(args, getenv)
	if err != nil {
		log.Error(err.Error())
		return 2
	}
	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		log.Error("database initialization failed")
		return 1
	}
	defer db.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, cfg, db, platform.CheckSchema, log); err != nil {
		log.Error("service failed", "mode", cfg.Mode)
		return 1
	}
	return 0
}

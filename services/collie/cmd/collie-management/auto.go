package main

import (
	"context"
	"os"

	"collie/internal/platform"
	"collie/internal/resolution"
	"collie/internal/resolutionconfig"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5/pgxpool"
)

func runConfigured(ctx context.Context, pool *pgxpool.Pool, c resolution.Config, args []string) error {
	if len(args) != 2 || (args[0] != "verification-stop" && args[0] != "verification-resume") {
		return runWorker(ctx, pool, c, args)
	}
	var s platform.Scope
	if s.OrganizationID.Scan(os.Getenv("COLLIE_ORG_ID")) != nil || s.WorkspaceID.Scan(os.Getenv("COLLIE_WORKSPACE_ID")) != nil || s.UserID.Scan(os.Getenv("COLLIE_WORKER_USER")) != nil {
		return v.ErrDenied
	}
	if args[0] == "verification-resume" {
		return c.ResumeVerification(ctx, pool, s, args[1])
	}
	return resolutionconfig.Stop(ctx, pool, c, s, args[1])
}

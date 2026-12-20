package main

import (
	"context"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestManagementStartup(t *testing.T) {
	ctx := context.Background()
	if mux, e := managementMux(ctx, nil, ""); e == nil || mux != nil {
		t.Fatal("missing manifest allowed startup")
	}
	dsn := os.Getenv("T04_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated T04_TEST_DATABASE_URL")
	}
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal("invalid test pool")
	}
	defer pool.Close()
	t.Setenv("DB_MANIFEST", "../../db/manifest.json")
	mux, e := managementMux(ctx, pool, os.Getenv("DB_MANIFEST"))
	if e != nil {
		t.Fatal(e)
	}
	out := httptest.NewRecorder()
	mux.ServeHTTP(out, httptest.NewRequest("GET", "/readyz", nil))
	if out.Code != 200 {
		t.Fatal("readiness failed")
	}
	out = httptest.NewRecorder()
	mux.ServeHTTP(out, httptest.NewRequest("GET", "/api/v1/organizations", nil))
	if out.Code != 401 {
		t.Fatalf("missing authentication got %d", out.Code)
	}
}

func TestAgentManagementRoutes(t *testing.T) {
	mux := managementRoutes(nil)
	for method, path := range map[string]string{
		"GET":    "/api/v1/workspaces/w/agents",
		"POST":   "/api/v1/agent-pairings/exchange",
		"DELETE": "/api/v1/workspaces/w/agent-instances/i",
	} {
		if _, pattern := mux.Handler(httptest.NewRequest(method, path, nil)); pattern == "" {
			t.Fatal("missing route", path)
		}
	}
}

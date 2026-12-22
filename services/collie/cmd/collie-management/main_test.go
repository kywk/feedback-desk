package main

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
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
	t.Setenv("COLLIE_AGENT_SERVICES", t.TempDir()+"/missing")
	if managementRoutes(nil, nil) != nil {
		t.Fatal("invalid configured service accepted")
	}
	t.Setenv("COLLIE_AGENT_SERVICES", "")
	mux := managementRoutes(nil, nil)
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

func TestAnalysisRoutes(t *testing.T) {
	mux := managementRoutes(nil, nil)
	for _, path := range []string{"GET /analysis-policy", "PUT /analysis-policy", "GET /tickets/t/analysis"} {
		method, suffix, _ := strings.Cut(path, " ")
		if _, pattern := mux.Handler(httptest.NewRequest(method, "/api/v1/workspaces/w"+suffix, nil)); pattern == "" {
			t.Fatal(path)
		}
	}
}

func TestResolutionRoutes(t *testing.T) {
	mux := managementRoutes(&pgxpool.Pool{}, nil)
	for _, op := range []string{"resolution", "case-links", "verifications", "invitations"} {
		method := "POST"
		if op == "resolution" {
			method = "GET"
		}
		path := "/api/v1/workspaces/w/tickets/t/" + op
		if _, pattern := mux.Handler(httptest.NewRequest(method, path, nil)); pattern != method+" /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/"+op {
			t.Fatal("missing resolution route", op)
		}
	}
}

func TestRetentionRoutes(t *testing.T) {
	mux := managementRoutes(nil, nil)
	for _, route := range []string{"GET ", "PUT /policy", "PUT /organization-policy", "PUT /hold", "POST /preview", "POST /execute"} {
		method, path, _ := strings.Cut(route, " ")
		_, pattern := mux.Handler(httptest.NewRequest(method, "/api/v1/workspaces/w/retention"+path, nil))
		if pattern != method+" /api/v1/workspaces/{workspaceId}/retention"+path {
			t.Fatal(route)
		}
	}
}

package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"collie/internal/adapters"
	"collie/internal/config"
	"collie/internal/platform"
	"collie/internal/queue"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestProbes(t *testing.T) {
	g := gate{db: &sql.DB{}}
	probe := func(path string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		g.probes().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want || strings.Contains(w.Body.String(), "sensitive") {
			t.Fatalf("%s status %d or unsafe response", path, w.Code)
		}
	}
	probe("/readyz", 503)
	calls := 0
	var failure error = errors.New("sensitive")
	g.check = func(ctx context.Context, db *sql.DB) error {
		calls++
		if _, ok := ctx.Deadline(); !ok || db != g.db {
			t.Fatal("missing deadline or database")
		}
		return failure
	}
	probe("/healthz", 200)
	if calls != 0 {
		t.Fatal("liveness checked database")
	}
	probe("/readyz", 503)
	failure = nil
	probe("/readyz", 200)
	failure = errors.New("incompatible")
	probe("/readyz", 503)
}

func TestModesWithoutSources(t *testing.T) {
	for _, mode := range []string{"serve", "worker", "all"} {
		t.Run(mode, func(t *testing.T) {
			cfg, err := config.Load([]string{mode}, func(k string) string {
				if k == "COLLIE_DATABASE_URL" {
					return "postgres://sensitive@localhost/test"
				}
				return ""
			})
			if err != nil || string(cfg.Mode) != mode || cfg.Addr != ":8080" {
				t.Fatal("invalid defaults")
			}
			cfg.Addr = "127.0.0.1:0"
			var out bytes.Buffer
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			check := func(context.Context, *sql.DB) error { cancel(); return errors.New("sensitive") }
			if cfg.Mode == config.Serve {
				cancel()
			}
			if err := Run(ctx, cfg, &sql.DB{}, check, slog.New(slog.NewJSONHandler(&out, nil))); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out.String(), "sensitive") || !strings.Contains(out.String(), `"sources":"disabled"`) || strings.Contains(out.String(), "worker blocked") != (mode != "serve") {
				t.Fatal("unexpected worker state or unsafe log")
			}
		})
	}
}

// TestSchemaGate runs against the isolated fixtures created by test/schema/run.sh.
func TestSchemaGate(t *testing.T) {
	state := os.Getenv("COLLIE_TEST_GATE")
	if state == "" {
		t.Skip("run bash test/schema/run.sh")
	}
	db, err := sql.Open("pgx", "")
	if err != nil || db.PingContext(t.Context()) != nil {
		t.Fatal("cannot connect to isolated database")
	}
	defer db.Close()
	g := gate{db: db, check: platform.CheckSchema}
	w := httptest.NewRecorder()
	g.probes().ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if state == "pass" {
		if w.Code != 200 {
			t.Fatal("valid installation not ready")
		}
		return
	}
	if state != "fail" || w.Code != 503 || w.Body.String() != "schema_check_failed\n" {
		t.Fatal("expected sanitized readiness failure")
	}
	c := adapters.Connection{Scope: adapters.Scope{OrganizationID: "qa", ProjectID: "p", SourceInstance: "a"}, ID: "a", ServiceAccountID: "bot"}
	_, err = queue.Claim(t.Context(), db, c, "probe", time.Minute)
	if err == nil || errors.Is(err, sql.ErrNoRows) {
		t.Fatal("worker was not blocked")
	}
}

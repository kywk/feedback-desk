package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"collie/internal/config"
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

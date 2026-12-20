package telemetry

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestLocalTrace(t *testing.T) {
	var c counters
	var out bytes.Buffer
	var sc trace.SpanContext
	handler := c.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc = trace.SpanContextFromContext(r.Context())
		w.WriteHeader(403)
	}), &out)
	req := httptest.NewRequest("PRIVATE", "/PRIVATE?q=PRIVATE", strings.NewReader("PRIVATE"))
	req.Header.Set("Authorization", "PRIVATE")
	req.Header.Set("X-Request-ID", "PRIVATE")
	req.Header.Set("X-Trace-ID", "PRIVATE")
	req.Header.Set("traceparent", "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb-01")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var row map[string]any
	if json.Unmarshal(out.Bytes(), &row) != nil || strings.Contains(out.String(), "PRIVATE") || len(row) != 7 || row["status"] != float64(403) {
		t.Fatal(out.String())
	}
	if !sc.IsValid() || sc.IsRemote() || sc.TraceID().String() == strings.Repeat("a", 32) || row["trace_id"] != sc.TraceID().String() || row["span_id"] != sc.SpanID().String() || row["trace_id"] != w.Header().Get("X-Trace-ID") || row["request_id"] != w.Header().Get("X-Request-ID") || w.Header().Get("X-Request-ID") == "" {
		t.Fatal("trace mismatch")
	}
	m := httptest.NewRecorder()
	c.scrape(m, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(m.Body.String(), `http_requests_total{status_class="4xx"} 1`) || strings.Count(m.Body.String(), "\n") != 6 || strings.Contains(m.Body.String(), "PRIVATE") {
		t.Fatal(m.Body.String())
	}
}

func TestPrivateMetrics(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:9464", ":9464", "192.0.2.1:9464", "localhost:9464", "10.0.0.1:8080"} {
		if internal(addr) {
			t.Fatal(addr)
		}
	}
	if !internal("10.0.0.1:9464") {
		t.Fatal("private address rejected")
	}
	t.Setenv("METRICS_ADDR", "")
	srv := http.Server{Handler: http.NotFoundHandler()}
	Instrument(&srv)
	w := httptest.NewRecorder()
	srv.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	if w.Code != 404 || w.Header().Get("X-Trace-ID") == "" {
		t.Fatal("public mux changed")
	}
}

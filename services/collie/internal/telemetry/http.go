// Package telemetry records local HTTP requests without trusting caller metadata.
package telemetry

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/trace"
)

const service = "collie-management"

type counters struct {
	requests [5]atomic.Uint64
}

// Instrument wraps the primary HTTP server and starts optional private metrics.
func Instrument(server *http.Server) {
	var counts counters
	if addr := os.Getenv("METRICS_ADDR"); addr != "" {
		if !internal(addr) {
			log.Fatal("invalid METRICS_ADDR")
		}
		listener, err := net.Listen("tcp4", addr)
		if err != nil {
			log.Fatal("metrics listener unavailable")
		}
		metrics := http.Server{
			Handler:      http.HandlerFunc(counts.scrape),
			ReadTimeout:  5 * time.Second,
			WriteTimeout: 5 * time.Second,
			IdleTimeout:  30 * time.Second,
			ErrorLog:     log.New(io.Discard, "", 0),
		}
		go func() {
			if err := metrics.Serve(listener); err != http.ErrServerClosed {
				log.Fatal("metrics stopped")
			}
		}()
	}
	// net/http panic and TLS diagnostics can include peer data.
	server.ErrorLog = log.New(io.Discard, "", 0)
	server.Handler = counts.wrap(server.Handler, os.Stdout)
}

func internal(addr string) bool {
	a, err := netip.ParseAddrPort(addr)
	return err == nil && a.Port() == 9464 && a.Addr().Is4() && (a.Addr().IsPrivate() || a.Addr().IsLoopback())
}

func (c *counters) scrape(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || r.URL.Path != "/metrics" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# TYPE http_requests_total counter")
	for i := range c.requests {
		fmt.Fprintf(w, "http_requests_total{status_class=\"%dxx\"} %d\n", i+1, c.requests[i].Load())
	}
}

type response struct {
	http.ResponseWriter
	status int
}

func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *response) WriteHeader(code int) {
	w.ResponseWriter.WriteHeader(code)
	if w.status == 0 && (code == 101 || code >= 200) {
		w.status = code
	}
}
func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	return w.ResponseWriter.Write(p)
}

func (c *counters) wrap(next http.Handler, out io.Writer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		var ids [32]byte
		rand.Read(ids[:])
		sc := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID(ids[:16]), SpanID: trace.SpanID(ids[16:24])})
		requestID := hex.EncodeToString(ids[24:])
		w.Header().Set("X-Trace-ID", sc.TraceID().String())
		w.Header().Set("X-Request-ID", requestID)
		rec := &response{ResponseWriter: w}
		completed := false
		defer func() {
			status := rec.status
			if status == 0 {
				status = 200
			}
			if !completed || status > 599 {
				status = 500
			}
			c.requests[status/100-1].Add(1)
			json.NewEncoder(out).Encode(map[string]any{
				"service": service, "at": start.UTC(),
				"trace_id": sc.TraceID().String(), "span_id": sc.SpanID().String(),
				"request_id": requestID, "status": status,
				"duration_us": time.Since(start).Microseconds(),
			})
		}()
		next.ServeHTTP(rec, r.WithContext(trace.ContextWithSpanContext(r.Context(), sc)))
		completed = true
	})
}

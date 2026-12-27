package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"webhook-receiver/internal/platform"
	"webhook-receiver/internal/relay"
	"webhook-receiver/internal/retention"
	"webhook-receiver/internal/telemetry"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dsn := os.Getenv("DATABASE_URL")
	pool, e := pgxpool.New(ctx, dsn)
	if dsn == "" || e != nil || platform.CheckSchema(ctx, pool) != nil {
		log.Fatal("receiver database unavailable")
	}
	defer pool.Close()
	var routes []relay.Route
	b, e := os.ReadFile(os.Getenv("RECEIVER_ROUTES"))
	if e != nil || json.Unmarshal(b, &routes) != nil {
		log.Fatal("invalid route file")
	}
	handler, e := relay.New(pool, routes)
	if e != nil {
		log.Fatal("invalid routes")
	}
	startRetention(pool)
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", platform.Readiness(pool))
	mux.Handle("/", handler)
	addr := os.Getenv("RECEIVER_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8443"
	}
	srv := http.Server{Addr: addr, Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	telemetry.Instrument(&srv)
	if srv.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")) != nil {
		log.Fatal("receiver stopped")
	}
}

// Only loopback is accepted. Client certificates require a dedicated management CA
// and an explicit route grant. Never attach these handlers to the relay mux.
func startRetention(pool *pgxpool.Pool) {
	addr, roots, grants, schedule, err := retentionConfig()
	if err != nil {
		log.Fatal(err)
	}
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	retention.Register(mux, pool, grants)
	srv := http.Server{Addr: addr, Handler: mux, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}}
	go func() {
		if srv.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")) != nil {
			log.Fatal("receiver retention stopped")
		}
	}()
	if schedule {
		go retention.Schedule(context.Background(), pool, grants)
	}
}

func retentionConfig() (string, *x509.CertPool, retention.Grants, bool, error) {
	addr := os.Getenv("RECEIVER_RETENTION_ADDR")
	ca := os.Getenv("RECEIVER_RETENTION_CA")
	grants := retention.Grants(os.Getenv("RECEIVER_RETENTION_GRANTS"))
	schedule := os.Getenv("RECEIVER_RETENTION_SCHEDULE")
	if addr == "" && ca == "" && grants == "" && (schedule == "" || schedule == "false") {
		return "", nil, "", false, nil
	}
	invalid := errors.New("invalid receiver retention configuration")
	host, port, err := net.SplitHostPort(addr)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || !net.ParseIP(host).IsLoopback() || portErr != nil || n == 0 ||
		(schedule != "" && schedule != "true" && schedule != "false") {
		return "", nil, "", false, invalid
	}
	roots := x509.NewCertPool()
	pem, err := os.ReadFile(ca)
	if err != nil || !roots.AppendCertsFromPEM(pem) || grants.Validate() != nil {
		return "", nil, "", false, invalid
	}
	return addr, roots, grants, schedule == "true", nil
}

package main

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"collie/internal/secrets"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if os.Getenv("COLLIE_VAULT_URL") == "" || os.Getenv("COLLIE_VAULT_SOCKET") == "" {
		log.Fatal("missing vault configuration")
	}
	var c secrets.Config
	raw, e := os.ReadFile(os.Getenv("COLLIE_VAULT_CONFIG"))
	if e != nil || json.Unmarshal(raw, &c) != nil {
		log.Fatal("invalid vault configuration")
	}
	pool, e := pgxpool.New(context.Background(), os.Getenv("COLLIE_VAULT_URL"))
	if e != nil {
		log.Fatal("invalid vault database")
	}
	defer pool.Close()
	h, e := secrets.Handler(pool, c)
	if e != nil {
		log.Fatal("invalid vault keys")
	}
	socket := os.Getenv("COLLIE_VAULT_SOCKET")
	l, e := net.Listen("unix", socket)
	if e != nil {
		log.Fatal("vault socket unavailable")
	}
	defer l.Close()
	if os.Chmod(socket, 0660) != nil {
		log.Fatal("vault socket permissions")
	}
	server := http.Server{Handler: h, ReadTimeout: 5 * time.Second, WriteTimeout: 15 * time.Second}
	if server.Serve(l) != nil {
		log.Fatal("vault stopped")
	}
}

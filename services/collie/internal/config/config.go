package config

import (
	"errors"
	"net"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type Mode string

const (
	Serve  Mode = "serve"
	Worker Mode = "worker"
	All    Mode = "all"
)

type Config struct {
	Mode        Mode
	Addr        string
	DatabaseURL string
}

func Load(args []string, getenv func(string) string) (Config, error) {
	if len(args) != 1 || (Mode(args[0]) != Serve && Mode(args[0]) != Worker && Mode(args[0]) != All) {
		return Config{}, errors.New("usage: collie serve|worker|all")
	}
	addr := getenv("COLLIE_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	host, p, err := net.SplitHostPort(addr)
	port, numErr := strconv.ParseUint(p, 10, 16)
	if err != nil || numErr != nil || port == 0 || (host != "" && host != "localhost" && net.ParseIP(host) == nil) {
		return Config{}, errors.New("invalid COLLIE_ADDR")
	}
	raw := getenv("COLLIE_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || len(u.Path) < 2 {
		return Config{}, errors.New("invalid COLLIE_DATABASE_URL")
	}
	if _, err := pgx.ParseConfig(raw); err != nil {
		return Config{}, errors.New("invalid COLLIE_DATABASE_URL")
	}
	return Config{Mode: Mode(args[0]), Addr: addr, DatabaseURL: raw}, nil
}

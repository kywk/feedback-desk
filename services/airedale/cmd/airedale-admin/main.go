package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"airedale/internal/api"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if status := run(); status != 0 {
		os.Exit(status)
	}
}
func run() int {
	dsn := os.Getenv("AIREDALE_DATABASE_URL")
	if len(os.Args) != 3 || dsn == "" || strings.TrimSpace(os.Args[2]) == "" {
		fmt.Fprintln(os.Stderr, "usage: airedale-admin bootstrap|issue-recovery|recover LOGIN")
		return 2
	}
	action, login := os.Args[1], os.Args[2]
	var code, password string
	var file *os.File
	switch action {
	case "bootstrap", "recover":
		info, err := os.Stdin.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return 2
		}
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 4201))
		if err != nil || len(b) > 4200 {
			return 2
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		if action == "recover" {
			code, password, _ = strings.Cut(password, "\n")
			code = strings.TrimSuffix(code, "\r")
		}
		if strings.ContainsAny(password, "\r\n") {
			return 2
		}
	case "issue-recovery":
		var err error
		file, err = os.OpenFile(os.Getenv("AIREDALE_RECOVERY_FILE"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return 2
		}
		defer file.Close()
	default:
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return 1
	}
	defer pool.Close()
	var result string
	if action == "bootstrap" {
		setup := api.Setup{Organization: "Default", Project: "Default", Slug: "default", KeyPrefix: "D", Admin: api.Account{Login: login, DisplayName: login, Password: password}}
		out, e := api.Bootstrap(ctx, pool, setup)
		err = e
		if err == nil {
			result = out["organizationId"].(string)
		}
	} else {
		result, err = api.Recover(ctx, pool, login, file != nil, code, password)
	}
	if err != nil {
		if err == api.ErrVerification {
			fmt.Fprintln(os.Stderr, "database verification failed")
		} else {
			fmt.Fprintln(os.Stderr, "account operation refused")
		}
		return 1
	}
	if file != nil {
		if _, err = fmt.Fprintln(file, result); err != nil || file.Sync() != nil {
			return 1
		}
	} else if action == "bootstrap" {
		fmt.Println(result)
	}
	return 0
}

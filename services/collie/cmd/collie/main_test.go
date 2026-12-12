package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		args      []string
		addr, url string
	}{
		{nil, "", ""},
		{[]string{"sensitive"}, "", ""},
		{[]string{"serve", "sensitive"}, "", ""},
		{[]string{"all"}, ":65536", "postgres://localhost/test"},
		{[]string{"worker"}, "", ""},
		{[]string{"serve"}, "", "postgres://localhost/test?connect_timeout=sensitive"},
	} {
		var out bytes.Buffer
		env := map[string]string{"COLLIE_ADDR": tc.addr, "COLLIE_DATABASE_URL": tc.url}
		code := run(tc.args, func(k string) string { return env[k] }, slog.New(slog.NewJSONHandler(&out, nil)))
		if code != 2 || out.Len() == 0 || strings.Contains(out.String(), "sensitive") {
			t.Fatal("expected sanitized usage error and exit 2")
		}
	}
}

package corgi_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"collie/internal/corgi"
)

var taskIDPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")

// Bypass Result's task preflight only for negative Gateway checks.
func probeDenied(ctx context.Context, base string, scope corgi.Scope, key, taskID string, result bool, transport http.RoundTripper) error {
	if _, err := corgi.New(base, scope, key); err != nil || !taskIDPattern.MatchString(taskID) {
		return corgi.ErrInvalid
	}
	endpoint := strings.TrimRight(base, "/") + "/v1/tasks/" + taskID
	if result {
		endpoint += "/result"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return corgi.ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("X-Gateway-User-ID", scope.UserID)
	req.Header.Set("Cache-Control", "no-store")
	client := http.Client{
		Transport:     transport,
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for n := 0; ; n++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		res, err := client.Do(req.Clone(ctx))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return corgi.ErrUnavailable
		}
		if res.StatusCode == http.StatusNotFound {
			defer res.Body.Close()
			const limit = 1 << 20
			data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
			var envelope map[string]json.RawMessage
			var detail map[string]json.RawMessage
			var code string
			if err != nil || len(data) > limit || !utf8.Valid(data) ||
				json.Unmarshal(data, &envelope) != nil || json.Unmarshal(envelope["error"], &detail) != nil ||
				json.Unmarshal(detail["code"], &code) != nil || code != "not_found" {
				return errors.New("expected Gateway 404 not_found")
			}
			return nil
		}
		res.Body.Close()
		status := &corgi.HTTPError{Status: res.StatusCode}
		if res.StatusCode != http.StatusTooManyRequests || n >= 2 {
			return status
		}
		if seconds, err := strconv.ParseUint(res.Header.Get("Retry-After"), 10, 32); err == nil {
			status.RetryAfter = time.Duration(seconds) * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(corgi.RetryDelay(status, n)):
		}
	}
}

type probeTransport func(*http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const deniedBody = `{"error":{"code":"not_found"}}`

func TestProbeDenied(t *testing.T) {
	scope := corgi.Scope{WorkspaceID: "w", ProjectID: "p", UserID: "peer", LineageID: "l"}
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"wrong status", 403, deniedBody},
		{"released", 200, "private"},
		{"wrong code", 404, `{"error":{"code":"private"}}`},
		{"missing code", 404, `{}`},
		{"trailing data", 404, deniedBody + " private"},
		{"oversize", 404, deniedBody + strings.Repeat(" ", 1<<20)},
		{"redirect", 302, ""},
		{"connection", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			rt := probeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "GET" || r.URL.Path != "/v1/tasks/private" {
					t.Fatal("unexpected request")
				}
				if tc.status == 0 {
					return nil, errors.New("private")
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://redirect.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			err := probeDenied(t.Context(), "https://private.invalid", scope, "private", "private", false, rt)
			if err == nil || strings.Contains(err.Error(), "private") || calls != 1 {
				t.Fatal("expected one request and sanitized failure")
			}
		})
	}
}

func TestProbeRateLimit(t *testing.T) {
	for _, recoverAfterLimit := range []bool{true, false} {
		synctest.Test(t, func(t *testing.T) {
			scope := corgi.Scope{WorkspaceID: "w", ProjectID: "p", UserID: "owner", LineageID: "l"}
			start := time.Now()
			calls := 0
			rt := probeTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 3 || r.Method != "GET" || r.URL.String() != "https://gateway.invalid/v1/tasks/t/result" ||
					r.Header.Get("Authorization") != "Bearer synthetic" || r.Header.Get("X-Gateway-User-ID") != "owner" ||
					r.Header.Get("Cache-Control") != "no-store" || time.Since(start) != time.Duration(calls-1)*7*time.Second {
					t.Fatal("unexpected retry, request or delay")
				}
				status := 429
				if recoverAfterLimit && calls == 2 {
					status = 404
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"7"}}, Body: io.NopCloser(strings.NewReader(deniedBody))}, nil
			})
			err := probeDenied(t.Context(), "https://gateway.invalid/", scope, "synthetic", "t", true, rt)
			if recoverAfterLimit {
				if err != nil || calls != 2 {
					t.Fatal("expected 404 not_found after retry")
				}
			} else if err == nil || calls != 3 {
				t.Fatal("expected bounded retries")
			}
		})
	}
}

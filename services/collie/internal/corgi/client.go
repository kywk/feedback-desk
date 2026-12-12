// Package corgi implements the consumer side of the Corgi Gateway API.
package corgi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalid     = errors.New("invalid corgi request or response")
	ErrScope       = errors.New("corgi task or binding mismatch")
	ErrUnavailable = errors.New("corgi gateway unavailable")
	ErrUnreleased  = errors.New("corgi result unavailable or invalid")
	identifier     = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$")
)

type Scope struct {
	WorkspaceID string
	ProjectID   string
	UserID      string
	LineageID   string
}

type Client struct {
	base             string
	scope            Scope
	key              string
	http             http.Client
	rateLimitRetries int
}

// WithRateLimitRetry returns a copy for live acceptance checks. Each call
// retries HTTP 429 up to three times within the caller's context.
func (c *Client) WithRateLimitRetry() *Client {
	clone := *c
	clone.rateLimitRetries = 3
	return &clone
}

func (*Client) String() string   { return "corgi.Client" }
func (*Client) GoString() string { return "corgi.Client" }

// New binds a trusted Project Key to its provisioned scope. Rotate by creating
// a new client with the same scope. The key never enters persisted requests.
func New(base string, scope Scope, key string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && net.ParseIP(u.Hostname()).IsLoopback())) ||
		key == "" || strings.ContainsAny(key, " \t\r\n") {
		return nil, ErrInvalid
	}
	for _, s := range []string{scope.WorkspaceID, scope.ProjectID, scope.UserID, scope.LineageID} {
		if !identifier.MatchString(s) {
			return nil, ErrInvalid
		}
	}
	return &Client{
		base:  strings.TrimRight(base, "/") + "/v1",
		scope: scope,
		key:   key,
		http: http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type HTTPError struct {
	Status     int
	Code       string
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string { return fmt.Sprintf("corgi HTTP %d", e.Status) }

// RetryDelay also lets a durable queue schedule the same saved operation.
// A zero delay means stop, including conflicts and access denials.
func RetryDelay(err error, n int) time.Duration {
	delay := backoff(n)
	var e *HTTPError
	switch {
	case errors.Is(err, ErrUnavailable):
		return delay
	case errors.As(err, &e) && (e.Status == 429 || e.Status >= 500 && e.Status < 600):
		return max(delay, e.RetryAfter)
	}
	return 0
}

func backoff(n int) time.Duration { return time.Second << min(max(n, 0), 5) }

const maxBody = 1 << 20

func (c *Client) call(ctx context.Context, method, path string, body []byte, status int, out any) error {
	for n := 0; ; n++ {
		err := c.callOnce(ctx, method, path, body, status, out)
		e, ok := err.(*HTTPError)
		if !ok || e.Status != http.StatusTooManyRequests || n >= c.rateLimitRetries {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(RetryDelay(err, n)):
		}
	}
}

func (c *Client) callOnce(ctx context.Context, method, path string, body []byte, status int, out any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(body) > maxBody {
		return ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Gateway-User-ID", c.scope.UserID)
	req.Header.Set("Cache-Control", "no-store")
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if res.StatusCode != status {
		e := &HTTPError{Status: res.StatusCode}
		var envelope struct{ Error struct{ Code string } }
		if json.Unmarshal(data, &envelope) == nil && identifier.MatchString(envelope.Error.Code) {
			e.Code = envelope.Error.Code
		}
		if seconds, err := strconv.ParseUint(res.Header.Get("Retry-After"), 10, 32); err == nil {
			e.RetryAfter = time.Duration(seconds) * time.Second
		}
		return e
	}
	if err != nil {
		return ErrUnavailable
	}
	if len(data) > maxBody || !utf8.Valid(data) {
		return ErrInvalid
	}
	if _, verified := out.(*verifiedFields); verified {
		if !strings.EqualFold(res.Header.Get("Cache-Control"), "no-store") || json.Unmarshal(data, out) != nil {
			return ErrUnreleased
		}
		return nil
	}
	if json.Unmarshal(data, out) != nil {
		return ErrInvalid
	}
	return nil
}

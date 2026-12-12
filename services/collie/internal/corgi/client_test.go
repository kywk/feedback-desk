package corgi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

var scope = Scope{"w", "p", "u", "line"}
var binding = Binding{scope, Publication{4, Target{"group", "desk"}}, HostReference, "pm", "t", "42"}
var ref = Ref{binding, "job"}

const input = `{"schema_version":"1.0","role":"pm","ticket_ref":"t","input_revision":"42","summary":"test","evidence_refs":[]}`
const task = `{"task_id":"job","workspace_id":"w","project_id":"p","user_id":"u","status":"succeeded","attempt":{"attempt_id":"a","lease_version":2,"expires_at":"2026-01-01T00:00:00Z"},"result_ref":"r"}`
const view = `{"task":` + task + `,"dispatch":{"publication_revision":4,"target":{"type":"group","id":"desk"},"pending_reconciliation":false}}`

func server(t *testing.T, h http.HandlerFunc) *Client {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gateway-User-ID") != "u" || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer synthetic-") {
			t.Error("identity")
		}
		h(w, r)
	}))
	t.Cleanup(s.Close)
	c, err := New(s.URL, scope, "synthetic-first")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestReplay(t *testing.T) {
	ctx := t.Context()
	var saved string
	var mu sync.Mutex
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/targets":
			io.WriteString(w, `{"publication_revision":4,"targets":[{"type":"group","id":"desk","strategy":"ordered"}]}`)
		case "POST /v1/tasks":
			mu.Lock()
			defer mu.Unlock()
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("content type")
			}
			if saved == "" {
				saved = string(body)
				if saved != `{"target":{"type":"group","id":"desk"},"input":`+input+`,"idempotency_key":"create"}` {
					t.Error("creation wire format")
				}
				panic(http.ErrAbortHandler)
			}
			if saved != string(body) {
				w.WriteHeader(409)
				io.WriteString(w, `{"error":{"code":"idempotency_conflict"}}`)
				return
			}
			if r.Header.Get("Authorization") != "Bearer synthetic-rotated" {
				t.Error("rotation")
			}
			w.WriteHeader(202)
			io.WriteString(w, `{"task_id":"job"}`)
		case "GET /v1/tasks/job":
			io.WriteString(w, strings.Replace(view, "succeeded", "waiting_input", 1))
		case "POST /v1/tasks/job/resume":
			if string(body) != `{"input":`+input+`,"idempotency_key":"more"}` {
				t.Error("resume wire format")
			}
			w.WriteHeader(202)
			io.WriteString(w, `{"task_id":"job"}`)
		case "POST /v1/tasks/job/cancel":
			if len(body) != 0 {
				t.Error("cancel body")
			}
			io.WriteString(w, strings.Replace(task, "succeeded", "cancelling", 1))
		default:
			t.Error("unexpected endpoint")
		}
	})
	b := binding
	b.Publication.Revision = 5
	if _, err := c.Prepare(ctx, b, []byte(input), "create"); err != ErrScope {
		t.Fatal(err)
	}
	b.Publication.Revision = 0
	req, err := c.Prepare(ctx, b, []byte(input), "create")
	if err != nil || req.Binding != binding {
		t.Fatal(err)
	}
	data, err := json.Marshal(req)
	if err != nil || strings.Contains(string(data), "synthetic") {
		t.Fatal("snapshot")
	}
	if _, err = c.Send(ctx, req); err != ErrUnavailable {
		t.Fatal(err)
	}
	var restored Request
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("restore")
	}
	rotated, err := New(strings.TrimSuffix(c.base, "/v1"), scope, "synthetic-rotated")
	if err != nil {
		t.Fatal(err)
	}
	got, err := rotated.Send(ctx, restored)
	if err != nil || got != ref {
		t.Fatal(got, err)
	}
	restored.Input = []byte(strings.Replace(input, "test", "changed", 1))
	_, err = rotated.Send(ctx, restored)
	var e *HTTPError
	if !errors.As(err, &e) || e.Code != "idempotency_conflict" || RetryDelay(err, 0) != 0 {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(input, "42", "43", 1), strings.Replace(input, "pm", "qa", 1)} {
		if _, err := rotated.PrepareResume(ctx, req, got, []byte(bad), "more"); err != ErrInvalid {
			t.Fatal(err)
		}
	}
	more, err := rotated.PrepareResume(ctx, req, got, []byte(input), "more")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if next, err := rotated.Send(ctx, more); err != nil || next != ref {
			t.Fatal(err)
		}
	}
	cancelled, err := rotated.Cancel(ctx, got)
	if err != nil || cancelled.Status != "cancelling" || !cancelled.PendingReconciliation || cancelled.ResultRef != "" {
		t.Fatal(cancelled, err)
	}
}

func TestIsolation(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/tasks/job" {
			t.Error("unexpected path")
		}
		w.WriteHeader(404)
	})
	for _, s := range []Scope{{"w", "p", "other", "line"}, {"w", "p", "u", "other"}, {"w", "other", "u", "line"}, {"other", "p", "u", "line"}} {
		other := ref
		other.Binding.Scope = s
		if _, err := c.Get(t.Context(), other); err != ErrScope {
			t.Fatal(err)
		}
		if _, err := c.Send(t.Context(), Request{other, []byte(input), "retry"}); err != ErrScope {
			t.Fatal(err)
		}
	}
	_, err := c.Get(t.Context(), ref)
	var e *HTTPError
	if !errors.As(err, &e) || e.Status != 404 || RetryDelay(err, 0) != 0 {
		t.Fatal(err)
	}
	for _, field := range []string{`"u"`, `"p"`, `"w"`, `"job"`, `"desk"`, `4`} {
		replacement := `"other"`
		if field == "4" {
			replacement = "5"
		}
		bad := server(t, func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, strings.Replace(view, field, replacement, 1))
		})
		if _, err := bad.Get(t.Context(), ref); err != ErrScope {
			t.Fatal(field, err)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPoll(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := New("https://gateway.invalid", scope, "synthetic-only")
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
			n++
			code, body := 200, view
			switch n {
			case 1:
				code, body = 429, ""
			case 2:
				body = strings.Replace(view, "succeeded", "running", 1)
			case 3:
				body = strings.Replace(view, "succeeded", "cancelling", 1)
			case 4:
				body = strings.Replace(view, "succeeded", "cancelled", 1)
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Retry-After": {"7"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		start := time.Now()
		got, err := c.Poll(t.Context(), ref)
		if err != nil || got.Status != "cancelled" || time.Since(start) != 13*time.Second {
			t.Fatal(err, time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := c.Poll(ctx, ref); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestResult(t *testing.T) {
	expected := Attempt{ID: "a", LeaseVersion: 2}
	host := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/tasks/job/cancel":
			io.WriteString(w, task)
		case "GET /v1/tasks/job":
			io.WriteString(w, view)
		default:
			t.Error("unexpected endpoint")
		}
	})
	cancelled, err := host.Cancel(t.Context(), ref)
	if err != nil || cancelled.Status != "succeeded" || !cancelled.PendingReconciliation || cancelled.ResultRef != "" {
		t.Fatal(cancelled, err)
	}
	got, err := host.Result(t.Context(), ref, expected)
	if err != nil || got != (Result{Ref: "r"}) {
		t.Fatal(got, err)
	}
	verified := ref
	verified.Binding.Mode = GatewayVerified
	for _, bad := range []string{
		strings.Replace(view, "succeeded", "running", 1), strings.Replace(view, "succeeded", "cancelled", 1),
		strings.Replace(view, "false", "true", 1), strings.Replace(view, `"r"`, `""`, 1),
		strings.Replace(view, `"a"`, `"b"`, 1), strings.Replace(view, ":2,", ":1,", 1),
	} {
		c := server(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/tasks/job" {
				t.Error("premature read")
			}
			io.WriteString(w, bad)
		})
		if _, err := c.Result(t.Context(), verified, expected); err != ErrUnreleased {
			t.Fatal(err)
		}
	}
	output := "  測試\n"
	for _, tc := range []struct {
		name, text string
		status     int
	}{
		{"ok", output, 200}, {"digest", output, 200}, {"reference", output, 200}, {"cache", output, 200},
		{"duplicate", output, 200}, {"bytes", strings.Repeat("字", 11000), 200}, {"nul", "\x00", 200}, {"blocked", output, 409}, {"hidden", output, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := server(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/tasks/job" {
					io.WriteString(w, view)
					return
				}
				if r.URL.Path != "/v1/tasks/job/result" || r.Method != "GET" {
					t.Error("result path")
				}
				result := Result{"r", tc.text, fmt.Sprintf("%x", sha256.Sum256([]byte(tc.text)))}
				if tc.name == "digest" {
					result.Output = strings.TrimSpace(tc.text)
				}
				if tc.name == "reference" {
					result.Ref = "other"
				}
				if tc.name != "cache" {
					w.Header().Set("Cache-Control", "no-store")
				}
				w.WriteHeader(tc.status)
				body, err := json.Marshal(result)
				if err != nil {
					t.Error(err)
					return
				}
				if tc.name == "duplicate" {
					body = append([]byte(`{"output":"different",`), body[1:]...)
				}
				w.Write(body)
			})
			got, err := c.Result(t.Context(), verified, expected)
			if tc.name == "ok" {
				if err != nil || got.Output != output {
					t.Fatal(err)
				}
			} else if err == nil || got != (Result{}) {
				t.Fatal("unverified output")
			}
		})
	}
}

func TestRateLimitRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := New("https://gateway.invalid", scope, "synthetic-only")
		if err != nil {
			t.Fatal(err)
		}
		var calls int
		code := 429
		recoverOnFourth := true
		c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
			calls++
			body, err := io.ReadAll(r.Body)
			r.Body.Close()
			if err != nil || r.Method != "POST" || r.URL.String() != "https://gateway.invalid/v1/tasks/job/resume" ||
				r.Header.Get("Authorization") != "Bearer synthetic-only" || r.Header.Get("X-Gateway-User-ID") != scope.UserID ||
				string(body) != `{"input":`+input+`,"idempotency_key":"more"}` {
				t.Fatal("unexpected resume request")
			}
			status := code
			header := make(http.Header)
			if recoverOnFourth && calls == 1 {
				header.Set("Retry-After", "7")
			} else if recoverOnFourth && code == 429 && calls == 4 {
				status = 202
			}
			return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(`{"task_id":"job"}`))}, nil
		})
		retry := c.WithRateLimitRetry()
		req := Request{ref, []byte(input), "more"}
		checkError := func(client *Client, ctx context.Context, want int, count int, elapsed time.Duration) {
			t.Helper()
			calls = 0
			start := time.Now()
			_, err := client.Send(ctx, req)
			var e *HTTPError
			if !errors.As(err, &e) || e.Status != want || calls != count || time.Since(start) != elapsed {
				t.Fatalf("err=%v calls=%d elapsed=%v", err, calls, time.Since(start))
			}
		}
		checkError(c, t.Context(), 429, 1, 0)
		for range 2 {
			calls = 0
			start := time.Now()
			got, err := retry.Send(t.Context(), req)
			if err != nil || got != ref || calls != 4 || time.Since(start) != 13*time.Second {
				t.Fatalf("err=%v calls=%d elapsed=%v", err, calls, time.Since(start))
			}
		}
		calls = 0
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		if _, err := retry.Send(ctx, req); !errors.Is(err, context.DeadlineExceeded) || calls != 1 || time.Since(start) != time.Second {
			t.Fatalf("err=%v calls=%d elapsed=%v", err, calls, time.Since(start))
		}
		for _, code = range []int{409, 503} {
			checkError(retry, t.Context(), code, 1, 0)
		}
		code = 429
		recoverOnFourth = false
		checkError(retry, t.Context(), 429, 4, 7*time.Second)
	})
}

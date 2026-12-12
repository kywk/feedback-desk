package evidence

import (
	"context"
	"crypto/rand"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func fixture() Binding {
	return Binding{OrganizationID: "org", ProjectID: "project", WorkspaceID: "workspace", GatewayProjectID: "gateway", UserID: "user", KeyLineage: "lineage", TaskID: rand.Text(), AttemptID: "attempt", TicketRef: "tk", InputRevision: "42", Role: "pm", LeaseVersion: 2}
}

func TestVerified(t *testing.T) {
	b := fixture()
	task := Task{Binding: b, Status: "succeeded", Mode: "gateway_verified", ResultRef: "gateway/result"}
	s := Store{check: func(context.Context, Binding) (Task, error) { return task, nil }}
	output := strings.Repeat("字", 10922) + "  "
	v := Verified{task.ResultRef, output, digest(output)}
	read := func() (string, error) {
		return s.ReadVerified(t.Context(), b, func(context.Context, Binding) (Verified, error) { return v, nil })
	}
	if got, err := read(); err != nil || got != output {
		t.Fatal("exact byte limit", err)
	}
	for _, bad := range []Verified{
		{"other", output, v.OutputSHA256},
		{task.ResultRef, output, digest(strings.TrimSpace(output))},
		{task.ResultRef, output + " ", digest(output + " ")},
		{task.ResultRef, "\x00", digest("\x00")},
	} {
		v = bad
		if got, err := read(); err != ErrDenied || got != "" {
			t.Fatal("accepted invalid verified output")
		}
	}
}

// Run on an isolated V3 database seeded with projects (org,project), (org,other)
// and (other,project). Only collie_app permissions are required.
func TestReceipts(t *testing.T) {
	dsn := os.Getenv("COLLIE_C3_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable V3 database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal("open test database")
	}
	defer db.Close()
	for _, backend := range []string{"local", "s3"} {
		t.Run(backend, func(t *testing.T) {
			ctx := t.Context()
			b := fixture()
			task := Task{Binding: b, Mode: "host_reference", Status: "running", ExpiresAt: time.Now().Add(time.Minute)}
			var outage error
			check := func(context.Context, Binding) (Task, error) { return task, outage }
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			open := func() (*Store, error) { return NewLocal(db, dir, check) }
			const output = " {\"text\":\"測試\"}\n"
			tamper := func(r Receipt) {
				if err := os.WriteFile(filepath.Join(dir, strings.TrimPrefix(r.ResultRef, "collie/")), []byte("!"+output[1:]), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if backend == "s3" {
				var data atomic.Value
				server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if !strings.HasPrefix(r.URL.Path, "/private/collie/") || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("X-Amz-Date") == "" {
						t.Error("invalid S3 request")
						w.WriteHeader(403)
						return
					}
					if r.Method == "PUT" {
						body, err := io.ReadAll(r.Body)
						if err != nil || string(body) != output || r.Header.Get("If-None-Match") != "*" || r.Header.Get("X-Amz-Content-Sha256") != digest(output) {
							t.Error("invalid upload")
						}
						data.Store(string(body))
						return
					}
					io.WriteString(w, data.Load().(string))
				}))
				defer server.Close()
				cfg := S3Config{server.URL, "test-1", "private", rand.Text(), rand.Text()}
				open = func() (*Store, error) {
					s, err := NewS3(db, cfg, check)
					if err == nil {
						s.objects.(*s3).client.Transport = server.Client().Transport
					}
					return s, err
				}
				tamper = func(Receipt) { data.Store("!" + output[1:]) }
			}
			s, err := open()
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if s != nil {
					s.Close()
				}
			}()
			task.ExpiresAt = time.Now().Add(-time.Minute)
			if _, _, err = s.Stage(ctx, b, output); err != ErrDenied {
				t.Fatal("expired stage", err)
			}
			task.ExpiresAt = time.Now().Add(time.Minute)
			type result struct {
				receipt Receipt
				created bool
				err     error
			}
			results := make(chan result, 2)
			for range 2 {
				go func(store *Store) {
					r, created, err := store.Stage(ctx, b, output)
					results <- result{r, created, err}
				}(s)
			}
			first, second := <-results, <-results
			if !first.created {
				first, second = second, first
			}
			if second.created || second.err != nil || second.receipt != first.receipt {
				t.Fatal("concurrent replay", second.err)
			}
			r, created, err := first.receipt, first.created, first.err
			if err != nil || !created {
				t.Fatal("first stage", err)
			}
			s.Close()
			s, err = open()
			if err != nil {
				t.Fatal(err)
			}
			if next, newRow, err := s.Stage(ctx, b, output); err != nil || newRow || next != r {
				t.Fatal("replay", err)
			}
			if _, _, err = s.Stage(ctx, b, output+" "); err != ErrConflict {
				t.Fatal("conflict", err)
			}
			deny := func() {
				t.Helper()
				if got, err := s.ReadReleased(ctx, task.Binding); err == nil || got != "" {
					t.Fatal("unexpected disclosure")
				}
			}
			deny()
			task.ResultRef = r.ResultRef
			task.Status = "cancelled"
			deny()
			task.Status = "succeeded"
			outage = context.DeadlineExceeded
			deny()
			outage = nil
			for _, field := range []*string{&task.OrganizationID, &task.ProjectID, &task.WorkspaceID, &task.GatewayProjectID, &task.UserID, &task.KeyLineage, &task.TaskID, &task.AttemptID, &task.InputRevision, &task.TicketRef} {
				old := *field
				*field = "other"
				deny()
				*field = old
			}
			task.Role = "rd"
			deny()
			task.Role = b.Role
			task.Mode = "gateway_verified"
			deny()
			task.Mode = "host_reference"
			task.LeaseVersion++
			deny()
			task.LeaseVersion--
			task.ResultRef = "collie/" + strings.Repeat("a", 32)
			deny()
			task.ResultRef = r.ResultRef
			if got, err := s.ReadReleased(ctx, b); err != nil || got != output {
				t.Fatal("released", err)
			}
			tamper(r)
			deny()
		})
	}
}

func TestS3Signature(t *testing.T) {
	// Fixed synthetic vector calculated independently with Python hmac.
	client := s3{cfg: S3Config{Region: "test-1", AccessKeyID: "test", SecretAccessKey: "fixture"}}
	req, err := http.NewRequest("PUT", "https://storage.invalid/private/collie/"+strings.Repeat("a", 32), strings.NewReader("abc"))
	if err != nil {
		t.Fatal(err)
	}
	client.sign(req, digest("abc"), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	const want = "Signature=a3e7b83fac2e285d8765b8023c93f9dd20ce0212967bd2013588837e37ff4026"
	if !strings.HasSuffix(req.Header.Get("Authorization"), want) {
		t.Fatal("incorrect SigV4 signature")
	}
}

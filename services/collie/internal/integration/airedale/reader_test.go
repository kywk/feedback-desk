package airedale

import (
	"collie/internal/source"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func delegatedReader(t *testing.T) (Reader, source.Reference) {
	const origin = "https://test.invalid"
	ref := source.Reference{Kind: "airedale", Connection: "01900000-0000-7000-8000-000000000001", Endpoint: origin, Project: "01900000-0000-7000-8000-000000000002", Actor: "synthetic", ExternalID: "01900000-0000-7000-8000-000000000003"}
	a := Reader{Origin: origin, TokenDir: t.TempDir()}
	dir := filepath.Join(a.TokenDir, ref.Connection)
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte(ref.Actor)))), []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	return a, ref
}

func TestDelegatedRead(t *testing.T) {
	a, ref := delegatedReader(t)
	tags := []string{`"opaque"`}
	code := 200
	a.transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != a.Origin+"/api/v1/workspaces/"+ref.Project+"/tickets/"+ref.ExternalID || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("unexpected request")
		}
		return &http.Response{Header: http.Header{"Etag": tags}, StatusCode: code, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"ticketId":%q,"version":"r1","status":"reopened"}`, ref.ExternalID)))}, nil
	})
	ctx := context.Background()
	s, e := a.Read(ctx, ref)
	if e != nil || s.ETag != `"opaque"` || s.Version != "r1" || s.Status != "open" {
		t.Fatal("read")
	}
	for _, tags = range [][]string{nil, {"*"}, {`W/"weak"`}, {`"one"`, `"two"`}, {`"one","two"`}, {`""`}} {
		if _, e = a.Read(ctx, ref); e != source.Hidden {
			t.Fatal("invalid ETag accepted")
		}
	}
	code = 403
	if _, e = a.Read(ctx, ref); e != source.Hidden {
		t.Fatal("denial")
	}
	code = 200
	ref.Endpoint = "https://other.invalid"
	if _, e = a.Read(ctx, ref); e != source.Hidden {
		t.Fatal("endpoint")
	}
}

func TestCommentPrecondition(t *testing.T) {
	a, ref := delegatedReader(t)
	msg := source.Comment{Reference: ref, Operation: "01900000-0000-7000-8000-000000000004", Version: "3", Body: "hello"}
	calls := 0
	a.transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.Header.Get("If-Match") != `"original"` || r.Header.Get("Idempotency-Key") != msg.Operation {
			t.Fatal("changed precondition or operation")
		}
		return &http.Response{StatusCode: 412, Body: http.NoBody}, nil
	})
	for _, msg.ETag = range []string{"", "*", `W/"old"`, "3"} {
		if _, err := a.Post(t.Context(), msg); err != source.Hidden || calls != 0 {
			t.Fatal("sent invalid precondition")
		}
	}
	msg.ETag = `"original"`
	if _, err := a.Post(t.Context(), msg); err != source.Hidden || calls != 1 {
		t.Fatal("412 must stop delivery")
	}
}

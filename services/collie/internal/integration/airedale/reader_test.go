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
func TestDelegatedRead(t *testing.T) {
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
	code := 200
	a.transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != origin+"/api/v1/workspaces/"+ref.Project+"/tickets/"+ref.ExternalID || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"ticketId":%q,"version":"r1","status":"reopened"}`, ref.ExternalID)))}, nil
	})
	ctx := context.Background()
	s, e := a.Read(ctx, ref)
	if e != nil || s.Version != "r1" || s.Status != "open" {
		t.Fatal("read")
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

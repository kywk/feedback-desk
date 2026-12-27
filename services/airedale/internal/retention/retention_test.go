package retention

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestStorageConfirmation(t *testing.T) {
	const ws = "01912345-6789-7000-8000-123456789abc"
	const oid = "01912345-6789-7000-8000-123456789def"
	c := Candidate{ObjectID: oid, Bucket: "synthetic", Key: ws + "/" + oid}
	for k, v := range map[string]string{"REGION": "local", "ACCESS_KEY": "synthetic", "SECRET_KEY": "synthetic", "BUCKET": c.Bucket, "ENDPOINT": "http://127.0.0.1:9000"} {
		t.Setenv("AIREDALE_S3_"+k, v)
	}
	old := storage.Transport
	defer func() { storage.Transport = old }()
	for _, tc := range []struct {
		version          string
		del, head, calls int
		ok               bool
	}{
		{"", 204, 404, 3, true}, {"Enabled", 204, 404, 1, false}, {"Suspended", 204, 404, 1, false}, {"", 403, 404, 2, false}, {"", 204, 200, 3, false}, {"", 204, 403, 3, false},
	} {
		n := 0
		storage.Transport = transport(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") == "" || r.Method != []string{"GET", "DELETE", "HEAD"}[n] {
				t.Fatal("unsigned or out of order")
			}
			if n == 0 && r.URL.RequestURI() != "/synthetic?versioning=" || n > 0 && r.URL.RequestURI() != "/synthetic/"+c.Key {
				t.Fatal("unexpected storage path")
			}
			status := []int{200, tc.del, tc.head}[n]
			n++
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("<VersioningConfiguration><Status>" + tc.version + "</Status></VersioningConfiguration>"))}, nil
		})
		if c.Remove(t.Context(), ws) != tc.ok || n != tc.calls {
			t.Fatalf("confirmation mismatch %+v calls=%d", tc, n)
		}
	}
	if c.Remove(t.Context(), oid) {
		t.Fatal("cross-workspace delete")
	}
}

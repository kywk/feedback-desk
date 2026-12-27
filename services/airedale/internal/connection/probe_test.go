package connection

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func approve(t *testing.T, entries ...destination) {
	t.Helper()
	b, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_CONNECTION_ENDPOINTS", string(b))
}

func TestConnectionApproval(t *testing.T) {
	d := destination{"org", "git", "https://git.invalid/site", "127.0.0.1"}
	approve(t, d)
	if !Approved(d.OrganizationID, d.Kind, d.Endpoint) || Approved("other", d.Kind, d.Endpoint) || Approved("org", "jira", d.Endpoint) || Approved("org", "git", d.Endpoint+"/path") {
		t.Fatal("approval scope")
	}
	approve(t, d, d)
	if Approved("org", "git", d.Endpoint) {
		t.Fatal("ambiguous pin")
	}
	for _, url := range []string{"http://git.invalid", "https://user@git.invalid", "https://git.invalid/a/../b", "https://git.invalid/%2e", "https://git.invalid/a?x", "https://git.invalid/#a", "https://git.invalid:", "https://git.invalid:65536", "https://git.invalid/ a"} {
		d.Endpoint = url
		approve(t, d)
		if Approved("org", "git", url) {
			t.Errorf("accepted %s", url)
		}
	}
}

func TestConnectionProbe(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "GET" || r.Header.Get("X-API-Key") != "synthetic" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected probe")
		}
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(204)
		case "/deny":
			w.WriteHeader(401)
		case "/redirect":
			http.Redirect(w, r, "/ok", 302)
		default:
			t.Error("unexpected path")
		}
	}))
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	config := &tls.Config{RootCAs: roots}
	for i, test := range []struct{ path, health, reason string }{{"/ok", "healthy", ""}, {"/deny", "failed", "unauthorized"}, {"/redirect", "failed", "denied"}} {
		// example.com is a SAN of the synthetic httptest certificate. Only the
		// configured loopback IP can be dialed, regardless of DNS or proxy settings.
		endpoint := strings.Replace(server.URL, "127.0.0.1", "example.com", 1) + test.path
		approve(t, destination{"org", "a2a", endpoint, "127.0.0.1"})
		run := func(url string) Result {
			return probe(t.Context(), "org", "a2a", url, "api_key", []byte("synthetic"), config)
		}
		if run(endpoint+"/extra").Reason != "denied" {
			t.Fatal("unapproved probe")
		}
		result := run(endpoint)
		if result.Health != test.health || result.Reason != test.reason || result.Checks["invoke"] != "unknown" || len(result.Checks) != 7 || requests.Load() != int32(i+1) {
			t.Fatalf("%s %+v calls=%d", test.path, result, requests.Load())
		}
	}
}

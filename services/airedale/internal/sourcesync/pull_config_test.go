package sourcesync

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"airedale/internal/tracker"
)

func pullRow(org, ws, binding, token string) string {
	return fmt.Sprintf(`{"organizationId":%q,"workspaceId":%q,"bindingId":%q,"pullToken":%q}`, org, ws, binding, token)
}

func pullFile(t *testing.T, rows ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "routes.json")
	if err := os.WriteFile(path, []byte("["+strings.Join(rows, ",")+"]"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_RECEIVER_PULL_TOKENS_FILE", path)
	return path
}

func TestPullScopeAndUniqueness(t *testing.T) {
	org, ws, a, b := id(), id(), id(), id()
	healthy := pullRow(org, ws, a, "first")
	second := pullRow(org, ws, b, "second")
	t.Setenv("AIREDALE_RECEIVER_PULL_TOKEN", "legacy")
	t.Setenv("AIREDALE_RECEIVER_URL", "https://receiver.invalid")
	for name, rows := range map[string][]string{
		"missing":           nil,
		"other org":         {pullRow(id(), ws, b, "second")},
		"other workspace":   {pullRow(org, id(), b, "second")},
		"other binding":     {pullRow(org, ws, id(), "second")},
		"duplicate binding": {second, pullRow(org, ws, b, "third")},
		"duplicate scope":   {second, pullRow(id(), id(), b, "third")},
		"shared token":      {second, pullRow(id(), id(), id(), "second")},
		"empty":             {pullRow(org, ws, b, "")},
		"whitespace":        {pullRow(org, ws, b, " first ")},
		"header injection":  {pullRow(org, ws, b, "second\r\nX: fake")},
	} {
		t.Run(name, func(t *testing.T) {
			pullFile(t, append(rows, healthy)...)
			got := pullTokens(org, ws)
			if got[a] != "first" || got[b] != "" {
				t.Fatal("incorrect binding isolation")
			}
			w := worker{org: org, ws: ws, tokens: got}
			if err := w.pull(t.Context(), target{ID: b, Connection: a}); err != tracker.ErrDenied {
				t.Fatal("expected denial before transport")
			}
		})
	}
}

func TestPullRejectUnsafeConfig(t *testing.T) {
	org, ws, binding := id(), id(), id()
	row := pullRow(org, ws, binding, "synthetic")
	for _, raw := range []string{
		row + " trailing", row + strings.Repeat(" ", 1<<20),
		`{"bindingId":"other",` + row[1:],
		`{"PullToken":"other",` + row[1:],
		`{"url":"https://other.invalid",` + row[1:],
	} {
		pullFile(t, raw)
		if len(pullTokens(org, ws)) != 0 {
			t.Fatal("unsafe configuration accepted")
		}
	}
	path := pullFile(t, row)
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AIREDALE_RECEIVER_PULL_TOKENS_FILE", path+".link")
	if len(pullTokens(org, ws)) != 0 {
		t.Fatal("followed symlink")
	}
	t.Setenv("AIREDALE_RECEIVER_PULL_TOKENS_FILE", path)
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	if len(pullTokens(org, ws)) != 0 {
		t.Fatal("accepted group-readable secrets")
	}
}

func TestPullAndACKPerBinding(t *testing.T) {
	org, ws, a, b := id(), id(), id(), id()
	pullFile(t, pullRow(org, ws, b, "second"), pullRow(org, ws, a, "first"))
	got := pullTokens(org, ws)
	want := map[string]string{a: "first", b: "second"}
	if !maps.Equal(got, want) {
		t.Fatal("incorrect route selection")
	}
	for binding, token := range want {
		path := "/api/v1/connections/" + binding + "/deliveries"
		d := delivery{DeliveryID: id(), LeaseToken: "lease", LeaseUntil: time.Now().Add(time.Minute)}
		var calls atomic.Int32
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.Header.Get("Authorization") != "Bearer "+token || req.URL.RawQuery != "" {
				t.Error("misdirected credential")
			}
			switch calls.Add(1) {
			case 2:
				if req.Method != "POST" || req.URL.Path != path+"/"+d.DeliveryID+"/ack" {
					t.Error("wrong ACK route")
				}
				w.WriteHeader(202)
				return
			case 1:
				io.WriteString(w, `{"items":[]}`)
			case 3:
				http.Error(w, token, 401)
			case 4:
				http.Redirect(w, req, "/other", 302)
			default:
				t.Error("unexpected retry or redirect")
			}
			if req.Method != "GET" || req.URL.Path != path {
				t.Error("wrong pull route")
			}
		}))
		defer server.Close()
		t.Setenv("AIREDALE_RECEIVER_URL", server.URL)
		r, err := newReceiver(binding, got[binding])
		if err != nil {
			t.Fatal(err)
		}
		r.client.Transport = server.Client().Transport
		if _, err := r.fetch(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := r.ack(t.Context(), d, id()); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err := r.fetch(t.Context()); err != tracker.ErrUnavailable {
				t.Fatal("expected sanitized receiver failure")
			}
		}
		if calls.Load() != 4 {
			t.Fatal("unexpected request count")
		}
	}
}

package corgi_test

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"collie/internal/corgi"
)

func TestPMPreflightMissing(t *testing.T) {
	_, err := preflightPM(t.Context(), func(name string) string {
		if name == "COLLIE_C305_PROJECT_KEY" {
			return "synthetic"
		}
		return " "
	})
	const want = "missing COLLIE_C305_URL, COLLIE_C305_WORKSPACE, COLLIE_C305_PROJECT, COLLIE_C305_LINEAGE, COLLIE_C305_USER, COLLIE_C305_OTHER_USER, COLLIE_C305_TYPE, COLLIE_C305_TARGET, COLLIE_C305_REVISION, COLLIE_C305_RUN"
	if err == nil || err.Error() != want {
		t.Fatal("expected all missing names only")
	}
}

func TestPMPreflightReadOnly(t *testing.T) {
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	env := map[string]string{"URL": "https://gateway.invalid", "WORKSPACE": "w", "PROJECT": "p", "LINEAGE": "l", "PROJECT_KEY": "synthetic", "USER": "first", "TYPE": "agent", "TARGET": "desk", "REVISION": "4", "RUN": "test"}
	for _, tc := range []struct {
		peer, revision, users string
		want                  error
	}{
		{"first", "4", "", nil},
		{"second", "3", "first second", corgi.ErrScope},
		{"second", "4", "first second", nil},
	} {
		env["OTHER_USER"] = tc.peer
		var users []string
		http.DefaultTransport = probeTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.RequestURI() != "/v1/targets" {
				t.Fatal("unexpected request")
			}
			user := r.Header.Get("X-Gateway-User-ID")
			users = append(users, user)
			rev := "4"
			if user == "second" {
				rev = tc.revision
			}
			body := `{"publication_revision":` + rev + `,"targets":[{"type":"agent","id":"desk"}]}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		setup, err := preflightPM(t.Context(), func(name string) string { return env[strings.TrimPrefix(name, "COLLIE_C305_")] })
		if strings.Join(users, " ") != tc.users {
			t.Fatal("unexpected identity sequence")
		}
		if tc.peer == "first" {
			if err == nil {
				t.Fatal("accepted identical users")
			}
		} else if !errors.Is(err, tc.want) {
			t.Fatalf("unexpected preflight result: %v", err)
		}
		if err != nil && setup != nil {
			t.Fatal("failed preflight returned setup")
		}
		if err == nil && (setup.req.Binding.Scope.UserID != "first" || setup.req.Key != "c305:test:pm") {
			t.Fatal("wrong prepared request")
		}
	}
}

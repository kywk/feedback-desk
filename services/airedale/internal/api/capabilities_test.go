package api

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestClientCapabilities(t *testing.T) {
	h := handler(nil) // Any attempt to open a transaction fails the test.
	t.Setenv("AIREDALE_OIDC_PROVIDER_ID", "")
	t.Setenv("AIREDALE_OIDC_ISSUER", "")
	t.Setenv("AIREDALE_OIDC_CLIENT_ID", "")
	t.Setenv("AIREDALE_OIDC_CLIENT_SECRET", "")
	t.Setenv("AIREDALE_OIDC_REDIRECT_URL", "")

	t.Setenv("AIREDALE_DESKTOP_ISSUER", "")
	features := []any{"receiptLookup.v1", "thread.v1", "followUp.v1", "events.v1", "artifacts.v1", "feedback.v1", "review.v1"}
	checkResponse := func(methods ...any) {
		t.Helper()
		want := object{
			"protocolMajor":        float64(2),
			"loginMethods":         methods,
			"features":             features,
			"minimumClientVersion": "1.0.0",
		}
		for _, credentials := range []bool{false, true} {
			r := httptest.NewRequest("GET", "/api/client-capabilities", nil)
			if credentials {
				r.Header.Set("Authorization", "Bearer synthetic-token")
				r.Header.Set("Cookie", "session=synthetic-user")
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" ||
				w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Set-Cookie") != "" {
				t.Fatalf("unexpected response %d %v", w.Code, w.Header())
			}
			var got object
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %s, want %v", w.Body, want)
			}
		}
	}
	checkResponse("local")
	t.Setenv("AIREDALE_OIDC_PROVIDER_ID", "00000000-0000-7000-8000-000000000001")
	t.Setenv("AIREDALE_OIDC_ISSUER", "https://issuer.invalid")
	t.Setenv("AIREDALE_OIDC_CLIENT_ID", "synthetic-client")
	t.Setenv("AIREDALE_OIDC_CLIENT_SECRET", "synthetic-secret")
	checkResponse("local")
	t.Setenv("AIREDALE_OIDC_REDIRECT_URL", "http://site.invalid/callback")
	checkResponse("local")
	t.Setenv("AIREDALE_OIDC_REDIRECT_URL", "https://site.invalid/callback")
	checkResponse("local", "oidc")
	t.Setenv("AIREDALE_DESKTOP_ISSUER", "https://site.invalid")
	features = append(features, "desktopGrant.v1")
	checkResponse("local", "oidc")
}

func TestClientCapabilitiesRejectsNonGET(t *testing.T) {
	h := handler(nil)
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/client-capabilities", nil))
		if w.Code != 405 || w.Header().Get("Allow") != "GET" || w.Header().Get("Cache-Control") != "no-store" || w.Body.Len() != 0 {
			t.Errorf("%s got %d %v %s", method, w.Code, w.Header(), w.Body)
		}
	}
}

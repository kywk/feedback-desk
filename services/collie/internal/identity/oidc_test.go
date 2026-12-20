package identity

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// Intentionally accepts repeated codes so Collie must enforce one-time state.
func fakeProvider(t *testing.T) func(*client, string) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if e != nil {
		t.Fatal(e)
	}
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(object{"issuer": issuer, "authorization_endpoint": issuer + "/auth", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, Algorithm: "RS256"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		code, _ := url.ParseQuery(r.FormValue("code"))
		if digest(r.FormValue("code_verifier")) != code.Get("code_challenge") {
			w.WriteHeader(400)
			return
		}
		raw, _ := jwt.Signed(signer).Claims(object{"iss": issuer, "sub": code.Get("sub"), "aud": code.Get("aud"), "name": "demo", "email": "demo@example.invalid", "nonce": code.Get("nonce"), "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}).Serialize()
		json.NewEncoder(w).Encode(object{"id_token": raw, "access_token": "synthetic", "token_type": "Bearer"})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	issuer = server.URL
	providerID := id()
	for k, v := range map[string]string{"PROVIDER_ID": providerID, "ISSUER": issuer, "CLIENT_ID": "collie", "REDIRECT_URL": issuer + "/redirect"} {
		t.Setenv("COLLIE_OIDC_"+k, v)
	}
	return func(c *client, u string) {
		flow := func(subject, aud string, want int) object {
			c.key = id()
			start := c.call("POST", "auth/oidc/start", object{"providerId": providerID}, 200)
			auth, _ := url.Parse(start["authorizationUrl"].(string))
			code := auth.Query()
			if subject == "wrong-nonce" {
				code.Set("nonce", "mismatch")
			}
			code.Set("sub", subject)
			code.Set("aud", aud)
			in := object{"state": start["state"], "code": code.Encode()}
			cookies := c.cookies
			c.cookies = map[string]*http.Cookie{}
			c.call("POST", "auth/oidc/callback", in, 401)
			c.cookies = cookies
			result := c.call("POST", "auth/oidc/callback", in, want)
			if want == 200 {
				c.key = id()
				c.call("POST", "auth/oidc/callback", in, 401)
			}
			return result
		}
		if flow("bound", "collie", 200)["userId"] != u {
			t.Fatal("bind")
		}
		c.bearer = ""
		if flow("bound", "collie", 200)["userId"] != u {
			t.Fatal("stable identity")
		}
		flow("other", "wrong", 401)
		flow("wrong-nonce", "collie", 401)
		if flow("other", "collie", 200)["userId"] == u {
			t.Fatal("merged by name or email")
		}
	}
}

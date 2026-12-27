package api

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Only the database is simulated. Exercise the HTTP discovery, token exchange,
// S256 proof and JWKS signature check against a loopback provider.
type loginStore struct {
	pgx.Tx
	initialized, consumed  bool
	state, identity, owner string
}
type loginRow func(...any) error

func (f loginRow) Scan(v ...any) error { return f(v...) }
func (s *loginStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return loginRow(func(v ...any) error {
		switch {
		case strings.Contains(sql, "platform_admin"):
			*v[0].(*bool) = s.initialized
		case strings.Contains(sql, "SELECT EXISTS"):
			*v[0].(*bool) = false
		case strings.Contains(sql, "interval '5 minutes'"):
			if s.consumed || args[0] != s.state {
				return pgx.ErrNoRows
			}
			*v[0].(*time.Time) = time.Now().Add(5 * time.Minute)
		case strings.Contains(sql, "FROM identities"):
			if args[1] != s.identity {
				return pgx.ErrNoRows
			}
			*v[0].(*string) = s.owner
			*v[1].(*bool) = true
		case strings.Contains(sql, "INSERT INTO credentials"):
			*v[0].(*time.Time) = time.Now().Add(time.Hour)
		default:
			panic("unexpected query")
		}
		return nil
	})
}
func (s *loginStore) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "'consumeOidc'"):
		s.consumed = true
	case strings.Contains(sql, "INSERT INTO system_audit") && args[2] == "startOidc":
		s.state = args[3].(string)
	case strings.Contains(sql, "INSERT INTO identities"):
		s.owner = args[1].(string)
		s.identity = args[3].(string)
	}
	return pgconn.CommandTag{}, nil
}

func TestOIDCExchange(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	enc := base64.RawURLEncoding.EncodeToString
	part := func(m object) string { b, _ := json.Marshal(m); return enc(b) }
	client, providerID := "synthetic", id()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "http://" + r.Host
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(object{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
		case "/keys":
			json.NewEncoder(w).Encode(object{"keys": []object{{"kty": "RSA", "kid": "1", "n": enc(key.N.Bytes()), "e": "AQAB"}}})
		case "/token":
			code, err := url.ParseQuery(r.FormValue("code"))
			proof := sha256.Sum256([]byte(r.FormValue("code_verifier")))
			if err != nil || code.Get("code_challenge_method") != "S256" || code.Get("code_challenge") != enc(proof[:]) || r.FormValue("client_id") != client {
				w.WriteHeader(400)
				return
			}
			now := time.Now().Unix()
			signed := part(object{"alg": "RS256", "kid": "1"}) + "." + part(object{"nonce": code.Get("nonce"), "iss": issuer, "sub": "subject", "aud": client, "iat": now, "exp": now + 300})
			h := sha256.Sum256([]byte(signed))
			signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
			if err != nil {
				w.WriteHeader(500)
				return
			}
			json.NewEncoder(w).Encode(object{"id_token": signed + "." + enc(signature)})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	for k, v := range map[string]string{"ISSUER": srv.URL, "PROVIDER_ID": providerID, "CLIENT_ID": client, "CLIENT_SECRET": "", "REDIRECT_URL": "https://app.invalid/callback"} {
		t.Setenv("AIREDALE_OIDC_"+k, v)
	}
	db := &loginStore{initialized: true}
	start := &request{ctx: t.Context(), tx: db, key: id(), op: "startOidc", input: object{"providerId": providerID}}
	startOIDC(start)
	u, err := url.Parse(start.output["authorizationUrl"].(string))
	if err != nil || !start.cookie.HttpOnly || !start.cookie.Secure || u.Query().Get("state") != start.output["state"] {
		t.Fatal("challenge")
	}
	callback := func(cookie *http.Cookie, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/", nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		q := &request{ctx: t.Context(), tx: db, r: r, key: id(), op: "finishOidc", input: object{"state": start.output["state"], "code": u.RawQuery}}
		if want != 200 {
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != want {
					t.Fatal("invalid callback accepted")
				}
			}()
		}
		finishOIDC(q)
		if q.output["userId"] != db.owner || db.identity != "subject" || q.cookie.MaxAge != -1 {
			t.Fatal("identity binding")
		}
	}
	callback(nil, 401)
	callback(start.cookie, 200)
	callback(start.cookie, 401)
}

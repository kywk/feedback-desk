package api

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Trust only the configured issuer. This client supports the authorization
// code flow with S256 and RS256, with no implicit flow or caller-supplied URLs.
type provider struct{ id, issuer, client, secret, redirect string }
type discovery struct {
	Issuer string
	Auth   string `json:"authorization_endpoint"`
	Token  string `json:"token_endpoint"`
	Keys   string `json:"jwks_uri"`
}

func configuredOIDC() (provider, bool) {
	get := func(k string) string { return os.Getenv("AIREDALE_OIDC_" + k) }
	p := provider{get("PROVIDER_ID"), get("ISSUER"), get("CLIENT_ID"), get("CLIENT_SECRET"), get("REDIRECT_URL")}
	return p, uuid7.MatchString(p.id) && p.client != "" && safeEndpoint(p.issuer) && safeEndpoint(p.redirect)
}

func oidcConfig() provider {
	p, ok := configuredOIDC()
	require(ok, 503)
	return p
}
func safeEndpoint(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Hostname() != "" && u.User == nil && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
func (p provider) fetch(ctx context.Context, endpoint string, form url.Values, out any) {
	require(safeEndpoint(endpoint), 503)
	method := "GET"
	if form != nil {
		method = "POST"
	}
	r, e := http.NewRequestWithContext(ctx, method, endpoint, strings.NewReader(form.Encode()))
	require(e == nil, 503)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if p.secret != "" {
			r.SetBasicAuth(url.QueryEscape(p.client), url.QueryEscape(p.secret))
		}
	}
	client := http.Client{Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(r)
	require(e == nil, 503)
	defer resp.Body.Close()
	if form != nil && resp.StatusCode == 400 {
		require(false, 401)
	}
	require(resp.StatusCode == 200, 503)
	b, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	require(e == nil && len(b) < 1<<20 && json.Unmarshal(b, out) == nil, 503)
}
func (p provider) discover(ctx context.Context) discovery {
	var d discovery
	p.fetch(ctx, strings.TrimSuffix(p.issuer, "/")+"/.well-known/openid-configuration", nil, &d)
	require(d.Issuer == p.issuer && safeEndpoint(d.Auth) && safeEndpoint(d.Token) && safeEndpoint(d.Keys), 503)
	return d
}

func (q *request) oidcCookieName(state string) string {
	if q.v2 {
		return "oidc_transaction"
	}
	return cookiePrefix + state
}

const cookiePrefix = "__Host-airedale-oidc-"

func (p provider) state(seed string) string { return hash(seed, p.id, p.issuer, p.client, p.redirect) }
func startOIDC(q *request) {
	fields(q.input, "providerId", "")
	p := oidcConfig()
	require(strings.EqualFold(p.id, q.input["providerId"].(string)), 422)
	var initialized bool
	check(q.row("SELECT EXISTS(SELECT FROM users WHERE platform_admin AND disabled_at IS NULL)").Scan(&initialized))
	require(initialized, 503)
	d := p.discover(q.ctx)
	seed := token()
	state := p.state(seed)
	key := hash(p.id, q.key)
	q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	var used bool
	check(q.row("SELECT EXISTS(SELECT FROM system_audit WHERE action='startOidc' AND actor_ref=$1)", key).Scan(&used))
	require(!used, 409)
	q.systemAudit(key, digest(state))
	q.cookie = &http.Cookie{Name: q.oidcCookieName(state), Value: seed, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: 300}
	u, _ := url.Parse(d.Auth)
	v := u.Query()
	challenge := sha256.Sum256([]byte(digest("pkce:" + seed)))
	for k, x := range map[string]string{"client_id": p.client, "redirect_uri": p.redirect, "scope": "openid", "response_type": "code", "state": state, "nonce": digest("nonce:" + seed), "code_challenge_method": "S256", "code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:])} {
		v.Set(k, x)
	}
	u.RawQuery = v.Encode()
	q.output = object{"state": state, "authorizationUrl": u.String()}
}

func finishOIDC(q *request) {
	fields(q.input, "code state", "")
	p := oidcConfig()
	state := q.input["state"].(string)
	c, e := q.r.Cookie(q.oidcCookieName(state))
	require(e == nil && p.state(c.Value) == state, 401)
	key := digest(state)
	q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	var until time.Time
	e = q.row(`SELECT created_at+interval '5 minutes' FROM system_audit WHERE action='startOidc' AND target_ref=$1
 AND NOT EXISTS(SELECT FROM system_audit WHERE action='consumeOidc' AND target_ref=$1)`, key).Scan(&until)
	require(!errors.Is(e, pgx.ErrNoRows), 401)
	check(e)
	require(time.Now().Before(until), 401)
	ctx, cancel := context.WithTimeout(q.ctx, 12*time.Second)
	defer cancel()
	d := p.discover(ctx)
	var response struct {
		ID string `json:"id_token"`
	}
	form := url.Values{"code": {q.input["code"].(string)}, "redirect_uri": {p.redirect}, "grant_type": {"authorization_code"}, "code_verifier": {digest("pkce:" + c.Value)}}
	if p.secret == "" {
		form.Set("client_id", p.client)
	}
	p.fetch(ctx, d.Token, form, &response)
	var keys keySet
	p.fetch(ctx, d.Keys, nil, &keys)
	sub := p.verify(response.ID, digest("nonce:"+c.Value), keys)
	require(time.Now().Before(until), 401)
	q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,1))", hash(p.issuer, sub))
	var active bool
	e = q.row(`SELECT u.id,u.disabled_at IS NULL AND u.kind='human' FROM identities i JOIN users u ON u.id=i.user_id
 WHERE i.issuer=$1 AND i.subject=$2 FOR UPDATE OF u`, p.issuer, sub).Scan(&q.user, &active)
	if errors.Is(e, pgx.ErrNoRows) {
		q.user = id()
		q.exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','OIDC user',false)", q.user)
		q.exec("INSERT INTO identities(id,user_id,issuer,subject,verified_at) VALUES($1,$2,$3,$4,clock_timestamp())", id(), q.user, p.issuer, sub)
	} else {
		check(e)
		require(active, 401)
	}
	q.exec("INSERT INTO system_audit(id,actor_ref,action,target_ref,trace_id,outcome) VALUES($1,$2,'consumeOidc',$3,$4,'recorded')", id(), q.user, key, q.trace)
	q.cookie = &http.Cookie{Name: c.Name, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1}
	q.issueSession()
}

type keySet struct {
	Keys []struct{ Kid, Kty, Alg, Use, N, E string }
}

func decodePart(s string) []byte {
	b, e := base64.RawURLEncoding.Strict().DecodeString(s)
	require(e == nil, 401)
	return b
}
func (p provider) verify(raw, nonce string, keys keySet) string {
	parts := strings.Split(raw, ".")
	require(len(parts) == 3, 401)
	var header struct {
		Alg, Kid string
		Crit     []string
	}
	require(json.Unmarshal(decodePart(parts[0]), &header) == nil && header.Alg == "RS256" && len(header.Crit) == 0, 401)
	h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	verified := false
	for _, k := range keys.Keys {
		if k.Kty != "RSA" || k.Kid != header.Kid || k.Alg != "" && k.Alg != "RS256" || k.Use != "" && k.Use != "sig" {
			continue
		}
		n := new(big.Int).SetBytes(decodePart(k.N))
		exponent := new(big.Int).SetBytes(decodePart(k.E))
		if n.BitLen() < 2048 || n.BitLen() > 8192 || !exponent.IsInt64() || exponent.Int64() != 65537 {
			continue
		}
		if rsa.VerifyPKCS1v15(&rsa.PublicKey{N: n, E: 65537}, crypto.SHA256, h[:], decodePart(parts[2])) == nil {
			verified = true
			break
		}
	}
	require(verified, 401)
	var claims struct {
		Iss, Sub, Nonce, Azp string
		Aud                  json.RawMessage
		Exp, Iat             int64
	}
	require(json.Unmarshal(decodePart(parts[1]), &claims) == nil, 401)
	now := time.Now().Unix()
	require(claims.Iss == p.issuer && strings.TrimSpace(claims.Sub) != "" && claims.Nonce == nonce && claims.Exp > now && claims.Iat > 0 && claims.Iat <= now+60 && claims.Iat < claims.Exp, 401)
	var aud []string
	var single string
	if json.Unmarshal(claims.Aud, &single) == nil {
		aud = []string{single}
	} else {
		require(json.Unmarshal(claims.Aud, &aud) == nil, 401)
	}
	require((len(aud) == 1 && claims.Azp == "") || claims.Azp == p.client, 401)
	for _, a := range aud {
		if a == p.client {
			return claims.Sub
		}
	}
	require(false, 401)
	return ""
}

package identity

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"
)

// Configuration is fixed at registration. Never discover a request-supplied issuer.
type provider struct{ id, issuer, client, secret, redirect string }

func newProvider() provider {
	get := func(k string) string { return os.Getenv("COLLIE_OIDC_" + k) }
	return provider{strings.ToLower(get("PROVIDER_ID")), get("ISSUER"), get("CLIENT_ID"), get("CLIENT_SECRET"), get("REDIRECT_URL")}
}

func safeEndpoint(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Host != "" && u.User == nil && u.Fragment == "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

func (p provider) discover(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	if !valid(p.id) || !safeEndpoint(p.issuer) || !safeEndpoint(p.redirect) || blank(p.client) {
		return nil, nil, status(503)
	}
	v, e := oidc.NewProvider(ctx, p.issuer)
	if e != nil {
		return nil, nil, status(503)
	}
	ep := v.Endpoint()
	var claims struct {
		Keys string `json:"jwks_uri"`
	}
	if v.Claims(&claims) != nil || !safeEndpoint(claims.Keys) || !safeEndpoint(ep.AuthURL) || !safeEndpoint(ep.TokenURL) {
		return nil, nil, status(503)
	}
	return v, &oauth2.Config{ClientID: p.client, ClientSecret: p.secret, Endpoint: ep, RedirectURL: p.redirect, Scopes: []string{"openid"}}, nil
}

func oidcContext(ctx context.Context) (context.Context, context.CancelFunc) {
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return context.WithTimeout(oidc.ClientContext(ctx, client), 12*time.Second)
}

func (q *request) binding() (subject, error) {
	if len(q.r.Header.Values("Authorization")) == 0 {
		return subject{}, nil
	}
	s, e := authenticate(q, q.tx, q.r)
	if e != nil {
		return subject{}, e
	}
	if s.Kind != "session" {
		return subject{}, status(403)
	}
	return s, nil
}

// Commit to the browser secret, provider and optional session. Only a digest
// is sent in state. PKCE and nonce use separate derivations of the secret.
func (p provider) state(seed, credential string) string {
	return digest(strings.Join([]string{seed, p.id, p.issuer, p.client, p.redirect, credential}, "\x00"))
}

const cookiePrefix = "__Host-collie-oidc-"

func (p provider) start(q *request) (object, error) {
	var in struct{ ProviderID string }
	if q.read(&in, "providerId") != nil || !valid(in.ProviderID) {
		return nil, status(400)
	}
	if !valid(p.id) {
		return nil, status(503)
	}
	if !strings.EqualFold(in.ProviderID, p.id) {
		return nil, status(422)
	}
	var initialized bool
	if e := q.tx.QueryRow(q, "select exists(select from users where platform_admin)").Scan(&initialized); e != nil {
		return nil, e
	}
	if !initialized {
		return nil, status(503)
	}
	s, e := q.binding()
	if e != nil {
		return nil, e
	}
	ctx, cancel := oidcContext(q)
	defer cancel()
	_, cfg, e := p.discover(ctx)
	if e != nil {
		return nil, e
	}
	seed := secret() + "." + strconv.FormatInt(time.Now().Unix(), 10)
	state := p.state(seed, s.CredentialID)
	if e = q.once("browser", "startOidc", digest(state), q.browser()); e != nil {
		return nil, e
	}
	http.SetCookie(q.w, &http.Cookie{Name: cookiePrefix + state, Value: seed, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 300})
	auth := cfg.AuthCodeURL(state, oidc.Nonce(digest("nonce:"+seed)), oauth2.S256ChallengeOption(digest("pkce:"+seed)))
	return object{"authorizationUrl": auth, "state": state}, nil
}

func (p provider) finish(q *request) (object, error) {
	var in struct{ State, Code string }
	if q.read(&in, "state", "code") != nil || blank(in.State) || blank(in.Code) {
		return nil, status(400)
	}
	s, e := q.binding()
	if e != nil {
		return nil, e
	}
	c, e := q.r.Cookie(cookiePrefix + in.State)
	if e != nil || p.state(c.Value, s.CredentialID) != in.State {
		return nil, status(401)
	}
	_, ts, _ := strings.Cut(c.Value, ".")
	start, e := strconv.ParseInt(ts, 10, 64)
	if e != nil || time.Now().Unix()-start >= 300 {
		return nil, status(401)
	}
	key := digest(in.State)
	if _, e = q.tx.Exec(q, "select pg_advisory_xact_lock(hashtextextended($1,0))", key); e != nil {
		return nil, e
	}
	var unused bool
	e = q.tx.QueryRow(q, `select exists(select from system_audit where action='startOidc' and target_ref=$1 and created_at>clock_timestamp()-interval '5 minutes')
 and not exists(select from system_audit where action='consumeOidc' and target_ref=$1)`, key).Scan(&unused)
	if e != nil {
		return nil, e
	}
	if !unused {
		return nil, status(401)
	}
	ctx, cancel := oidcContext(q)
	defer cancel()
	v, cfg, e := p.discover(ctx)
	if e != nil {
		return nil, e
	}
	tok, e := cfg.Exchange(ctx, in.Code, oauth2.VerifierOption(digest("pkce:"+c.Value)))
	if e != nil {
		return nil, status(401)
	}
	raw, _ := tok.Extra("id_token").(string)
	token, e := v.Verifier(&oidc.Config{ClientID: p.client}).Verify(ctx, raw)
	if e != nil || token.Issuer != p.issuer || blank(token.Subject) || token.Nonce != digest("nonce:"+c.Value) || time.Now().Unix()-start >= 300 {
		return nil, status(401)
	}
	var claims struct {
		Authorized string `json:"azp"`
		Name       string `json:"name"`
	}
	if token.Claims(&claims) != nil || (len(token.Audience) > 1 || claims.Authorized != "") && claims.Authorized != p.client {
		return nil, status(401)
	}
	u, e := q.identify(s.UserID, p.issuer, token.Subject, claims.Name)
	if e != nil {
		return nil, e
	}
	if e = audit(q, q.tx, u, "consumeOidc", key, id()); e != nil {
		return nil, e
	}
	http.SetCookie(q.w, &http.Cookie{Name: c.Name, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
	return q.issueSession(u, "finishOidc", key)
}

func (q *request) identify(bind, issuer, sub, name string) (string, error) {
	if _, e := q.tx.Exec(q, "select pg_advisory_xact_lock(hashtextextended($1,1))", digest(issuer+"\x00"+sub)); e != nil {
		return "", e
	}
	var u string
	var active bool
	e := q.tx.QueryRow(q, `select u.id,u.kind='human' and u.disabled_at is null from identities i join users u on u.id=i.user_id where issuer=$1 and subject=$2 for share of u`, issuer, sub).Scan(&u, &active)
	if e == nil {
		if !active {
			return "", status(401)
		}
		if bind != "" && bind != u {
			return "", status(409)
		}
		return u, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return "", e
	}
	u = bind
	if u == "" {
		u = id()
		if blank(name) {
			name = "OIDC user"
		}
		if _, e = q.tx.Exec(q, "insert into users(id,kind,display_name,platform_admin) values($1,'human',$2,false)", u, name); e != nil {
			return "", e
		}
	}
	_, e = q.tx.Exec(q, "insert into identities(id,user_id,issuer,subject,verified_at) values($1,$2,$3,$4,clock_timestamp())", id(), u, issuer, sub)
	return u, e
}

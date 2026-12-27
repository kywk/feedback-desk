package api

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestUnifiedRoutes(t *testing.T) {
	h := handler(nil)
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/organizations/" + id() + "/templates/invalid", "", 400},
		{"POST", "/workspaces/" + id() + "/templates", `{"defaults":{"minimumConfidence":null}}`, 400},
		{"GET", "/workspaces/" + id() + "/reports", "", 400},
		{"GET", "/workspaces/" + id() + "/reports?from=2026-01-01&until=2026-01-02", "", 400},
		{"GET", "/workspaces/" + id() + "/reports?from=2026-01-01T00:00:00Z&until=2026-01-01T00:00:00Z", "", 400},
		{"GET", "/workspaces/" + id() + "/reports?from=2026-01-01T00:00:00Z&until=2026-01-01T01:00:00%2B08:00", "", 400},
		{"GET", "/workspaces/" + id() + "/reports?from=a&from=b", "", 400},
		{"GET", "/workspaces/" + id() + "/audit?keyword=hidden", "", 400},
		{"GET", "/workspaces/" + id() + "/audit?limit=101", "", 400},
		{"GET", "/workspaces", "", 404},
		{"GET", "/workspaces/" + id() + "/external-accounts/invalid", "", 400},
		{"GET", "/workspaces/" + id() + "/knowledge/invalid", "", 400},
		{"GET", "/workspaces/" + id() + "/knowledge?keyword=x&keyword=y", "", 400},
		{"GET", "/workspaces/" + id() + "/cases?keyword=x", "", 400},
		{"GET", "/workspaces/" + id() + "/changes?limit=2", "", 400},
		{"POST", "/workspaces/" + id() + "/sources", `{"intervalSeconds":1.5}`, 400},
		{"GET", "/projects", "", 404},
		{"GET", "/organizations/" + id() + "/secrets/invalid", "", 400},
		{"POST", "/organizations/" + id() + "/secrets", `{"value":"hidden","value":"other"}`, 400},
		{"POST", "/organizations/" + id() + "/connections/" + id() + "/probe", "{}", 400},
		{"GET", "/organizations/" + id() + "/connections/invalid", "", 400},
		{"DELETE", "/workspaces/" + id() + "/connection-grants/invalid", "", 400},
		{"GET", "/workspaces/" + id() + "/repositories/invalid", "", 400},
		{"GET", "/workspaces/" + id() + "/repositories?limit=1", "", 400},
		{"POST", "/workspaces/" + id() + "/repositories", `{"rules":[{"riskFloor":1.1}]}`, 400},
		{"POST", "/workspaces/" + id() + "/repositories", `{"rules":[{"riskFloor":1,"riskFloor":0}]}`, 400},
		{"POST", "/workspaces/" + id() + "/public/sessions", "{}", 400},
		{"GET", "/workspaces/" + id() + "/tickets/not-a-uuid", "", 400},
		{"GET", "/organizations/not-a-uuid/members", "", 400},
		{"POST", "/auth/local", `{"login":"a","login":"b","password":"hidden"}`, 400},
		{"POST", "/auth/session/workspace", `{"workspaceId":"a","workspaceId":"b"}`, 400},
		{"POST", "/auth/local", `{}{}`, 400},
		{"GET", "/me?workspaceId=other", "", 400},
	} {
		r := httptest.NewRequest(tc.method, "/api/v1"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Idempotency-Key", "test")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "hidden") {
			t.Fatalf("%s status %d", tc.path, w.Code)
		}
		if tc.status == 400 && (w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "bad_request")) {
			t.Fatal("unsafe error")
		}
	}
}

func TestKnowledgeQuery(t *testing.T) {
	r := httptest.NewRequest("GET", "/?keyword=label&cursor=page&limit=2", nil)
	q := request{op: "searchKnowledge", r: r}
	q.parse(httptest.NewRecorder())
	if q.limit != 2 || q.query.Get("keyword") != "label" || q.query.Get("cursor") != "page" {
		t.Fatal("knowledge search parameters")
	}
}

func TestManagementInputs(t *testing.T) {
	for _, tc := range []struct{ op, body, required string }{
		{"probeConnection", "", ""},
		{"createSource", `{"intervalSeconds":60}`, "intervalSeconds"},
		{"proposeKnowledge", `{"sourceRefs":["ticket"]}`, "sourceRefs"},
		{"createCase", `{"ticketIds":["first","second"]}`, "ticketIds"},
		{"grantConnection", `{"actions":["read"]}`, "actions"},
		{"updateConnection", `{"enabled":false}`, "enabled"},
		{"createRepository", `{"stack":[],"dependencies":[],"rules":[{"riskFloor":0,"sources":[],"modules":[],"keywords":[]}]}`, "stack dependencies rules"},
	} {
		t.Run(tc.op, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
			r.Header.Set("Idempotency-Key", "test")
			q := request{op: tc.op, r: r}
			q.parse(httptest.NewRecorder())
			fields(q.input, tc.required, "")
			if tc.op == "createRepository" {
				fields(q.input["rules"].([]object)[0], "riskFloor sources modules keywords", "")
			}
		})
	}
	for _, op := range []string{"createSecret", "rotateSecret"} {
		q := request{op: op, secretProof: "synthetic", match: `"v1"`, input: object{"value": "hidden"}}
		proof := q.fingerprint()
		q.input = nil
		if proof != q.fingerprint() {
			t.Fatal("raw input used in secret fingerprint")
		}
		q.secretProof = "other"
		if proof == q.fingerprint() {
			t.Fatal("ignored vault proof")
		}
		q.secretProof = "synthetic"
		q.match = `"v2"`
		if proof == q.fingerprint() {
			t.Fatal("ignored version")
		}
	}
}

func TestManagementIsNotSourceAccess(t *testing.T) {
	for _, role := range []string{"workspace_admin", "organization_admin", "platform_admin"} {
		q := request{platformAdmin: true, roles: []string{role}, kind: "session"}
		if q.team() || q.editor() || canIssue(q.roles, []string{"tickets:read"}) || canIssue(q.roles, []string{"tickets:write"}) {
			t.Fatal(role)
		}
	}
	service := request{kind: "service", roles: []string{"developer"}}
	if service.team() || service.editor() {
		t.Fatal("service inherited human access")
	}
	if !canIssue(service.roles, []string{"tickets:read"}) || canIssue([]string{"viewer"}, []string{"tickets:read", "tickets:write"}) {
		t.Fatal("scope intersection")
	}
}

func TestOIDCProof(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	enc := base64.RawURLEncoding.EncodeToString
	part := func(m object) string {
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		return enc(b)
	}
	p := provider{issuer: "https://issuer.invalid", client: "app"}
	var keys keySet
	b, _ := json.Marshal(object{"keys": []object{{"kid": "key", "kty": "RSA", "n": enc(key.N.Bytes()), "e": "AQAB"}}})
	if json.Unmarshal(b, &keys) != nil {
		t.Fatal("jwks")
	}
	now := time.Now().Unix()
	for _, tc := range []struct {
		field string
		value any
	}{
		{"", nil}, {"iss", "https://other.invalid"}, {"aud", "different"}, {"nonce", "other"}, {"sub", " "}, {"exp", now - 1}, {"azp", "other"}, {"aud", []string{"app", "other"}}, {"signature", nil},
	} {
		name := "valid"
		if tc.field != "" {
			name = "reject_" + tc.field
		}
		t.Run(name, func(t *testing.T) {
			claims := object{"iss": p.issuer, "sub": "subject", "aud": p.client, "nonce": "nonce", "exp": now + 300, "iat": now}
			if tc.field != "" {
				claims[tc.field] = tc.value
			}
			signed := part(object{"alg": "RS256", "kid": "key"}) + "." + part(claims)
			h := sha256.Sum256([]byte(signed))
			sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
			if e != nil {
				t.Fatal(e)
			}
			if tc.field == "signature" {
				sig[0] ^= 1
			}
			if tc.field != "" {
				defer func() {
					f, ok := recover().(failure)
					if !ok || statusOf(f.err) != 401 {
						t.Fatal("accepted invalid proof")
					}
				}()
			}
			if p.verify(signed+"."+enc(sig), "nonce", keys) != "subject" {
				t.Fatal("subject")
			}
		})
	}
	if p.state("seed") == p.state("other") || safeEndpoint("http://issuer.invalid") {
		t.Fatal("browser or endpoint binding")
	}
}

// Only run against a dedicated empty migrated fixture with account operator credentials.
func TestUnifiedPostgres(t *testing.T) {
	dsn := os.Getenv("AIREDALE_U103_EMPTY_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated U1-03 PostgreSQL")
	}
	pool, e := pgxpool.New(t.Context(), dsn)
	if e != nil {
		t.Fatal("pool")
	}
	defer pool.Close()
	h, e := New(t.Context(), pool)
	if e != nil {
		t.Fatal("schema")
	}
	admin := Account{Login: "admin", DisplayName: "Admin", Password: token()}
	init, e := Bootstrap(t.Context(), pool, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "synthetic", KeyPrefix: "S", Admin: admin})
	if e != nil {
		t.Fatal("bootstrap")
	}
	var tag string
	call := func(want int, method, path, auth, match string, body object) object {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &buf)
		r.Header.Set("Idempotency-Key", id())
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		var m object
		if json.Unmarshal(w.Body.Bytes(), &m) != nil || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response")
		}
		return m
	}
	org := "/organizations/" + init["organizationId"].(string)
	ws := "/workspaces/" + init["workspaceId"].(string)
	login := func(a Account) string {
		return call(200, "POST", "/auth/local", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
	}
	selectWS := func(old string) string {
		t.Helper()
		call(200, "GET", "/auth/session", old, "", nil)
		match := tag
		data := object{"workspaceId": init["workspaceId"]}
		call(428, "POST", "/auth/session/workspace", old, "", data)
		call(412, "POST", "/auth/session/workspace", old, `"stale"`, data)
		next := call(200, "POST", "/auth/session/workspace", old, match, data)
		call(401, "GET", "/auth/session", old, "", nil)
		return next["accessToken"].(string)
	}
	checkRetention := func(bearer string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1"+ws+"/retention", nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("retention got %d want %d", w.Code, want)
		}
	}
	old := login(admin)
	checkRetention(old, 403)
	call(200, "GET", "/organizations", old, "", nil)
	call(200, "GET", org+"/workspaces", old, "", nil)
	call(200, "GET", ws, old, "", nil)
	call(403, "GET", ws+"/members", old, "", nil)
	a := selectWS(old)
	checkRetention(old, 401)
	checkRetention(a, 200)
	root := ws + "/retention"
	call(200, "GET", root, a, "", nil)
	first := tag
	call(428, "PUT", root+"/policy", a, "", object{"days": 2})
	call(202, "PUT", root+"/organization-policy", a, first, object{"days": 3})
	call(412, "PUT", root+"/policy", a, first, object{"days": 2})
	if call(200, "GET", root, a, "", nil)["days"] != float64(3) {
		t.Fatal("organization default")
	}
	call(202, "PUT", root+"/policy", a, tag, object{"days": 2})
	if call(200, "GET", root, a, "", nil)["days"] != float64(2) {
		t.Fatal("workspace override")
	}
	policy := tag
	preview := call(202, "POST", root+"/preview", a, policy, object{"before": time.Now().UTC()})
	if preview["count"] != float64(0) {
		t.Fatal("unexpected candidates")
	}
	execute := object{"previewId": preview["previewId"]}
	call(202, "POST", root+"/execute", a, policy, execute)
	call(409, "POST", root+"/execute", a, policy, execute)
	call(403, "GET", "/workspaces/"+id()+"/members", a, "", nil)
	principal := call(200, "GET", "/me", a, "", nil)
	if principal["workspaceId"] != init["workspaceId"] {
		t.Fatal("scope")
	}
	issue := func(user, kind string, want int) object {
		return call(want, "POST", ws+"/tokens", a, "", object{"kind": kind, "scopes": []string{"tickets:read"}, "userId": user, "expiresAt": time.Now().Add(time.Hour)})
	}
	issue(principal["userId"].(string), "api", 403)
	for _, prefix := range []string{org, ws} {
		path := prefix + "/members/" + principal["userId"].(string)
		call(200, "GET", path, a, "", nil)
		call(409, "DELETE", path, a, tag, nil)
	}
	other := call(200, "POST", org+"/workspaces", a, "", object{"name": "Other", "slug": "other", "autoTriage": false, "confirmationPolicy": object{"reminderDays": []int{2, 4}, "expireAfterDays": nil}})
	if other["autoTriage"] != false {
		t.Fatal("policy")
	}
	call(200, "GET", "/auth/session", a, "", nil)
	switched := call(200, "POST", "/auth/session/workspace", a, tag, object{"workspaceId": other["workspaceId"]})["accessToken"].(string)
	checkRetention(a, 401)
	checkRetention(switched, 403)
	call(401, "GET", ws+"/members", a, "", nil)
	call(403, "GET", ws+"/members", switched, "", nil)
	a = selectWS(switched)
	service := call(200, "POST", org+"/service-accounts", a, "", object{"displayName": "service"})["userId"].(string)
	human := Account{DisplayName: "Member", Login: "user", Password: token()}
	user := call(200, "POST", org+"/users", a, "", object{"displayName": human.DisplayName, "login": human.Login, "password": human.Password})["userId"].(string)
	for _, target := range []string{service, user} {
		path := ws + "/members/" + target
		call(200, "GET", path, a, "", nil)
		call(200, "PUT", path, a, tag, object{"roles": []string{"developer"}})
	}
	issued := issue(service, "service", 200)
	tokenPath := ws + "/tokens/" + issued["metadata"].(object)["tokenId"].(string)
	call(200, "GET", tokenPath, a, "", nil)
	call(200, "DELETE", tokenPath, a, tag, nil)
	call(401, "GET", "/me", issued["accessToken"].(string), "", nil)
	s := issue(service, "service", 200)["accessToken"].(string)
	call(200, "GET", "/me", s, "", nil)
	call(401, "GET", "/auth/session", s, "", nil)
	b := selectWS(login(human))
	grantMCP := func(session, owner, kind string, want int) object {
		return call(want, "POST", ws+"/tokens", session, "", object{"kind": kind, "scopes": []string{"mcp"}, "userId": owner, "expiresAt": time.Now().Add(time.Hour)})
	}
	grantMCP(a, principal["userId"].(string), "api", 403)
	grantMCP(a, service, "service", 400)
	grantMCP(a, user, "api", 403)
	reportToken := grantMCP(b, user, "cli", 200)["accessToken"].(string)
	checkDiscovery := func(path, bearer string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"jsonrpc":"2.0","method":"tools/list","id":1}`))
		r.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || want == 200 && !strings.Contains(w.Body.String(), `"tools":[]`) {
			t.Fatalf("%s discovery got %d want %d", path, w.Code, want)
		}
	}
	checkDiscovery("/mcp", reportToken, 200)
	checkDiscovery("/mcp", s, 403)
	checkDiscovery("/api/v1/agents/claims", reportToken, 401)
	for _, target := range []string{service, user} {
		path := ws + "/members/" + target
		call(200, "GET", path, a, "", nil)
		call(200, "DELETE", path, a, tag, nil)
	}
	checkDiscovery("/mcp", reportToken, 401)
	call(401, "GET", "/me", s, "", nil)
	call(404, "GET", ws+"/tokens", b, "", nil)
	path := ws + "/members/" + user
	call(200, "GET", path, a, "", nil)
	call(200, "PUT", path, a, tag, object{"roles": []string{"reporter"}})
	call(404, "GET", ws+"/tokens", b, "", nil)
	call(200, "GET", ws+"/tokens", selectWS(b), "", nil)
	call(200, "GET", "/auth/session", a, "", nil)
	call(200, "DELETE", "/auth/session", a, tag, nil)
	call(401, "GET", "/me", a, "", nil)
}

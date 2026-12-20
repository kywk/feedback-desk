package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPassword(t *testing.T) {
	a, e := HashPassword("synthetic")
	b, _ := HashPassword("synthetic")
	if e != nil || a == b || !matches("synthetic", a) || matches("wrong", a) {
		t.Fatal("password")
	}
}

type client struct {
	t                *testing.T
	mux              *http.ServeMux
	cookies          map[string]*http.Cookie
	key, tag, bearer string
}

func (c *client) call(method, path string, body object, want int) object {
	c.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "/api/v1/"+path, bytes.NewReader(b))
	for _, v := range c.cookies {
		r.AddCookie(v)
	}
	if c.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	if c.key == "" {
		c.key = id()
	}
	r.Header.Set("Idempotency-Key", c.key)
	if c.tag != "" {
		r.Header.Set("If-Match", c.tag)
	}
	w := httptest.NewRecorder()
	c.mux.ServeHTTP(w, r)
	if want != w.Code || w.Header().Get("Cache-Control") != "no-store" {
		c.t.Fatalf("%s %s got %d, want %d", method, path, w.Code, want)
	}
	c.tag = w.Header().Get("ETag")
	for _, v := range w.Result().Cookies() {
		if v.MaxAge >= 0 {
			c.cookies[v.Name] = v
		}
	}
	var out object
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		c.t.Fatal("bad JSON")
	}
	return out
}

func TestIdentity(t *testing.T) {
	if len(os.Getenv("COLLIE_IDENTITY_FRESH")) != 64 {
		t.Skip("run sh internal/identity/test-postgres.sh")
	}
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pool, e := pgxpool.New(ctx, os.Getenv("COLLIE_DATABASE_URL"))
	must(e)
	defer pool.Close()
	var empty bool
	must(pool.QueryRow(ctx, "select not exists(select from users) and not exists(select from organizations)").Scan(&empty))
	if !empty {
		t.Fatal("expected empty database")
	}
	bin := t.TempDir() + "/admin"
	must(exec.Command("go", "build", "-o", bin, "../../cmd/collie-admin").Run())
	pw := secret()
	for _, path := range []string{"db/missing.json", "../airedale/db/manifest.json"} {
		bad := exec.Command(bin, "bootstrap", "demo")
		bad.Dir = "../.."
		bad.Env = append(os.Environ(), "DB_MANIFEST="+path)
		bad.Stdin = strings.NewReader(pw)
		out, err := bad.CombinedOutput()
		if err == nil || strings.TrimSpace(string(out)) != "database verification failed" {
			t.Fatal("invalid manifest accepted")
		}
		must(pool.QueryRow(ctx, "select not exists(select from users) and not exists(select from organizations) and not exists(select from system_audit)").Scan(&empty))
		if !empty {
			t.Fatal("verification failure wrote data")
		}
	}

	results := make(chan string, 2)
	for i := range 2 {
		go func() {
			cmd := exec.Command(bin, "bootstrap", "demo")
			cmd.Dir = "../.."
			if i == 1 {
				cmd.Env = append(os.Environ(), "DB_MANIFEST=./db/manifest.json")
			}
			cmd.Stdin = strings.NewReader(pw)
			out, _ := cmd.Output()
			results <- strings.TrimSpace(string(out))
		}()
	}
	org := <-results + <-results
	if !valid(org) {
		t.Fatal("expected one bootstrap")
	}
	mock := fakeProvider(t)
	mux := http.NewServeMux()
	Register(mux, pool)
	c := &client{t: t, mux: mux, cookies: map[string]*http.Cookie{}}
	c.call("POST", "auth/local", object{"login": "demo", "password": "wrong"}, 401)
	login := object{"login": "demo", "password": pw}
	res := c.call("POST", "auth/local", login, 200)
	c.call("POST", "auth/local", login, 409)
	fresh := &client{t: t, mux: mux, cookies: map[string]*http.Cookie{}, key: c.key}
	fresh.call("POST", "auth/local", login, 409)
	session := res["accessToken"].(string)
	u := res["userId"].(string)
	c.bearer = session
	if c.call("GET", "me", nil, 200)["platformAdmin"] != true {
		t.Fatal("not admin")
	}
	mock(c, u)
	c.bearer = session
	w, service, other, foreign := id(), id(), id(), id()
	scoped := func(o, workspace string, fn func(pgx.Tx)) {
		tx, e := begin(ctx, pool)
		must(e)
		defer tx.Rollback(ctx)
		must(scope(ctx, tx, u, o, workspace))
		fn(tx)
		must(tx.Commit(ctx))
	}
	scoped(org, w, func(tx pgx.Tx) {
		run := func(sql string, args ...any) { _, e := tx.Exec(ctx, sql, args...); must(e) }
		run("insert into organizations(id,name,slug,state) values($1,'foreign','foreign','active')", other)
		run("insert into users(id,kind,display_name,platform_admin) values($1,'service','demo',false)", service)
		run("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", id(), org, service)
		run("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','D',1,false)", w, org)
		for user, role := range map[string]string{u: "admin", service: "developer"} {
			mid := id()
			run("insert into workspace_members(id,organization_id,workspace_id,member_id,state) select $1,$2,$3,id,'active' from organization_members where user_id=$4", mid, org, w, user)
			run("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), org, w, mid, role)
		}
	})
	scoped(other, foreign, func(tx pgx.Tx) {
		_, e := tx.Exec(ctx, "insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','D',1,false)", foreign, other)
		must(e)
	})
	c.call("GET", "workspaces/"+foreign+"/tokens", nil, 404)
	path := "workspaces/" + w + "/tokens"
	issue := object{"userId": u, "kind": "cli", "scopes": []string{"tickets:read"}, "expiresAt": time.Now().Add(time.Hour)}
	issued := c.call("POST", path, issue, 200)
	c.call("POST", path, issue, 409)
	raw := issued["accessToken"].(string)
	one := path + "/" + issued["metadata"].(map[string]any)["tokenId"].(string)
	c.bearer = raw
	c.call("GET", "workspaces/"+foreign+"/tokens", nil, 404)
	c.call("GET", "me", nil, 200)
	c.call("GET", "auth/session", nil, 403)
	c.call("POST", path, issue, 403)
	c.bearer = session
	c.key = id()
	issue["kind"] = "service"
	issue["userId"] = service
	srv := c.call("POST", path, issue, 200)["accessToken"].(string)
	c.bearer = srv
	if c.call("GET", "me", nil, 200)["kind"] != "service" {
		t.Fatal("service")
	}
	c.call("GET", path, nil, 403)
	_, e = pool.Exec(ctx, "update users set disabled_at=now() where id=$1", service)
	must(e)
	c.call("GET", "me", nil, 401)
	c.bearer = session
	principal := func(token string) (Principal, error) {
		r := httptest.NewRequest("GET", "/api/v1/me", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		return Authenticate(r, pool)
	}
	global, e := principal(session)
	must(e)
	if global.Kind != "session" || global.OrganizationID != "" || global.WorkspaceID != "" || !global.PlatformAdmin {
		t.Fatal("invalid session scope")
	}
	issue["userId"] = u
	issue["kind"] = "inspection"
	c.key = id()
	c.call("POST", path, issue, 400)
	issue["scopes"] = []string{"inspection:write"}
	inspection := c.call("POST", path, issue, 200)["accessToken"].(string)
	c.key = id()
	issue["kind"] = "api"
	issue["scopes"] = []string{"tickets:read", "tickets:write"}
	api := c.call("POST", path, issue, 200)["accessToken"].(string)
	p, e := principal(api)
	must(e)
	if p.UserID != u || p.WorkspaceID != w || p.OrganizationID != org || p.Kind != "api" || p.PlatformAdmin || len(p.Scopes) != 2 {
		t.Fatal("api scope")
	}
	scoped(org, w, func(tx pgx.Tx) {
		var data string
		must(tx.QueryRow(ctx, `select concat((select json_agg(a) from system_audit a),(select json_agg(b) from audit_logs b),(select json_agg(c) from operation_receipts c),(select json_agg(d) from api_tokens d),(select json_agg(f) from credentials f))`).Scan(&data))
		for _, v := range []string{pw, session, raw, api, srv, inspection} {
			if strings.Contains(data, v) {
				t.Fatal("plaintext persisted")
			}
		}
		var mid string
		must(tx.QueryRow(ctx, "delete from member_roles where role='admin' returning member_id").Scan(&mid))
		_, e := tx.Exec(ctx, "insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'viewer')", id(), org, w, mid)
		must(e)
	})
	p, e = principal(api)
	must(e)
	if len(p.Scopes) != 1 || p.Scopes[0] != "tickets:read" {
		t.Fatal("stale scopes")
	}
	if _, e = principal(inspection); e == nil {
		t.Fatal("stale inspection access")
	}
	c.call("POST", path, issue, 403)
	issue["kind"] = "service"
	issue["userId"] = service
	c.call("POST", path, issue, 403)
	page := c.call("GET", path+"?limit=1", nil, 200)
	if page["nextCursor"] == nil {
		t.Fatal("pagination")
	}
	c.call("DELETE", one, nil, 428)
	c.tag = "\"old\""
	c.call("DELETE", one, nil, 412)
	c.call("GET", one, nil, 200)
	c.call("DELETE", one, nil, 200)
	c.bearer = raw
	c.call("GET", "me", nil, 401)
	c.bearer = session
	c.call("GET", "auth/session", nil, 200)
	c.call("DELETE", "auth/session", nil, 200)
	c.call("GET", "me", nil, 401)
	var count int
	must(pool.QueryRow(ctx, "select count(*) from api_tokens").Scan(&count))
	if count != 0 {
		t.Fatal("scope leaked")
	}
}

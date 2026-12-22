package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConnectionProbe(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "HEAD" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unsafe probe")
		}
		if r.URL.Path == "/ok" {
			w.WriteHeader(204)
			return
		}
		http.Redirect(w, r, "/other", 302)
	}))
	defer server.Close()
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", server.URL)
	for _, raw := range []string{server.URL + "/", server.URL + "?token=x", "https://x@" + server.URL[8:], "http://example.invalid"} {
		if probeEndpoint(t.Context(), raw, server.Client().Transport) != "denied" {
			t.Fatal("endpoint escaped allowlist")
		}
	}
	if probeEndpoint(t.Context(), server.URL, server.Client().Transport) != "denied" || calls.Load() != 1 {
		t.Fatal("redirect followed")
	}
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", server.URL+"/ok")
	if probeEndpoint(t.Context(), server.URL+"/ok", server.Client().Transport) != "healthy" {
		t.Fatal("healthy HEAD")
	}
}

// Disposable V1 database only. Provision the synthetic org and secret below
// as owner before running with collie_app. No secret read permission is needed.
func TestConnectionManagement(t *testing.T) {
	dsn := os.Getenv("T05_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated T05_TEST_DATABASE_URL")
	}
	const foreignOrg = "00000000-0000-7000-8000-000000000007"
	const foreignSecret = "00000000-0000-7000-8000-000000000008"
	const org = "00000000-0000-7000-8000-000000000005"
	const secret = "00000000-0000-7000-8000-000000000006"
	ctx := context.Background()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal("pool")
	}
	defer pool.Close()
	user, member, ws, other, token := uuid(), uuid(), uuid(), uuid(), uuid()
	hash := sha256.Sum256([]byte(token))
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal("begin")
	}
	defer tx.Rollback(ctx)
	s := request{ctx: ctx, tx: tx}
	s.actor.UserID = user
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(s.scope(org, ""))
	must(s.exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", user))
	must(s.exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", uuid(), user, base64.RawURLEncoding.EncodeToString(hash[:])))
	must(s.exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", member, org, user))
	for _, w := range []string{ws, other} {
		must(s.exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,$3,'demo','active','D',1,false)", w, org, w))
	}
	must(tx.Commit(ctx))
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", server.URL+",https://demo.invalid")
	mux := http.NewServeMux()
	RegisterConnections(mux, pool)
	var tag string
	call := func(method, path, body, key, match string, want int) object {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, r)
		if out.Code != want {
			t.Fatalf("%s %s want %d got %d", method, path, want, out.Code)
		}
		tag = out.Header().Get("ETag")
		var v object
		must(json.Unmarshal(out.Body.Bytes(), &v))
		return v
	}
	get := func(path string) object { t.Helper(); return call("GET", path, "", "", "", 200) }
	c := "/organizations/" + org + "/connections"
	g := "/workspaces/" + ws + "/connection-grants"
	h := "/workspaces/" + other + "/connection-grants"
	body := `{"kind":"jira","name":"` + user + `","endpoint":"` + server.URL + `","secretRef":"` + secret + `"}`
	call("GET", "/organizations/"+foreignOrg+"/connections", "", "", "", 404)
	call("POST", c, strings.Replace(body, secret, foreignSecret, 1), uuid(), "", 404)
	call("POST", c, body[:len(body)-1]+`,"name":"other"}`, uuid(), "", 400)
	call("POST", c, strings.Replace(body, secret, uuid(), 1), uuid(), "", 404)
	call("POST", c, strings.Replace(body, server.URL, "https://other.invalid", 1), uuid(), "", 422)
	id := call("POST", c, body, "create", "", 200)["connectionId"].(string)
	// AI connection, stale probe and catalog invalidation in the same tenant.
	func() {
		t.Setenv("COLLIE_AI_PROBE_CIDRS", "0.0.0.0/0")
		a2a := strings.Replace(strings.Replace(body, "jira", "a2a", 1), user, uuid(), 1)
		call("POST", c, a2a, uuid(), "", 422)
		a2a = a2a[:len(a2a)-1] + `,"authScheme":"bearer"}`
		call("POST", c, strings.Replace(a2a, "bearer", "basic", 1), uuid(), "", 422)
		call("POST", c, strings.Replace(a2a, "a2a", "llm", 1), uuid(), "", 422)
		created := call("POST", c, a2a, uuid(), "", 200)
		aid := created["connectionId"].(string)
		ap := c + "/" + aid
		checks := created["checks"].(map[string]any)
		if created["authScheme"] != "bearer" || created["version"] != float64(1) || len(checks) != 7 {
			t.Fatal("AI response")
		}
		for _, v := range checks {
			if v != "unknown" {
				t.Fatal("unverified permission")
			}
		}
		get(ap)
		pending := connectionRequest{probe: true, request: request{ctx: ctx, actor: s.actor, org: org, id: aid, resource: "connection", key: uuid(), match: tag}}
		must(pool.QueryRow(ctx, "select id::text from credentials where user_id=$1", user).Scan(&pending.actor.CredentialID))
		_, _, err := pending.transaction(pool, "POST")
		must(err)
		if pending.probeURL != server.URL || pool.Stat().AcquiredConns() != 0 {
			t.Fatal("probe holds transaction")
		}
		result := call("POST", ap+"/probe", "", uuid(), tag, 200)
		if result["failureReason"] != "denied" || result["checks"].(map[string]any)["transport"] != "denied" {
			t.Fatal("network policy")
		}
		pending.probeOutcome = "healthy"
		if _, _, err = pending.transaction(pool, "POST"); err != problem("stale_version") {
			t.Fatal("stale probe", err)
		}
		actions := `{"connectionId":"` + aid + `","resourceRef":"fixture","actions":["read","discover","invoke","cancel"]}`
		sub := strings.Replace(actions, `"cancel"`, `"cancel","create_subproject"`, 1)
		call("POST", g, sub, uuid(), "", 422)
		corgi := call("POST", c, strings.Replace(strings.Replace(body, "jira", "corgi", 1), user, uuid(), 1), uuid(), "", 200)
		call("POST", g, strings.Replace(sub, aid, corgi["connectionId"].(string), 1), uuid(), "", 200)
		ag := call("POST", g, actions, uuid(), "", 200)["grantId"].(string)
		label := get(g + "/" + ag)
		if label["serviceName"] != created["name"] || label["serviceKind"] != "a2a" || label["endpoint"] != nil || label["secretRef"] != nil {
			t.Fatal("expected only the granted service label and kind")
		}
		fixture, err := pool.Begin(ctx)
		must(err)
		defer fixture.Rollback(ctx)
		s.tx = fixture
		must(s.scope(org, ws))
		provider := uuid()
		must(s.exec(`insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,endpoint_mode,enabled,config) values($1,$2,$3,$4,'external','a2a_1.0',true,'{}')`, provider, org, ws, ag))
		must(s.exec(`insert into ai_catalogs(id,organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref,state,last_success_at) values($1,$2,$3,$4,1,1,2,'fixture','ready',now())`, uuid(), org, ws, provider))
		must(fixture.Commit(ctx))
		update := `{"name":"` + uuid() + `","endpoint":"` + server.URL + `","enabled":true,"secretRef":"` + secret + `","authScheme":"api_key"}`
		get(c + "/" + id)
		call("PUT", c+"/"+id, update, "", tag, 422)
		get(ap)
		changed := call("PUT", ap, update, "", tag, 200)
		if changed["authScheme"] != "api_key" || changed["health"] != "unknown" || changed["version"] != float64(3) || get(g + "/" + ag)["revokedAt"] == nil {
			t.Fatal("auth rotation")
		}
		verify, err := pool.Begin(ctx)
		must(err)
		defer verify.Rollback(ctx)
		s.tx = verify
		must(s.scope(org, ws))
		var stale bool
		must(s.row("select state='stale' from ai_catalogs where provider_id=$1", provider).Scan(&stale))
		if !stale {
			t.Fatal("catalog still ready")
		}
	}()
	if call("POST", c, body, "create", "", 200)["connectionId"] != id {
		t.Fatal("replay")
	}
	call("POST", c, strings.Replace(body, "jira", "git", 1), "create", "", 409)
	private := strings.Replace(body, user, uuid(), 1)
	pid := call("POST", c, private[:len(private)-1]+`,"privateWorkspaceId":"`+ws+`"}`, uuid(), "", 200)["connectionId"].(string)
	get(c + "/" + pid)
	if get(c + "?limit=1")["nextCursor"] == nil {
		t.Fatal("pagination")
	}
	grant := `{"connectionId":"` + id + `","resourceRef":"internal-project","actions":["read"],"mode":"api"}`
	call("POST", h, strings.Replace(grant, id, pid, 1), uuid(), "", 404)
	gid := call("POST", g, grant, "grant", "", 200)["grantId"].(string)
	call("POST", g, grant, uuid(), "", 409)
	hid := call("POST", h, grant, "grant", "", 200)["grantId"].(string)
	tx, e = pool.Begin(ctx)
	must(e)
	defer tx.Rollback(ctx)
	s.tx = tx
	var visible bool
	must(s.row("select exists(select from connection_grants where id=$1)", gid).Scan(&visible))
	if visible {
		t.Fatal("missing RLS scope")
	}
	must(s.scope(org, ws))
	must(s.exec(`insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch)
 values($1,$2,$3,$4,'jira','poll','manual','{}','{read}',now(),1)`, uuid(), org, ws, gid))
	must(tx.Commit(ctx))
	path := g + "/" + gid
	call("GET", h+"/"+gid, "", "", "", 404)
	if get(path)["mode"] != "api" {
		t.Fatal("mode")
	}
	old := tag
	call("DELETE", path, "", "", "", 428)
	call("DELETE", path, "", "", old, 200)
	call("DELETE", path, "", "", old, 412)
	if get(path)["revokedAt"] == nil || get(h + "/" + hid)["revokedAt"] != nil {
		t.Fatal("revoke scope")
	}
	call("POST", g, grant, uuid(), "", 200)
	cp := c + "/" + id
	get(cp)
	old = tag
	call("POST", cp+"/probe", "", "probe", "", 428)
	if call("POST", cp+"/probe", "", "probe", old, 200)["health"] != "failed" {
		t.Fatal("untrusted TLS")
	}
	call("POST", cp+"/probe", "", "probe", old, 200)
	update := `{"name":"` + user + `","endpoint":"https://demo.invalid","secretRef":"` + secret + `","enabled":true}`
	call("PUT", cp, update, "", old, 412)
	get(cp)
	call("PUT", cp, update, "", tag, 200)
	if get(path)["revokedAt"] == nil || get(h + "/" + hid)["revokedAt"] == nil {
		t.Fatal("invalidations")
	}
	call("POST", g, grant, uuid(), "", 200)
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", "")
	get(cp)
	call("POST", cp+"/probe", "", uuid(), tag, 422)
	get(cp)
	call("PUT", cp, strings.Replace(update, "true", "false", 1), "", tag, 200)
	if get(path)["revokedAt"] == nil {
		t.Fatal("disabled grant")
	}
	call("POST", g, grant, uuid(), "", 409)
	tx, e = pool.Begin(ctx)
	must(e)
	defer tx.Rollback(ctx)
	s.tx = tx
	must(s.scope(org, ws))
	var fenced bool
	must(s.row("select writer_epoch=4 and enabled_at is null from source_bindings where grant_id=$1", gid).Scan(&fenced))
	if !fenced {
		t.Fatal("stale writer")
	}
	var leaked bool
	must(s.row("select exists(select from audit_logs a where a::text like '%internal-project%' or a::text like '%https://%' or strpos(a::text,$1)>0)", secret).Scan(&leaked))
	if leaked {
		t.Fatal("audit leaked")
	}
	must(s.exec("update organization_members set role='member' where id=$1", member))
	wm := uuid()
	must(s.exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, member))
	must(s.exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", uuid(), org, ws, wm))
	must(tx.Commit(ctx))
	get(g)
	call("GET", h, "", "", "", 404)
	call("POST", g, grant, "grant", "", 403)
	call("POST", c, body, "create", "", 403)
	_, e = pool.Exec(ctx, "update credentials set revoked_at=now() where user_id=$1", user)
	must(e)
	call("GET", g, "", "", "", 401)
}

func TestConnectionChecks(t *testing.T) {
	for _, kind := range strings.Fields("llm mcp bridge corgi a2a") {
		for reason, want := range map[string]string{"timeout": "unavailable", "unauthorized": "allowed", "denied": "denied", "": "allowed"} {
			data := object{"kind": kind, "health": "failed", "failureReason": reason}
			if reason == "" {
				data["health"] = "healthy"
			}
			addChecks(data, 4)
			checks := data["checks"].(object)
			if checks["transport"] != want || checks["identity"] != "unknown" || checks["invoke"] != "unknown" {
				t.Fatal(kind, reason)
			}
		}
	}
	for _, addr := range []string{"127.0.0.1:443", "[::1]:443", "169.254.169.254:443", "[::ffff:127.0.0.1]:443"} {
		if allowedProbeAddress(addr, "0.0.0.0/0,::/0") {
			t.Fatal(addr)
		}
	}
	t.Setenv("COLLIE_AI_PROBE_CIDRS", "")
	if _, err := probeTransport(true).DialContext(t.Context(), "tcp", "fixture.invalid:443"); err != problem("endpoint_denied") {
		t.Fatal("missing network policy")
	}
	const dest = "192.0.2.1:443"
	if !allowedProbeAddress(dest, "192.0.2.0/24") || allowedProbeAddress(dest, "") || allowedProbeAddress(dest, "198.51.100.0/24") {
		t.Fatal("CIDR")
	}
}

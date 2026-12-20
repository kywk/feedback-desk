package workspace

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"collie/internal/identity"
	"collie/internal/template"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInput(t *testing.T) {
	for _, body := range []string{`{"slug":"a","slug":"b","name":"x"}`, `{"name":"x","slug":"a","admin":"true"}`, `{"name":"x","slug":"a"}{}`} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", "test")
		s := request{resource: "org"}
		if s.parse(r, "POST") == nil {
			t.Fatal("accepted invalid input")
		}
	}
}

// Use only a newly provisioned, disposable R2 Collie app database.
func TestManagement(t *testing.T) {
	dsn := os.Getenv("T04_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated T04_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, e := pgxpool.New(ctx, dsn)
	if e != nil {
		t.Fatal("invalid test pool")
	}
	defer pool.Close()
	if e = dbcheck.Verify(ctx, pool, "collie", "../../db/manifest.json"); e != nil {
		t.Fatal(e)
	}
	admin := identity.Principal{UserID: uuid(), PlatformAdmin: true, Kind: "session"}
	if _, e = pool.Exec(ctx, "insert into users(id,kind,display_name,platform_admin) values($1,'human','Demo',true)", admin.UserID); e != nil {
		t.Fatal(e)
	}
	actor := admin
	mux := http.NewServeMux()
	register(mux, pool, func(*http.Request, *pgxpool.Pool) (identity.Principal, error) { return actor, nil })
	var tag, bearer string
	call := func(method, path, body, key string, want int) object {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		if key != "" {
			if method == "POST" {
				r.Header.Set("Idempotency-Key", key)
			} else {
				r.Header.Set("If-Match", key)
			}
		}
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, r)
		if out.Code != want {
			t.Fatalf("%s %s want %d got %d %s", method, path, want, out.Code, out.Body)
		}
		tag = out.Header().Get("ETag")
		var v object
		if json.Unmarshal(out.Body.Bytes(), &v) != nil {
			t.Fatal("invalid response")
		}
		return v
	}
	get := func(path string) object { t.Helper(); return call("GET", path, "", "", 200) }
	post := func(path, body string) object { t.Helper(); return call("POST", path, body, uuid(), 200) }
	slug := `{"name":"Demo","slug":"t-` + uuid() + `"}`
	key := uuid()
	org := call("POST", "/organizations", slug, key, 200)["organizationId"].(string)
	if call("POST", "/organizations", slug, key, 200)["organizationId"] != org {
		t.Fatal("organization replay")
	}
	call("POST", "/organizations", `{"name":"Different","slug":"other"}`, key, 409)
	o := "/organizations/" + org
	get(o)
	call("PUT", o, `{"name":"Updated","state":"active"}`, tag, 200)
	other := post("/organizations", `{"name":"Demo","slug":"b-`+uuid()+`"}`)["organizationId"].(string)
	ws := call("POST", o+"/workspaces", slug, "key", 200)["workspaceId"].(string)
	w := "/workspaces/" + ws
	if call("POST", o+"/workspaces", slug, "key", 200)["workspaceId"] != ws {
		t.Fatal("replayed a different workspace")
	}
	call("POST", o+"/workspaces", `{"name":"other","slug":"other"}`, "key", 409)
	for _, path := range []string{o + "/members", w + "/members", o + "/service-accounts", w + "/external-accounts"} {
		get(path)
	}
	if get("/organizations?limit=1")["nextCursor"] == nil {
		t.Fatal("missing cursor")
	}
	get(w)
	stale := tag
	call("PUT", w, `{"name":"Changed","state":"active"}`, "", 428)
	call("PUT", w, `{"name":"Changed","state":"active"}`, stale, 200)
	call("PUT", w, `{"name":"Changed","state":"active"}`, stale, 412)
	for _, path := range []string{o, w} {
		m := path + "/members/" + admin.UserID
		get(m)
		if call("DELETE", m, "", tag, 409)["code"] != "last_admin" {
			t.Fatal("missing last admin guard")
		}
	}
	self := w + "/members/" + admin.UserID
	get(self)
	if call("PUT", self, `{"roles":["viewer"]}`, tag, 409)["code"] != "last_admin" {
		t.Fatal("last admin demotion accepted")
	}
	get(w + "/members")
	user := post(o+"/users", `{"displayName":"Demo","login":"test-`+uuid()+`","password":"`+uuid()+`Aa!"}`)["userId"].(string)
	om := o + "/members/" + user
	get(om)
	call("PUT", om, `{"role":"member","state":"active"}`, tag, 200)
	m := w + "/members/" + user
	if get(m)["state"] != "eligible" {
		t.Fatal("missing candidate")
	}
	call("PUT", m, `{"roles":["developer","viewer"]}`, tag, 200)
	service := post(o+"/service-accounts", `{"displayName":"Demo"}`)["userId"].(string)
	sm := w + "/members/" + service
	get(sm)
	call("PUT", sm, `{"roles":["reviewer"]}`, tag, 403)
	get(sm)
	call("PUT", sm, `{"roles":["viewer"]}`, tag, 200)
	sp := o + "/service-accounts/" + service
	get(sp)
	call("PUT", sp, `{"state":"disabled"}`, tag, 200)
	call("GET", sm, "", "", 404)
	get(sp)
	call("PUT", sp, `{"state":"active"}`, tag, 200)
	get(sm)
	get(o + "/members/" + service)
	call("DELETE", o+"/members/"+service, "", tag, 200)
	call("GET", sp, "", "", 404)
	actor = identity.Principal{UserID: service, Kind: "service", OrganizationID: org, WorkspaceID: ws}
	call("GET", w+"/members", "", "", 403)
	actor = identity.Principal{UserID: user, Kind: "session"}
	if len(get(w)["roles"].([]any)) != 2 {
		t.Fatal("lost roles")
	}
	call("GET", w+"/members", "", "", 403)
	call("GET", "/organizations/"+other, "", "", 404)
	for _, p := range []string{"/organizations", o + "/workspaces"} {
		if len(get(p)["items"].([]any)) != 1 {
			t.Fatal("unexpected visibility")
		}
	}
	conn := uuid()
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s := request{actor: admin, ctx: ctx, tx: tx}
	if e = s.scope(org, ws); e != nil {
		t.Fatal(e)
	}
	var orgReceipts, wsReceipts int
	if e = s.row(`select (select count(*) from system_audit where actor_ref=$1 and action='POST.org' and target_ref=$2),
    (select count(*) from audit_logs where actor_ref=$1 and action='POST.workspace' and workspace_id is null and target_ref=$3)`, admin.UserID, org, ws).Scan(&orgReceipts, &wsReceipts); e != nil || orgReceipts != 1 || wsReceipts != 1 {
		t.Fatalf("unexpected receipt counts %d %d %v", orgReceipts, wsReceipts, e)
	}
	candidate := uuid()
	if e = s.exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','Demo',false)", candidate); e != nil {
		t.Fatal(e)
	}
	if e = s.exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','suspended')", uuid(), org, candidate); e != nil {
		t.Fatal(e)
	}
	if e = s.exec(`insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health)
values($1,$2,'jira','Demo','synthetic','site',true,'unknown')`, conn, org); e != nil {
		t.Fatal(e)
	}
	grant := uuid()
	if e = s.exec(`insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions)
values($1,$2,$3,$4,'demo',array['read'])`, grant, org, ws, conn); e != nil {
		t.Fatal(e)
	}
	if e = s.exec(`insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch)
values($1,$2,$3,$4,'jira','poll','manual','{}','{read}',now(),1)`, uuid(), org, ws, grant); e != nil {
		t.Fatal(e)
	}
	var sourceMember string
	if e = s.row(`select w.id::text from workspace_members w join organization_members m on m.id=w.member_id where m.user_id=$1`, user).Scan(&sourceMember); e != nil {
		t.Fatal(e)
	}
	sourceToken := org + "." + ws + "." + user + "." + uuid()
	sourceDigest := sha256.Sum256([]byte(sourceToken))
	tokenID, externalID := uuid(), uuid()
	if e = s.exec(`insert into api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at)
values($1,$2,$3,$4,'api',$5,'{tickets:read}',now()+interval '1 hour')`, tokenID, org, ws, sourceMember, base64.RawURLEncoding.EncodeToString(sourceDigest[:])); e != nil {
		t.Fatal(e)
	}
	if e = s.exec(`insert into external_accounts(id,organization_id,workspace_id,instance_key,external_user_id,member_id,verified_at)
values($1,$2,$3,'qa-template-site','qa-template-account',$4,now())`, externalID, org, ws, sourceMember); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	tokenRequest := httptest.NewRequest("GET", "/api/v1/me", nil)
	tokenRequest.Header.Set("Authorization", "Bearer "+sourceToken)
	if p, err := identity.Authenticate(tokenRequest, pool); err != nil || p.Kind != "api" || len(p.Scopes) != 1 || p.Scopes[0] != "tickets:read" {
		t.Fatal("source token not active")
	}
	testTemplates := func() {
		old := mux
		defer func() { mux = old; bearer = "" }()
		mux = http.NewServeMux()
		Register(mux, pool)
		template.Register(mux, pool)
		session := func(uid string) string {
			token := uuid()
			h := sha256.Sum256([]byte(token))
			if _, err := pool.Exec(ctx, "insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", uuid(), uid, base64.RawURLEncoding.EncodeToString(h[:])); err != nil {
				t.Fatal(err)
			}
			return token
		}
		const body = `{"name":"Synthetic","defaults":{"routes":[{"role":"rd","mode":"hosted_llm"},{"role":"qa","mode":"corgi_a2a"},{"role":"reviewer","mode":"mcp_bridge"}],"analysisTriggers":["manual","label"],"minimumConfidence":0.85,"riskCeiling":"low","repositorySelection":["module","keyword"],"buildCommands":["make build"],"testCommands":["make test"],"repair":"proposal","mergeRequest":"draft","notifications":["review"]}}`
		path := w + "/templates"
		list := o + "/templates"
		call("GET", list, "", "", 401)
		viewer := session(user)
		bearer = viewer
		call("POST", path, body, "publish", 403)
		call("GET", list, "", "", 403)
		bearer = session(admin.UserID)
		call("POST", path, body, "", 400)
		call("POST", path, strings.Replace(body, "make test", "make test TOKEN=synthetic", 1), "publish", 422)
		v := call("POST", path, body, "publish", 200)
		id := v["templateId"].(string)
		if v["version"] != float64(1) || !reflect.DeepEqual(v, call("POST", path, body, "publish", 200)) {
			t.Fatal("publish replay")
		}
		changed := strings.Replace(body, "low", "medium", 1)
		call("POST", path, changed, "publish", 409)
		get(list + "/" + id)
		etag := tag
		otherOrg := "/organizations/" + other
		call("GET", otherOrg+"/templates/"+id, "", "", 404)
		create := `{"name":"From template","slug":"copy","templateId":"` + id + `"}`
		call("POST", otherOrg+"/workspaces", create, "copy", 404)
		copyWS := call("POST", o+"/workspaces", create, "copy", 200)
		copyPath := "/workspaces/" + copyWS["workspaceId"].(string)
		if post(path, changed)["version"] != float64(2) {
			t.Fatal("version")
		}
		if !reflect.DeepEqual(v, get(list+"/"+id)) || tag != etag || !strings.HasPrefix(tag, `"`) {
			t.Fatal("immutable ETag")
		}
		next := get(list + "?limit=1")["nextCursor"].(string)
		if len(get(list + "?cursor=" + next)["items"].([]any)) != 1 {
			t.Fatal("pagination")
		}
		for _, res := range []object{copyWS, get(copyPath), call("POST", o+"/workspaces", create, "copy", 200)} {
			if res["templateId"] != id || !reflect.DeepEqual(res["defaults"], v["defaults"]) || !reflect.DeepEqual(res["missing"], []any{"credentials", "grants", "sources", "repositories", "agents", "verification"}) {
				t.Fatal("snapshot or authorization gaps")
			}
		}
		if len(get(copyPath + "/members")["items"].([]any)) != 1 {
			t.Fatal("copied members")
		}
		get(m)
		call("PUT", m, `{"roles":["workspace_admin"]}`, tag, 200)
		adminToken := bearer
		bearer = viewer
		get(list)
		call("POST", path, body, "publish", 200)
		bearer = adminToken
		get(m)
		call("PUT", m, `{"roles":["developer","viewer"]}`, tag, 200)
		bearer = viewer
		call("POST", path, body, "publish", 403)
		bearer = adminToken
		call("GET", list+"?limit=101", "", "", 400)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		probe := request{actor: admin, ctx: ctx, tx: tx}
		if err = probe.scope(org, ws); err != nil {
			t.Fatal(err)
		}
		var n int
		if err = probe.row(`select count(*) from audit_logs a where action='POST.template' and a::text !~ 'Synthetic|make build|publish'`).Scan(&n); err != nil || n != 3 {
			t.Fatalf("audit count %d %v", n, err)
		}
		// Race two requests with the same key against another publication.
		results := make(chan *httptest.ResponseRecorder, 3)
		for _, key := range []string{"race-a", "race-b", "race-a"} {
			go func() {
				req := httptest.NewRequest("POST", "/api/v1"+path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+adminToken)
				req.Header.Set("Idempotency-Key", key)
				out := httptest.NewRecorder()
				mux.ServeHTTP(out, req)
				results <- out
			}()
		}
		versions := map[float64]any{}
		for range 3 {
			out := <-results
			var item object
			if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &item) != nil {
				t.Errorf("concurrent publication %d", out.Code)
				continue
			}
			number := item["version"].(float64)
			if prev := versions[number]; prev != nil && prev != item["templateId"] {
				t.Error("replay changed version ID")
			}
			versions[number] = item["templateId"]
		}
		if len(versions) != 2 || versions[4] == nil || versions[5] == nil {
			t.Fatal("concurrent version allocation")
		}
		var sourceAuthorized bool
		if err = probe.row(`select exists(select from connection_grants where id=$1 and revoked_at is null)
and exists(select from source_bindings where grant_id=$1 and enabled_at is not null)
and exists(select from api_tokens where id=$2 and revoked_at is null)
and exists(select from external_accounts where id=$3 and verified_at is not null)`, grant, tokenID, externalID).Scan(&sourceAuthorized); err != nil || !sourceAuthorized {
			t.Fatal("source authorization missing")
		}
		if err = probe.scope(org, copyWS["workspaceId"].(string)); err != nil {
			t.Fatal(err)
		}
		var copiedAuthorization bool
		if err = probe.row(`select exists(select from connection_grants) or exists(select from source_bindings)
or exists(select from api_tokens) or exists(select from external_accounts)`).Scan(&copiedAuthorization); err != nil || copiedAuthorization {
			t.Fatal("template copied authorization")
		}
		if err = probe.exec(`update operation_receipts set result=jsonb_set(result,'{riskCeiling}','"high"') where action='apply.template'`); err != nil {
			t.Fatal(err)
		}
		if _, _, err = template.Snapshot(ctx, tx, copyWS["workspaceId"].(string)); err == nil {
			t.Fatal("accepted altered snapshot")
		}
	}
	testTemplates()
	actor = identity.Principal{UserID: candidate, Kind: "session"}
	call("GET", o, "", "", 404)
	actor = admin
	candidatePath := o + "/members/" + candidate
	call("GET", "/organizations/"+other+"/members/"+candidate, "", "", 404)
	if len(get(o + "/members")["items"].([]any)) != 2 {
		t.Fatal("candidate listed")
	}
	if v := get(candidatePath); v["state"] != "eligible" || len(v) != 3 {
		t.Fatal("missing organization candidate")
	}
	candidateTag := tag
	activate := `{"role":"member","state":"active"}`
	call("PUT", candidatePath, activate, candidateTag, 200)
	call("PUT", candidatePath, activate, candidateTag, 412)
	get(candidatePath)
	call("PUT", candidatePath, `{"role":"member","state":"disabled"}`, tag, 200)
	if get(candidatePath)["state"] != "disabled" {
		t.Fatal("suspended member became eligible")
	}
	call("DELETE", candidatePath, "", tag, 200)
	call("GET", candidatePath, "", "", 404)
	actor = identity.Principal{UserID: user, Kind: "session"}
	external := w + "/external-accounts"
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	t.Setenv("COLLIE_EXTERNAL_VERIFIER_KEY", base64.RawURLEncoding.EncodeToString(pub))
	signed := func(purpose, subject string, at time.Time) string {
		stamp := strconv.FormatInt(at.Unix(), 10)
		payload, _ := json.Marshal([]string{purpose, org, ws, subject, conn, "site", "42", stamp})
		proof := stamp + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, payload))
		return fmt.Sprintf(`{"connectionId":%q,"externalUserId":"42","proof":%q}`, conn, proof)
	}
	now := time.Now()
	const purpose = "collie.external.v1"
	for _, bad := range []string{signed("other", user, now), signed(purpose, admin.UserID, now), signed(purpose, user, now.Add(-5*time.Minute)), signed(purpose, user, now.Add(time.Minute))} {
		call("POST", external, bad, uuid(), 422)
	}
	body := signed(purpose, user, now)
	call("POST", external, strings.Replace(body, `"42"`, `"43"`, 1), uuid(), 422)
	a := external + "/" + post(external, body)["accountId"].(string)
	actor = admin
	call("GET", a, "", "", 404)
	actor.UserID = user
	actor.PlatformAdmin = false
	get(a)
	call("DELETE", a, "", tag, 200)
	call("GET", a, "", "", 404)
	call("POST", external, body, uuid(), 409)
	actor = admin
	get(m)
	call("DELETE", m, "", tag, 200)
	if _, err := identity.Authenticate(tokenRequest, pool); err == nil {
		t.Fatal("revoked member's token still authenticates")
	}
	tx, e = pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s.tx = tx
	if e = s.scope(org, ws); e != nil {
		t.Fatal(e)
	}
	var revoked bool
	if e = s.row(`select (select revoked_at is not null from api_tokens where id=$1)
and (select member_id is null and verified_at is null from external_accounts where id=$2)`, tokenID, externalID).Scan(&revoked); e != nil || !revoked {
		t.Fatal("member revocation did not withdraw token and external identity")
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	actor.UserID = user
	call("GET", w, "", "", 404)
	actor = admin
	get(m)
	call("PUT", m, `{"roles":["developer","viewer","workspace_admin"]}`, tag, 200)
	get(m)
	actor = identity.Principal{UserID: user, Kind: "session"}
	get(w + "/members")
	get(m)
	call("PUT", m, `{"roles":["viewer"]}`, tag, 200)
	call("GET", w+"/members", "", "", 403)
	if roles := get(w)["roles"].([]any); len(roles) != 1 || roles[0] != "viewer" {
		t.Fatal("role reduction failed")
	}
	actor = admin
	get(m)
	call("PUT", m, `{"roles":["workspace_admin"]}`, tag, 200)
	// Both admins try to remove themselves using their own sessions.
	second := http.NewServeMux()
	register(second, pool, func(*http.Request, *pgxpool.Pool) (identity.Principal, error) {
		return identity.Principal{UserID: user, Kind: "session"}, nil
	})
	sessions := []*http.ServeMux{mux, second}
	paths := []string{w + "/members/" + admin.UserID, m}
	tags := make([]string, 2)
	for i, p := range paths {
		get(p)
		tags[i] = tag
	}
	results := make(chan int, 2)
	for i, p := range paths {
		go func() {
			r := httptest.NewRequest("DELETE", "/api/v1"+p, nil)
			r.Header.Set("If-Match", tags[i])
			out := httptest.NewRecorder()
			sessions[i].ServeHTTP(out, r)
			results <- out.Code
		}()
	}
	aCode, bCode := <-results, <-results
	if aCode != 200 && bCode != 200 || aCode == bCode {
		t.Fatalf("expected one removal: %d %d", aCode, bCode)
	}
	for _, code := range []int{aCode, bCode} {
		if code != 200 && code != 409 {
			t.Fatalf("unexpected removal status %d", code)
		}
	}
	var leaked bool
	if e = pool.QueryRow(ctx, "select exists(select from workspace_templates) or exists(select from operation_receipts) or exists(select from workspace_members) or exists(select from organization_members)").Scan(&leaked); e != nil || leaked {
		t.Fatal("RLS scope leaked")
	}
}

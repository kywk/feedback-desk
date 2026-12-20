package agentadmin

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestAdminPG(t *testing.T) {
	dsn := os.Getenv("R6_ADMIN_TEST_URL")
	if dsn == "" {
		t.Skip("requires disposable V1 superuser database")
	}
	ctx := context.Background()
	db, e := pgx.Connect(ctx, dsn)
	if e != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close(ctx)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal("test configuration")
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, e := c.Exec(ctx, "set session authorization collie_app")
		return e
	}
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal("test pool")
	}
	defer pool.Close()
	org, ws, user, member, wm, conn, grant := id(), id(), id(), id(), id(), id(), id()
	session := random()
	hash := sha256.Sum256([]byte(session))
	exec("insert into organizations(id,slug,name,state) values($1,$2,'test','active')", org, id())
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','test',true)", user)
	exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), user, base64.RawURLEncoding.EncodeToString(hash[:]))
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", member, org, user)
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'test','test','active','T',1,false)", ws, org)
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, member)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, ws, wm)
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'bridge','test','synthetic','test',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'test','{invoke}')", grant, org, ws, conn)
	for _, role := range []string{"pm", "rd", "reviewer", "qa"} {
		exec("insert into instructions(id,organization_id,workspace_id,role,version,body,knowledge_refs,allowed_tools,allowed_commands) values($1,$2,$3,$4,1,'test','{}','{read}','{}')", id(), org, ws, role)
	}
	mux := http.NewServeMux()
	Register(mux, pool)
	base := "/api/v1/workspaces/" + ws + "/"
	call := func(status int, method, path, body, key, match string) object {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if !strings.HasSuffix(path, "/exchange") {
			r.Header.Set("Authorization", "Bearer "+session)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var out object
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, status)
		}
		if tag := w.Header().Get("ETag"); tag != "" {
			out["etag"] = tag
		}
		return out
	}
	other := id()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'other','other','active','O',1,false)", other, org)
	otherBase := "/api/v1/workspaces/" + other + "/"
	call(404, "GET", otherBase+"agents", "", "", "")
	otherMember := id()
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", otherMember, org, other, member)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, other, otherMember)
	providers := base + "agent-providers"
	body := fmt.Sprintf(`{"grantId":"%s","protocol":"bridge"}`, grant)
	call(400, "POST", providers, body, "", "")
	call(400, "POST", providers, strings.Replace(body, "}", `,"apiKey":"synthetic"}`, 1), "k", "")
	call(400, "POST", providers, strings.Replace(body, "}", `,"protocol":"bridge"}`, 1), "k", "")
	call(422, "POST", providers, strings.Replace(body, "bridge", "mcp", 1), "k", "")
	p := call(200, "POST", providers, body, "k", "")["resourceId"]
	call(409, "POST", providers, strings.Replace(body, "bridge", "mcp", 1), "k", "")
	// An enabled managed connection still needs a controlled secret reference.
	managed, mg, ref := id(), id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','local','synthetic','local',true,'healthy')", managed, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'model','{invoke}')", mg, org, ws, managed)
	model := fmt.Sprintf(`{"grantId":"%s","protocol":"responses"}`, mg)
	call(422, "POST", providers, model, "model", "")
	exec("insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'synthetic','1','synthetic-ref')", ref, org)
	exec("update connections set secret_id=$1 where id=$2", ref, managed)
	call(200, "POST", providers, model, "model", "")
	agents := base + "agents"
	var def string
	for _, role := range []string{"pm", "rd", "reviewer", "qa"} {
		data := fmt.Sprintf(`{"providerId":"%s","role":"%s","capabilities":["text","read"],"instructionRevision":1}`, p, role)
		call(422, "POST", agents, strings.Replace(data, `"text",`, "", 1), role, "")
		call(422, "POST", agents, strings.Replace(data, ":1}", ":2}", 1), role, "")
		def = call(200, "POST", agents, data, role, "")["resourceId"].(string)
	}
	path := agents + "/" + def
	tag := call(200, "GET", path, "", "", "")["etag"].(string)
	pair := path + "/pairings"
	input := `{"instanceName":"node","concurrency":2}`
	call(428, "POST", pair, input, "k", "")
	call(412, "POST", pair, input, "k", `"old"`)
	first := call(200, "POST", pair, input, "k", tag)
	again := call(200, "POST", pair, input, "k", tag)
	if first["code"] == nil || again["code"] != nil || first["resourceId"] != again["resourceId"] {
		t.Fatal("unsafe replay")
	}
	instance := base + "agent-instances/" + first["resourceId"].(string)
	call(404, "GET", otherBase+"agent-instances/"+first["resourceId"].(string), "", "", "")
	call(422, "POST", otherBase+"agent-providers", body, "k", "")
	old := call(200, "GET", instance, "", "", "")["etag"].(string)
	exchange := "/api/v1/agent-pairings/exchange"
	payload := func(x object) string {
		return fmt.Sprintf(`{"instanceRef":"%s","code":"%s"}`, x["resourceId"], x["code"])
	}
	call(401, "POST", exchange, strings.Replace(payload(first), first["resourceId"].(string), id(), 1), "", "")
	exec("update connection_grants set actions='{read}' where id=$1", grant)
	call(401, "POST", exchange, payload(first), "", "")
	exec("update connection_grants set actions='{invoke}' where id=$1", grant)
	token := call(200, "POST", exchange, payload(first), "", "")
	if len(token) != 1 || len(token["credential"].(string)) != 64 {
		t.Fatal("credential envelope")
	}
	call(401, "POST", exchange, payload(first), "", "")
	list := call(200, "GET", agents, "", "", "")
	if len(list["definitions"].([]any)) != 4 || len(list["instances"].([]any)) != 1 || strings.Contains(fmt.Sprint(list), "credential") {
		t.Fatal("inventory")
	}
	call(428, "DELETE", instance, "", "", "")
	call(412, "DELETE", instance, "", "", old)
	live := call(200, "GET", instance, "", "", "")
	if live["state"] != "paired" {
		t.Fatal("expected paired")
	}
	call(200, "DELETE", instance, "", "", live["etag"].(string))
	if call(200, "GET", instance, "", "", "")["state"] != "revoked" {
		t.Fatal("not revoked")
	}
	race := call(200, "POST", pair, strings.Replace(input, "node", "race", 1), "race", tag)
	results := make(chan int, 2)
	for range 2 {
		go func() {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("POST", exchange, strings.NewReader(payload(race))))
			results <- w.Code
		}()
	}
	a, b := <-results, <-results
	if !(a == 200 && b == 401 || a == 401 && b == 200) {
		t.Fatalf("concurrent exchange: %d %d", a, b)
	}
	pending := call(200, "POST", pair, strings.Replace(input, "node", "pending", 1), "pending", tag)
	pathPending := base + "agent-instances/" + pending["resourceId"].(string)
	pendingTag := call(200, "GET", pathPending, "", "", "")["etag"].(string)
	call(200, "DELETE", pathPending, "", "", pendingTag)
	call(401, "POST", exchange, payload(pending), "", "")
	late := call(200, "POST", pair, strings.Replace(input, "node", "late", 1), "late", tag)
	expired := org + "." + ws + "." + user + "." + random()
	exec("insert into pairing_codes(id,organization_id,workspace_id,instance_id,digest,created_at,expires_at) values($1,$2,$3,$4,$5,now()-interval '15 minutes',now()-interval '5 minutes')", id(), org, ws, late["resourceId"], "admin:"+digest(expired+"."+late["resourceId"].(string)))
	original := late["code"]
	late["code"] = expired
	call(401, "POST", exchange, payload(late), "", "")
	exec("delete from member_roles where member_id=$1", wm)
	late["code"] = original
	call(401, "POST", exchange, payload(late), "", "")
	call(403, "POST", pair, input, "k", tag)
	call(403, "GET", agents, "", "", "")
	exec("update workspace_members set state='suspended' where id=$1", wm)
	call(404, "GET", agents, "", "", "")
}

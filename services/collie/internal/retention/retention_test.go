package retention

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

func TestRetentionPG(t *testing.T) {
	dsn := os.Getenv("R10_RETENTION_TEST_URL")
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
	provider, def, binding, policyID := id(), id(), id(), id()
	exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'external',true,'{}')", provider, org, ws, grant)
	exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) select $1,organization_id,workspace_id,$2,role,'fixture',1,'fixture','{}','{}',id from instructions where workspace_id=$3 and role='rd'", def, provider, ws)
	exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{}',1)", binding, org, ws)
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", policyID, org, ws)
	seed := func(age int) (string, string) {
		ticket, v, w, j, a := id(), id(), id(), id(), id()
		exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision,closed_at) values($1,$2,$3,$4,'fixture',$5,$5,'test','closed','completed','active',1,now())", ticket, org, ws, binding, id())
		exec("insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,'1','test','test','','{}','{}')", v, org, ws, ticket)
		exec("insert into work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch) values($1,$2,$3,'test',$4,'failed',0,now(),1,1,1)", w, org, ws, id())
		exec("insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'rd',$5,$6,$7,'test','{}','failed',now())", j, org, ws, w, v, policyID, id())
		exec(`insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,lease_token,state,started_at,ended_at,output) values($1,$2,$3,$4,1,$5,1,'failed',now()-interval '100 days',now()-$6::int*interval '1 day','{"test":1}')`, a, org, ws, j, def, age)
		return ticket, a
	}
	_, old := seed(40)
	held, protected := seed(40)
	_, young := seed(5)
	mux := http.NewServeMux()
	Register(mux, pool)
	base := "/api/v1/workspaces/" + ws + "/retention"
	call := func(status int, path, body, key string) object {
		t.Helper()
		method := "PUT"
		if path == "" {
			method = "GET"
		} else if path == "/preview" || path == "/execute" {
			method = "POST"
		}
		r := httptest.NewRequest(method, base+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+session)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var result object
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("%s got %d want %d", path, w.Code, status)
		}
		return result
	}
	check := func(a string, present bool) {
		t.Helper()
		var got bool
		if err := db.QueryRow(ctx, "select output is not null from agent_attempts where id=$1", a).Scan(&got); err != nil || got != present {
			t.Fatal("unexpected output state", err)
		}
	}
	run := func() error { return RunScheduled(ctx, pool, org, ws, user) }
	if e = run(); e != nil {
		t.Fatal(e)
	}
	check(old, true)
	summary := call(200, "", "", "")
	if summary["organizationPolicy"].(map[string]any)["enabled"] != false || len(summary["categories"].([]any)) != 5 {
		t.Fatal("defaults")
	}
	preview := func() string {
		return fmt.Sprintf(`{"previewId":"%s"}`, call(200, "/preview", "{}", id())["previewId"])
	}
	other := id()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'other','test','active','O',1,false)", other, org)
	original := base
	base = strings.Replace(base, ws, other, 1)
	call(404, "/preview", "{}", id())
	base = original
	exec("update organization_members set role='member' where id=$1", member)
	call(403, "/organization-policy", `{"category":"log","days":1,"enabled":true}`, id())
	exec("update organization_members set role='admin' where id=$1", member)
	stale := preview()
	key := id()
	hold := fmt.Sprintf(`{"caseId":"%s","held":true}`, held)
	call(200, "/hold", hold, key)
	call(409, "/hold", hold, key)
	call(409, "/execute", stale, id())
	expired := preview()
	exec("update audit_logs set created_at=now()-interval '6 minutes' where workspace_id=$1 and action='retention.preview'", ws)
	call(409, "/execute", expired, id())
	p := preview()
	check(old, true)
	items := call(200, "/execute", p, id())["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != old {
		t.Fatal("purge list")
	}
	check(old, false)
	check(protected, true)
	check(young, true)
	after := call(200, "", "", "")
	var audited, usage bool
	for _, entry := range after["audit"].([]any) {
		a := entry.(map[string]any)
		if a["action"] == "retention.purge" && a["target"] == old && a["actorId"] == user {
			audited = true
		}
	}
	for _, entry := range after["categories"].([]any) {
		a := entry.(map[string]any)
		if a["category"] == "log" && a["count"] == float64(2) && a["bytes"].(float64) > 0 {
			usage = true
		}
	}
	if !audited || !usage {
		t.Fatal("missing audit or inconsistent usage")
	}
	empty := preview()
	call(200, "/execute", empty, id())
	call(409, "/execute", empty, id())
	call(200, "/organization-policy", `{"category":"log","days":2,"enabled":true}`, id())
	call(200, "/policy", `{"category":"log","days":10,"enabled":false}`, id())
	if e = run(); e != nil {
		t.Fatal(e)
	}
	check(young, true)
	call(200, "/policy", `{"category":"log","days":2,"enabled":true}`, id())
	if e = run(); e != nil {
		t.Fatal(e)
	}
	check(young, false)
	check(protected, true)
	call(200, "/hold", strings.Replace(hold, "true", "false", 1), id())
	exec("delete from member_roles where member_id=$1", wm)
	call(403, "/preview", "{}", id())
	if run() == nil {
		t.Fatal("revoked admin")
	}
	check(protected, true)
	exec("update credentials set expires_at=now()-interval '1 hour' where user_id=$1", user)
	call(401, "", "", "")
}

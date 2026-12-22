package observability

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"dbcheck"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFresh(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }

	pw := os.Getenv("COLLIE_HEALTH_FRESH")
	if pw == "" {
		t.Skip("run test-postgres.sh")
	}

	ctx := context.Background()
	p, e := pgxpool.New(ctx, "postgres://collie_app:"+pw+"@127.0.0.1:5432/collie?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	if e = dbcheck.Verify(ctx, p, "collie", "/tmp/manifest.json"); e != nil {
		t.Fatal(e)
	}
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("fresh database required", e)
	}
	org, ws, user := id(), id(), id()
	tx, e := p.Begin(ctx)
	defer func() {
		if tx != nil {
			tx.Rollback(ctx)
		}
	}()
	if e != nil {
		t.Fatal(e)
	}
	insert := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	scope := func() {
		insert("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, user)
	}
	insert("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	scope()
	insert("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	om, wm := id(), id()
	insert("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", user)
	insert("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
	insert("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
	insert("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), org, ws, wm, "admin")
	ai, grant, provider, instruction, def := id(), id(), id(), id(), id()
	insert("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','fake','https://fake.invalid','fake',true,'healthy')", ai, org)
	insert("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{invoke}')", grant, org, ws, ai)
	insert("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'managed',true,'{}')", provider, org, ws, grant)
	insert("insert into instructions values($1,now(),$2,$3,'rd',1,'demo','{}','{read,modify}','{}')", instruction, org, ws)
	insert("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'rd','fake',1,'fake','{read,modify}','{}',$5)", def, org, ws, provider, instruction)
	session := id()
	digest := sha256.Sum256([]byte(session))
	insert("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), user, base64.RawURLEncoding.EncodeToString(digest[:]))
	insert("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,credential_hash,last_seen_at) values($1,$2,$3,$4,'fake','fake',now())", id(), org, ws, def)
	insert("insert into work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch,lease_owner,lease_until) values($1,$2,$3,'fake','fake','leased',1,now(),0,1,1,'fake',now()-interval '1 minute')", id(), org, ws)
	insert("insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome) values($1,$2,$3,'fake','fake','fake','fake','fake'),($4,$2,null,'fake','fake','fake','fake','failed')", id(), org, ws, id())
	insert("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read}',now(),1)", id(), org, ws)
	link, g := id(), id()
	insert("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'jira','fake2','fake','fake2',true,'degraded')", link, org)
	insert("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{read}')", g, org, ws, link)
	insert("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'jira','poll','manual','{}','{read}',now(),1)", id(), org, ws, g)
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	check := func(sources, links, revoked int) {
		t.Helper()
		data, err := Snapshot(ctx, p, org, ws, session)
		if err != nil {
			t.Fatal(err)
		}
		var report struct {
			Sources, Connections, Requests, Agents []json.RawMessage
			Queue                                  []struct{ Expired int }
			AgentHealth                            map[string]int
		}
		if json.Unmarshal(data, &report) != nil || len(report.AgentHealth) != 6 ||
			report.AgentHealth["revoked_instances"] != revoked || report.AgentHealth["denied_operations"] != 0 ||
			strings.Contains(string(data), "fake") || len(report.Sources) != sources || len(report.Connections) != links || len(report.Requests) != 1 || len(report.Agents) != 1-revoked || len(report.Queue) != 1 || report.Queue[0].Expired != 1 {
			t.Fatal("unexpected health snapshot")
		}
	}
	deny := func(o, w, s string) {
		t.Helper()
		if data, err := Snapshot(ctx, p, o, w, s); err == nil || data != nil {
			t.Fatal("expected denial")
		}
	}
	deny(id(), ws, session)
	deny(org, id(), session)
	deny(org, ws, id())
	check(1, 2, 0)
	cli := func(ok bool) {
		t.Helper()
		cmd := exec.Command("/tmp/health")
		cmd.Env = []string{"DATABASE_URL=postgres://collie_app:" + pw + "@127.0.0.1:5432/collie?sslmode=disable", "DB_MANIFEST=/tmp/manifest.json", "COLLIE_ORG_ID=" + org, "COLLIE_WORKSPACE_ID=" + ws}
		cmd.Stdin = strings.NewReader(session)
		out, err := cmd.CombinedOutput()
		if ok && (err != nil || !json.Valid(out) || strings.Contains(string(out), "fake")) || !ok && (err == nil || string(out) != "health check unavailable\n") {
			t.Fatal("unexpected command result")
		}
	}
	cli(true)
	change := func(sql string, args ...any) {
		t.Helper()
		tx, e = p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		scope()
		insert(sql, args...)
		if e = tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
	}
	change("insert into external_accounts(id,organization_id,workspace_id,instance_key,external_user_id,member_id,verified_at) values($1,$2,$3,'fake2','fake',$4,now())", id(), org, ws, wm)
	check(2, 2, 0)
	change("update connection_grants set revoked_at=now() where id=$1", g)
	check(1, 1, 0)
	change("update agent_instances set revoked_at=now() where definition_id=$1", def)
	check(1, 1, 1)
	change("delete from member_roles where member_id=$1", wm)
	deny(org, ws, session)
	cli(false)
}

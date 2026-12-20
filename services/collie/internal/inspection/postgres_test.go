package inspection

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFresh(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }

	pw := os.Getenv("COLLIE_INSPECTION_FRESH")
	if pw == "" {
		t.Skip("run test-postgres.sh")
	}
	dir, base := fixture(t)
	ctx := context.Background()
	p, e := pgxpool.New(ctx, "postgres://collie_app:"+pw+"@127.0.0.1:5432/collie?sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("fresh database required", e)
	}
	org, ws, worker := id(), id(), id()
	tx, e := p.Begin(ctx)
	defer func() {
		if tx != nil {
			tx.Rollback(ctx)
		}
	}()
	if e != nil {
		t.Fatal(e)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	scope := func() {
		exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, worker)
	}
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	scope()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	om, wm := id(), id()
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','demo',false)", worker)
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, worker)
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), org, ws, wm, "developer")
	ai, grant, provider, instruction, def := id(), id(), id(), id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','fake','https://fake.invalid','fake',true,'healthy')", ai, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{invoke}')", grant, org, ws, ai)
	exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'managed',true,'{}')", provider, org, ws, grant)
	exec("insert into instructions values($1,now(),$2,$3,'rd',1,'demo','{}','{read,modify}','{}')", instruction, org, ws)
	exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'rd','fake',1,'fake','{read,modify}','{}',$5)", def, org, ws, provider, instruction)
	exec("insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled) values($1,$2,$3,'rd',0,$4,true)", id(), org, ws, def)
	binding, tid, vid, pid, rid, work, repo := id(), id(), id(), id(), id(), id(), id()
	exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read}',now(),1)", binding, org, ws)
	exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,'builtin','a','a','a','open','analysis','active',1)", tid, org, ws, binding)
	exec("insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,'v1','digest','bug','','{demo}','{}')", vid, org, ws, tid)
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget) values($1,$2,$3,1,3,1,true,10)", pid, org, ws)
	exec("insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state) values($1,$2,$3,$4,$5,$6,1,'test','running')", rid, org, ws, tid, vid, pid)
	exec("insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch,lease_owner,lease_until) values($1,$2,$3,$4,'analysis',$5,'pending',1,now(),0,0,1,null,null)", work, org, ws, rid, "ticket:"+vid+":analysis")
	exec("insert into repositories(id,organization_id,workspace_id,name,mode,locator,base_branch,purpose,stack) values($1,$2,$3,'demo','local',$4,'main','demo','{go}')", repo, org, ws, dir)
	exec(`insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules) values($1,$2,$3,$4,1,'read','src/**','allow',1,'{"modules":["demo"],"keywords":["bug"]}')`, id(), org, ws, repo)
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	s := source.Scope{Pool: p, Org: org, Workspace: ws, User: worker}
	q := Request{Ticket: tid, Version: vid, Policy: pid, Repository: repo, RuleVersion: 1, BaseCommit: base, Paths: []string{"src/file"}}
	pins, e := Issue(ctx, s, q)
	if e != nil || len(pins) != 1 {
		t.Fatal(e)
	}
	reject := func(scope source.Scope, r Request) {
		t.Helper()
		if pins, e := Issue(ctx, scope, r); e == nil || pins != nil {
			t.Fatal("accepted invalid request")
		}
	}
	staleBase := q
	staleBase.BaseCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	reject(s, staleBase)
	other := s
	other.Workspace = id()
	reject(other, q)
	stale := q
	stale.Version = id()
	reject(s, stale)
	stale = q
	stale.RuleVersion++
	reject(s, stale)
	stale = q
	stale.Policy = id()
	reject(s, stale)
	e = s.Within(ctx, func(tx pgx.Tx) error {
		for key, pin := range pins {
			raw, digest, _ := q.proof("main")
			if pin != digest {
				t.Fatal("digest")
			}
			var ok bool
			if err := tx.QueryRow(ctx, `select true from evidence where id=$1 and digest=$2 and source_ref=$3 and ticket_id=$4
 and kind='repository_inspection' and revision='i1' and visibility='internal' and object_id is null and expires_at>now()`, key, pin, raw, tid).Scan(&ok); err != nil {
				return err
			}
		}
		var count int
		if err := tx.QueryRow(ctx, "select count(*) from evidence").Scan(&count); err != nil || count != 2 {
			t.Fatal("unexpected evidence", err)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	change := func(query string, args ...any) {
		t.Helper()
		if err := s.Within(ctx, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, query, args...); return err }); err != nil {
			t.Fatal(err)
		}
	}
	recheck := func(proofs map[string]string, want bool) {
		t.Helper()
		change("update tickets set phase='repair' where id=$1", tid)
		for key, pin := range proofs {
			err := s.Within(ctx, func(tx pgx.Tx) error {
				files, err := Revalidate(ctx, tx, s, q, rid, "main", key, pin)
				if err == nil && string(files["src/file"].Data) != "sample" {
					t.Fatal("wrong snapshot")
				}
				return err
			})
			if (err == nil) != want {
				t.Fatalf("revalidation want %v got %v", want, err)
			}
		}
		change("update tickets set phase='analysis' where id=$1", tid)
	}
	recheck(pins, true)
	for key := range pins {
		recheck(map[string]string{key: "bad"}, false)
	}
	if e = os.Rename(dir, filepath.Dir(dir)+"/"+repo); e != nil {
		t.Fatal(e)
	}
	conn := id()
	change("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'git','demo','https://demo.invalid','git',true,'healthy')", conn, org)
	approve := func(m mirror) {
		raw, _ := json.Marshal([]mirror{m})
		t.Setenv("COLLIE_REPOSITORY_MIRRORS", string(raw))
	}
	issue := func() map[string]string {
		t.Helper()
		proofs, err := Issue(ctx, s, q)
		if err != nil || len(proofs) != 1 {
			t.Fatal(err)
		}
		return proofs
	}
	for _, loc := range []string{"https://demo.invalid/a", "ssh://demo.invalid/a"} {
		g := id()
		change("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read}')", g, org, ws, conn, loc)
		change("update repositories set mode='remote',locator=$1,grant_id=$2 where id=$3", loc, g, repo)
		reject(s, q)
		approve(mirror{repo, "remote", loc, g, "main", base})
		fresh := issue()
		recheck(fresh, true)
		recheck(pins, false)
		change("update connection_grants set revoked_at=now() where id=$1", g)
		reject(s, q)
		recheck(fresh, false)
	}
	bridge, invoke, ext, rd, inst := id(), id(), id(), id(), id()
	change("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'bridge','bridge','https://demo.invalid','bridge',true,'healthy')", bridge, org)
	change("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{invoke}')", invoke, org, ws, bridge)
	change("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'external',true,'{}')", ext, org, ws, invoke)
	change("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'rd','bridge',1,'demo','{read}','{}',$5)", rd, org, ws, ext, instruction)
	change("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,credential_hash) values($1,$2,$3,$4,'demo','synthetic')", inst, org, ws, rd)
	change("update repositories set mode='external',locator='demo',grant_id=null,instance_id=$1 where id=$2", inst, repo)
	approve(mirror{repo, "external", "demo", inst, "main", base})
	reject(s, q)
	change("update role_routes set definition_id=$1 where definition_id=$2", rd, def)
	externalPins := issue()
	recheck(externalPins, true)
	change("update agent_instances set revoked_at=now() where id=$1", inst)
	reject(s, q)
	recheck(externalPins, false)
	change("update agent_instances set revoked_at=null where id=$1", inst)
	issue()
	change("delete from member_roles where member_id=$1", wm)
	reject(s, q)
}

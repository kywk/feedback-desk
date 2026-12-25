package repository

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/ticket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRules(t *testing.T) {
	for _, tc := range []struct {
		pattern, file string
		want          bool
	}{
		{"src/*", "src/x", true}, {"src/*", "src/a/x", false}, {"src/**/*.go", "src/x.go", true}, {"**/x", "src/a/x", true}, {"src/**", "other/x", false},
	} {
		if covers([]string{tc.pattern}, tc.file) != tc.want {
			t.Fatal(tc)
		}
	}
	for _, s := range []string{"../x", "x/../y", "/x", "x\\y", "x//y", "."} {
		if relative(s) {
			t.Fatal(s)
		}
	}
	if !bound("ssh://git.invalid/a", "https://git.invalid", "ssh://git.invalid/a") {
		t.Fatal("SSH")
	}
	for _, s := range []string{"ssh://user@git.invalid/a", "https://git.invalid/a?token", "ssh://git.invalid/%2e%2e", "http://git.invalid/a", "ssh://git.invalid/a#f"} {
		if _, ok := remote(s); ok {
			t.Fatal(s)
		}
	}
	f := facts{binding: "s", modules: []string{"m"}, body: "test", tools: []string{"read"}, risk: 1}
	rule := analysis.Rule{Action: "read", Effect: "allow", Sources: []string{"s", "s2"}, Keywords: []string{"t", "other"}, Modules: []string{"m"}}
	if !f.matches(rule) {
		t.Fatal("selector")
	}
	rule.Modules = []string{"no"}
	if f.matches(rule) {
		t.Fatal("module")
	}
	rule.Modules = nil
	deny := rule
	deny.Effect = "deny"
	deny.Sources = []string{"other"}
	if _, ok := f.permission(analysis.Repository{Config: analysis.RepositoryInput{Rules: []analysis.Rule{rule, deny}}}, "read"); ok {
		t.Fatal("mixed deny")
	}
}
func TestFresh(t *testing.T) {
	pw := os.Getenv("T18_REPOSITORY_FRESH")
	if pw == "" {
		t.Skip("run test-postgres.sh")
	}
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
	org, ws, admin := id(), id(), id()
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
		exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, admin)
	}
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	scope()
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	for _, role := range []string{"admin", "developer"} {
		u, om, wm := id(), id(), id()
		if role == "admin" {
			u = admin
		}
		exec("select set_config('app.user_id',$1,true)", u)
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", u)
		sum := sha256.Sum256([]byte(role))
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '5 minutes')", id(), u, base64.RawURLEncoding.EncodeToString(sum[:]))
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", id(), org, ws, wm, role)
	}
	scope()
	conn := id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'git','demo','https://example.invalid','site',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{read,sync,comment}')", id(), org, ws, conn)
	ai, grant, provider, instruction, def := id(), id(), id(), id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'mcp','fake','https://fake.invalid','fake',true,'healthy')", ai, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{invoke}')", grant, org, ws, ai)
	exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,endpoint_mode,enabled,config) values($1,$2,$3,$4,'external','mcp',true,'{}')", provider, org, ws, grant)
	exec("insert into instructions values($1,now(),$2,$3,'rd',1,'demo','{}','{read,modify}','{}')", instruction, org, ws)
	exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'rd','fake',1,'fake','{read,modify}','{}',$5)", def, org, ws, provider, instruction)
	commit := func() {
		if e := tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
	}
	begin := func() {
		tx, e = p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		scope()
	}
	commit()
	mux := http.NewServeMux()
	Register(mux, p, ticket.Config{})
	begin()
	var git string
	if err := tx.QueryRow(ctx, "select id::text from connection_grants where connection_id=$1", conn).Scan(&git); err != nil {
		t.Fatal(err)
	}
	inst, binding := id(), id()
	exec("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,credential_hash) values($1,$2,$3,$4,'demo','paired')", inst, org, ws, def)
	exec("insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled) values($1,$2,$3,'rd',0,$4,true)", id(), org, ws, def)
	exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read}',now(),1)", binding, org, ws)
	commit()
	call := func(role, method, key, cond, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/workspaces/"+ws+"/repositories"+key, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+role)
		if cond != "" {
			if method == "POST" {
				req.Header.Set("Idempotency-Key", cond)
			} else {
				req.Header.Set("If-Match", cond)
			}
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s want %d got %d", method, want, w.Code)
		}
		return w
	}
	rule := analysis.Rule{Action: "read", Effect: "allow", PathPattern: "src/**", RiskFloor: 1, Sources: []string{binding}, Modules: []string{"demo"}, Keywords: []string{"bug"}}
	c := analysis.RepositoryInput{Name: "remote", Mode: "remote", Locator: "https://example.invalid/demo", GrantID: git, BaseBranch: "main", Purpose: "demo", Stack: []string{"go"}, Dependencies: []string{}, Rules: []analysis.Rule{rule}}
	body := func() string { b, _ := json.Marshal(c); return string(b) }
	create := func() analysis.Repository {
		t.Helper()
		w := call("admin", "POST", "", c.Name, body(), 201)
		var v analysis.Repository
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.RuleVersion != 1 || tag(v) != w.Header().Get("ETag") {
			t.Fatal("create")
		}
		return v
	}
	call("developer", "GET", "", "", "", 403)
	call("admin", "GET", "/"+id(), "", "", 404)
	call("admin", "POST", "", "", body(), 428)
	call("admin", "POST", "", "bad", strings.Replace(body(), "demo\"", "other\"", 1), 422)
	call("admin", "POST", "", "bad", strings.Replace(body(), `"name"`, `"name":"x","name"`, 1), 422)
	other := id()
	begin()
	exec("select set_config('app.workspace_id',$1,true)", other)
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'other','other','active','OTHER',1,false)", other, org)
	foreign := id()
	exec("insert into repositories(id,organization_id,workspace_id,name,mode,locator,base_branch,purpose,stack) values($1,$2,$3,'foreign','local','/other','main','demo','{}')", foreign, org, other)
	commit()
	call("admin", "GET", "/"+foreign, "", "", 404)
	c.Dependencies = []string{foreign}
	call("admin", "POST", "", "remote", body(), 422)
	c.Dependencies = []string{}
	original := body()
	remoteRepo := create()
	call("developer", "POST", "", "remote", original, 403)
	call("admin", "POST", "", "remote", strings.Replace(original, "main", "branch", 1), 409)
	key := "/" + remoteRepo.RepositoryID
	etag := call("admin", "GET", key, "", "", 200).Header().Get("ETag")
	if etag != tag(remoteRepo) {
		t.Fatal("tag mismatch")
	}
	call("admin", "PUT", key, "", original, 428)
	call("admin", "PUT", key, `"stale"`, original, 412)
	call("admin", "PUT", key, etag, strings.Replace(original, `"dependencies":[]`, `"dependencies":["`+id()+`"]`, 1), 422)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COLLIE_REPOSITORY_ROOT", root)
	dir := root + "/repo"
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(dir+"/.git/objects", 0700))
	must(os.WriteFile(dir+"/.git/HEAD", []byte("ref: refs/heads/main\n"), 0600))
	must(os.Mkdir(dir+"/src", 0700))
	must(os.Symlink(t.TempDir(), dir+"/src/escape"))
	c.Name, c.Mode, c.GrantID, c.Locator = "local", "local", "", dir
	c.Dependencies = []string{remoteRepo.RepositoryID}
	localRepo := create()
	c.Name, c.Mode, c.InstanceID, c.Locator = "external", "external", inst, "demo"
	externalRepo := create()
	c.Name = "excluded"
	c.Rules[0].Modules = []string{"other"}
	create()
	var all []analysis.Repository
	must(json.Unmarshal(call("admin", "GET", "", "", "", 200).Body.Bytes(), &all))
	if len(all) != 4 {
		t.Fatal("list")
	}
	begin()
	tid, vid, pid, rid := id(), id(), id(), id()
	exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,'a','a','a','a','open','analysis','active',1)", tid, org, ws, binding)
	exec("insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,'1','digest','bug','','{demo}','{}')", vid, org, ws, tid)
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget) values($1,$2,$3,1,1,1,true,10)", pid, org, ws)
	exec("insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state) values($1,$2,$3,$4,$5,$6,1,'test','running')", rid, org, ws, tid, vid, pid)
	work, task := id(), id()
	exec("insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch,lease_owner,lease_until) values($1,$2,$3,$4,'analysis',$5,'leased',1,now(),1,1,1,'worker',now()+interval '2 minutes')", work, org, ws, rid, "ticket:"+vid+":analysis")
	exec("insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'rd',$5,$6,'test','digest',$7,'pending',now()+interval '1 minute')", task, org, ws, work, vid, pid, map[string][]string{"repositories": {remoteRepo.RepositoryID, localRepo.RepositoryID, externalRepo.RepositoryID}})
	commit()
	begin()
	r := analysis.Run{RunID: rid, PolicyID: pid, InputRevision: "i1", PolicyRevision: "1"}
	r.Job.Ticket, r.Job.Version, r.Job.Revision, r.Job.Epoch = tid, vid, "1", 1
	r.Job.ID, r.Job.Owner, r.Job.Token, r.Job.Stage = work, "worker", 1, "analysis"
	must(r.Scope.OrganizationID.Scan(org))
	must(r.Scope.WorkspaceID.Scan(ws))
	selected := func(want ...string) {
		t.Helper()
		got, err := Select(ctx, tx, r)
		must(err)
		if !slices.Equal(got, want) {
			t.Fatalf("selected %v want %v", got, want)
		}
	}
	a, b, d := remoteRepo.RepositoryID, localRepo.RepositoryID, externalRepo.RepositoryID
	selected(a, b, d)
	// The projection still points at inst, which can read all three. Only the
	// active candidate may choose repositories or authorize subsequent access.
	exec("savepoint published")
	alt, otherInstance := id(), id()
	exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'rd','published',1,'fake','{text,read,modify}','{}',$5)", alt, org, ws, provider, instruction)
	exec("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,credential_hash) values($1,$2,$3,$4,'published','paired')", otherInstance, org, ws, alt)
	exec("insert into agent_rule_sets(organization_id,workspace_id,role,phase,draft_version,active_version) values($1,$2,'rd','analysis',2,1)", org, ws)
	exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,policy_version,priority,definition_id,enabled,data_level,tools,conditions,budget)
 values($1,$2,$3,'rd','analysis',1,0,$4,true,'development','{read}',$5,'{"tokenLimit":10,"costLimit":1,"currency":"USD"}')`, id(), org, ws, alt, map[string][]string{"repositoryIds": {b, d}, "capabilities": {"text", "read"}})
	selected(b)
	hint := agent.Route{Definition: alt, Protocol: "mcp", Instance: otherInstance, Source: "external"}
	pinned := agent.WithRepositoryRoute(ctx, hint)
	current, _, err := agent.RepositoryRoute(pinned, tx, vid)
	must(err)
	pinned = agent.WithRepositoryRoute(ctx, current)
	if ids, err := Select(pinned, tx, r); err != nil || !slices.Equal(ids, []string{b}) {
		t.Fatal("published scope", ids, err)
	}
	if _, err = AnalysisTools(pinned, tx, r, inst, []string{b}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("projected instance accepted", err)
	}
	if _, err = AnalysisTools(pinned, tx, r, otherInstance, []string{a}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("outside repository condition", err)
	}
	if _, err = Check(pinned, tx, r, b, otherInstance, "read", "src/x"); err != nil {
		t.Fatal(err)
	}
	exec("update connections set health='unknown' where id=$1", ai)
	if _, err = Check(pinned, tx, r, b, otherInstance, "read", "src/x"); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("old connection pin", err)
	}
	exec("rollback to published")
	exec("savepoint manual_review")
	exec("insert into agent_rule_sets(organization_id,workspace_id,role,phase,active_version) values($1,$2,'rd','analysis',1)", org, ws)
	exec(`insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules)
 select $1,organization_id,workspace_id,repo_id,version,'modify',path_pattern,effect,risk_floor,match_rules from repository_rules where repo_id=$2 and action='read'`, id(), a)
	target := analysis.Target{RepositoryID: a, RuleVersion: 1, AllowedPaths: []string{"src/x"}}
	completeRD := func(route agent.Route) {
		t.Helper()
		exec("update work_items set state='completed',lease_owner=null,lease_until=null where id=$1", work)
		exec("update agent_tasks set state='completed' where id=$1", task)
		exec(`insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,instance_id,message_id,dispatch_snapshot,lease_token,state,started_at,ended_at)
 values($1,$2,$3,$4,1,$5,$6,$1::uuid::text,$7,1,'completed',now(),now())`, id(), org, ws, task, def, inst, map[string]any{"route": route})
	}
	// Keep the Git grant and both repository rules valid. Vary only the
	// candidate's tools or repository scope, with a fresh pin in each case.
	for _, tc := range []struct {
		name         string
		tools        []string
		allowed      string
		read, modify bool
	}{
		{"full access", []string{"read", "modify"}, a, true, true},
		{"no modify tool", []string{"read"}, a, true, false},
		{"outside repository scope", []string{"read", "modify"}, b, false, false},
	} {
		exec("savepoint candidate")
		exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,priority,definition_id,enabled,data_level,tools,conditions,budget)
 values($1,$2,$3,'rd','analysis',0,$4,true,'development',$5,$6,'{"tokenLimit":10,"costLimit":1,"currency":"USD"}')`, id(), org, ws, def, tc.tools,
			map[string][]string{"capabilities": {"read", "modify"}, "repositoryIds": {tc.allowed}})
		route, allowed, err := agent.RepositoryRoute(ctx, tx, vid)
		must(err)
		if !slices.Equal(route.Tools, tc.tools) || !slices.Equal(allowed, []string{tc.allowed}) || route.Instance != inst {
			t.Fatalf("%s: unexpected route tools=%v repositories=%v instance=%s", tc.name, route.Tools, allowed, route.Instance)
		}
		pinned := agent.WithRepositoryRoute(ctx, route)
		for _, action := range []string{"read", "modify"} {
			want := tc.read
			if action == "modify" {
				want = tc.modify
			}
			_, err := Check(pinned, tx, r, a, inst, action, "src/x")
			if want && err != nil || !want && !errors.Is(err, agent.ErrDenied) {
				t.Errorf("%s: Check %s want allowed=%t, got %v", tc.name, action, want, err)
			}
		}
		completeRD(route)
		exec("update tickets set phase='approval' where id=$1", tid)
		exec("update workflow_runs set state='paused' where id=$1", rid)
		for _, modify := range []bool{false, true} {
			want := tc.read
			if modify {
				want = tc.modify
			}
			ok, err := ReviewPaths(ctx, tx, rid, task, target, "main", modify)
			if err != nil || ok != want {
				t.Errorf("%s: ReviewPaths modify=%t want allowed=%t, got %t, %v", tc.name, modify, want, ok, err)
			}
		}
		if ok, err := HistoryPaths(ctx, tx, rid, task, target, "main"); err != nil || !ok {
			t.Errorf("%s: AI restrictions hid readable history: %t, %v", tc.name, ok, err)
		}
		exec("rollback to candidate")
		exec("release candidate")
	}

	// A completed manual RD remains verifiable after the ticket advances.
	// This exception must not authorize another send or survive a live fence.
	exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,priority,definition_id,enabled,data_level,tools,conditions,budget)
 values($1,$2,$3,'rd','analysis',0,$4,true,'development','{read,modify}','{"capabilities":["read","modify"]}','{"tokenLimit":10,"costLimit":1,"currency":"USD"}')`, id(), org, ws, def)
	exec("update tickets set phase=phase where id=$1", tid)
	choice := map[string]any{"Role": "rd", "Phase": "analysis", "Input": vid, "Version": 2, "Policy": 1, "Definition": def,
		"Provider": map[string]any{"Organization": org, "Workspace": ws, "Provider": provider, "Connection": ai, "Grant": grant, "Gateway": "fake", "Resource": "fake", "Executor": "claim", "ProviderVersion": 1, "GrantVersion": 1, "ConnectionVersion": 1}}
	exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at)
 values($1,$2,$3,'fixture','manual','agent.selection',$4,'fixture','recorded',$5,now())`, id(), org, ws, tid, map[string]any{"Choice": choice})
	manual, _, err := agent.RepositoryRoute(ctx, tx, vid)
	must(err)
	if manual.Pin.SelectionVersion != 2 {
		t.Fatal("missing selection version")
	}
	completeRD(manual)
	review := func(label string, want bool) {
		t.Helper()
		ok, err := ReviewPaths(ctx, tx, rid, task, target, "main", true)
		if err != nil || ok != want {
			t.Fatal(label, ok, err)
		}
	}
	review("completed", true)
	exec("update tickets set phase='approval' where id=$1", tid)
	exec("update workflow_runs set state='paused' where id=$1", rid)
	review("approval", true)
	if _, _, err = agent.RepositoryRoute(agent.WithRepositoryRoute(ctx, manual), tx, vid); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal("stale live selection", err)
	}
	for _, mutation := range []struct {
		sql     string
		history bool
	}{
		{"update tickets set control='manual_takeover'", true},
		{"update tickets set current_revision=2", true},
		{"update workflow_runs set stopped_at=now()", true},
		{"update workflow_runs set state='running'", true},
		{"update tickets set phase='handoff'", true},
		{"update connection_grants set revoked_at=now()", false},
		{"update connections set health='unhealthy'", true},
		{"update agent_rules set enabled=enabled", true},
		{"update agent_tasks set state='pending'", false},
	} {
		exec("savepoint fence")
		exec(mutation.sql)
		review(mutation.sql, false)
		if mutation.sql == "update tickets set current_revision=2" {
			if _, _, err := agent.ReviewRepositoryRoute(ctx, tx, vid, manual); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal("prior input authorized for approval", err)
			}
			if _, err := agent.Candidates(ctx, tx, "rd", "analysis", vid, nil); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal("prior input authorized for dispatch", err)
			}
		}
		// Read-only secondary proofs in execution must use the same live gates.
		if ok, err := ReviewPaths(ctx, tx, rid, task, target, "main", false); err != nil || ok {
			t.Fatal("execution read", mutation.sql, ok, err)
		}
		if ok, err := HistoryPaths(ctx, tx, rid, task, target, "main"); err != nil || ok != mutation.history {
			t.Error("history", mutation.sql, ok, err)
		}
		exec("rollback to fence")
	}
	history := func(label, repo string, want bool) {
		t.Helper()
		probe := target
		probe.RepositoryID = repo
		if ok, err := HistoryPaths(ctx, tx, rid, task, probe, "main"); err != nil || ok != want {
			t.Errorf("%s: history=%t want=%t err=%v", label, ok, want, err)
		}
	}
	history("remote", a, true)
	history("local", b, true)
	history("external", d, true)
	exec("savepoint authority")
	exec("update connections set health='unhealthy',checked_at=now() where id=$1", ai)
	history("external health", d, true)
	history("remote after AI test", a, true)
	exec("rollback to authority")
	exec("update connection_grants set revoked_at=now() where id=$1", grant)
	history("AI grant independent of Git", a, true)
	history("AI grant independent of local", b, true)
	history("external channel grant", d, false)
	exec("rollback to authority")
	exec("update connection_grants set revoked_at=now() where id=$1", git)
	history("Git grant", a, false)
	history("Git grant independent of external", d, true)
	exec("rollback to authority")
	exec("update connections set enabled=false where id=$1", ai)
	history("disabled channel", d, false)
	exec("rollback to authority")
	exec("update agent_instances set revoked_at=now() where id=$1", inst)
	history("revoked instance", d, false)
	exec("rollback to authority")
	exec("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,credential_hash) values($1,$2,$3,$4,'other','paired')", otherInstance, org, ws, def)
	exec("update repositories set instance_id=$1 where id=$2", otherInstance, d)
	history("rebound instance", d, false)
	exec("rollback to authority")
	exec("update agent_rules set enabled=false where role='rd'")
	exec("update agent_rule_sets set draft_version=2, active_version=2 where role='rd'")
	exec(`insert into agent_rules(id,organization_id,workspace_id,role,phase,policy_version,priority,definition_id,enabled,data_level,tools,conditions,budget)
 select $1,organization_id,workspace_id,role,phase,2,priority,definition_id,true,data_level,'{}',conditions,budget from agent_rules where role='rd' and policy_version=1`, id())
	history("published RD version", a, true)
	review("published RD version", false)
	exec("rollback to authority")
	exec("update policies set enabled=false")
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget) values($1,$2,$3,2,1,1,true,10)", id(), org, ws)
	history("superseded policy", a, true)
	review("superseded policy", false)
	exec("update policies set enabled=false where enabled")
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget) values($1,$2,$3,3,0,1,true,10)", id(), org, ws)
	history("lower current risk limit", a, false)
	exec("rollback to authority")
	for _, rule := range []struct {
		label, pattern, effect, source string
		floor                          int
	}{
		{"outside path", "other/**", "allow", binding, 1},
		{"deny", "src/**", "deny", binding, 1},
		{"different source", "src/**", "allow", id(), 1},
		{"excess risk", "src/**", "allow", binding, 2},
	} {
		exec(`insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules)
 values($1,$2,$3,$4,2,'read',$5,$6,$7,$8)`, id(), org, ws, a, rule.pattern, rule.effect, rule.floor, map[string][]string{"sources": {rule.source}, "modules": {}, "keywords": {}})
		history(rule.label, a, false)
		exec("rollback to authority")
	}
	exec("update tickets set phase='repair' where id=$1", tid)
	review("approved", true)
	exec("rollback to manual_review")
	r.Job.Token++
	selected()
	r.Job.Token--
	exec("savepoint suggestion")
	exec("insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route) values($1,$2,$3,$4,$5,'bug','demo',$6,1,'technical_analysis')", id(), org, ws, rid, task, map[string][]string{"suggestedRepositories": {"excluded", "external", foreign}})
	selected(d, a, b)
	exec("rollback to suggestion")
	tools, err := AnalysisTools(ctx, tx, r, inst, []string{a, b, d})
	must(err)
	if len(tools) != 3 || !slices.Equal(tools[b], []string{"read"}) {
		t.Fatal("unexpected tools")
	}
	if _, err = AnalysisTools(ctx, tx, r, inst, []string{a, foreign}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("foreign target")
	}
	exec("update tickets set control='manual_takeover'")
	selected()
	exec("update tickets set control='active'")
	exec("update source_bindings set allowed_actions='{}'")
	selected()
	exec("update source_bindings set allowed_actions='{read}'")
	check := func(repo, instance, action, file string, ok bool) {
		t.Helper()
		perm, err := Check(ctx, tx, r, repo, instance, action, file)
		if ok && (err != nil || perm.RiskFloor != 1) || !ok && !errors.Is(err, agent.ErrDenied) {
			t.Fatal(file, err)
		}
	}
	check(d, inst, "read", "src/a", true)
	check(d, id(), "read", "src/a", false)
	check(a, inst, "modify", "src/a", false)
	check(b, inst, "read", "src/escape/x", false)
	check(b, inst, "read", "outside/x", false)
	check(b, inst, "read", "src/x", true)
	check(b, inst, "read", "src/.git/config", false)
	exec("update connections set enabled=false where id=$1", conn)
	selected(b, d)
	exec("update connections set enabled=true where id=$1", conn)
	exec("update connection_grants set revoked_at=now() where id=$1", git)
	selected(b, d)
	check(a, inst, "read", "src/a", false)
	must(os.Rename(dir, root+"/moved"))
	must(os.Symlink(root+"/moved", dir))
	selected(d)
	exec("update agent_instances set revoked_at=now() where id=$1", inst)
	selected()
	must(tx.Rollback(ctx))
	begin()
	exec("update connection_grants set revoked_at=now() where id=$1", git)
	commit()
	call("admin", "PUT", key, etag, original, 422)
	// Restore a committed run for replacement and stale-work checks.
	w := call("admin", "PUT", key, etag, strings.Replace(original, "allow", "deny", 1), 200)
	if w.Header().Get("ETag") == etag {
		t.Fatal("version")
	}
	call("admin", "PUT", key, etag, original, 412)
	if call("admin", "POST", "", "remote", original, 201).Header().Get("ETag") != etag {
		t.Fatal("lost receipt")
	}
	begin()
	var ok bool
	must(tx.QueryRow(ctx, `select (select count(*) from repository_rules where repo_id=$1)=2
 and (select count(*) from audit_logs where target_ref=$1::uuid::text)=2 and (select state from workflow_runs where id=$2)='cancelled' and (select state from agent_tasks where id=$3)='cancelling'`, a, rid, task).Scan(&ok))
	commit()
	if !ok {
		t.Fatal("history or stop")
	}
}

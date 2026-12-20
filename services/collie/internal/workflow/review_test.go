package workflow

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

	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestT19(t *testing.T) {
	if os.Getenv("T19_FRESH") == "" {
		t.Skip("isolated Flyway database only")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T19_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" {
		t.Fatal("requires local fixture")
	}

	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("requires fresh database")
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws := newID(), newID()
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true)", org, ws)
	exec("select set_config('app.user_id',$1,true)", newID())
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	user, om, wm := newID(), newID(), newID()
	exec("select set_config('app.user_id',$1,true)", user)
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", user)
	sum := sha256.Sum256([]byte("fixture"))
	exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '5 minutes')", newID(), user, base64.RawURLEncoding.EncodeToString(sum[:]))
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
	seed := func(table, cols, values string, args ...any) {
		t.Helper()
		exec("insert into "+table+"(id,organization_id,workspace_id,"+cols+") values($1,$2,$3,"+values+")", append([]any{args[0], org, ws}, args[1:]...)...)
	}
	seed("workspace_members", "member_id,state", "$4,'active'", wm, om)
	seed("member_roles", "member_id,role", "$4,'reviewer'", newID(), wm)
	cli := org + "." + ws + "." + user + "." + newID()
	cliDigest := sha256.Sum256([]byte(cli))
	seed("api_tokens", "member_id,kind,digest,scopes,expires_at", "$4,'cli',$5,'{tickets:read,tickets:write}',now()+interval '5 minutes'", newID(), wm, base64.RawURLEncoding.EncodeToString(cliDigest[:]))
	binding, tid, version, pol, run, work, task, aid, ev := newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID()
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "'builtin','builtin','manual','{}','{read}',now(),1", binding)
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$4,'builtin','a','a','a','open','approval','active',1", tid, binding)
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$4,1,'s1','digest','test','','{}','{}'", version, tid)
	seed("policies", "mode,version,max_risk,max_parallel,enabled", "'controlled_repair',1,2,1,true", pol)
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','paused'", run, tid, version, pol)
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch", "$4,'analysis','test','completed',1,now(),1,1,1", work, run)
	seed("agent_tasks", "work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline", "$4,'rd',$5,$6,'op','digest','{}','completed',now()", task, work, version, pol)
	seed("analyses", "run_id,task_id,classification,summary,findings,risk,route", `$4,$5,'bug','demo','{"decision":"approval_required"}',2,'analysis'`, aid, run, task)
	seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility", "$4,'test','fixture','i1','digest','internal'", ev, tid)
	for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
		f := newID()
		seed("assessments", "analysis_id,factor,score,reason", "$4,$5,2,'test'", f, aid, name)
		seed("assessment_evidence", "assessment_id,evidence_id", "$4,$5", newID(), f, ev)
	}
	r := analysis.Run{RunID: run, PolicyID: pol, InputRevision: "i1", PolicyRevision: "1"}
	r.Job.Version = version
	plan := analysis.Plan{PlanID: newID(), PlanRevision: "1", Scope: "scope", Strategy: "strategy", Acceptance: "accept", Verification: "verify"}
	for i := range 2 {
		repo := newID()
		seed("repositories", "name,mode,locator,base_branch,purpose,stack", "$4,'local','/synthetic','main','test','{}'", repo, fmt.Sprint(i))
		for _, op := range []string{"read", "modify"} {
			seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", "$4,1,$5,'src/**','allow',0,'{}'", newID(), repo, op)
		}
		plan.Targets = append(plan.Targets, analysis.Target{RepositoryID: repo, BaseCommit: "base", AllowedPaths: []string{"src/a"}, RuleVersion: 1, DeployOrder: int64(i)})
	}
	plan.Digest, e = policy.Digest(r, "R2", plan)
	if e != nil {
		t.Fatal(e)
	}
	seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", "$4,1,$5,2,'scope','strategy','accept','verify'", plan.PlanID, run, plan.Digest)
	for _, x := range plan.Targets {
		seed("repair_targets", "plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version", "$4,$5,'base','{src/a}',$6,1", newID(), plan.PlanID, x.RepositoryID, x.DeployOrder)
	}
	conn, grant, provider, instruction, def := newID(), newID(), newID(), newID(), newID()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','demo','synthetic','fake',true,'healthy')", conn, org)
	seed("connection_grants", "connection_id,resource_ref,actions", "$4,'fake','{invoke}'", grant, conn)
	seed("ai_providers", "grant_id,kind,enabled,config", "$4,'managed',true,'{}'", provider, grant)
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", "'pm',1,'test','{}','{}','{}'", instruction)
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", "$4,'pm','demo',1,'fake','{}','{}',$5", def, provider, instruction)
	seed("role_routes", "role,priority,definition_id,enabled", "'pm',1,$4,true", newID(), def)
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	base := "base"
	svc := Reviews{Inspect: func(_ context.Context, _ pgx.Tx, _ analysis.Run, x analysis.Target) (string, bool, error) {
		if x.DeployOrder == 1 {
			return base, base != "deny", nil
		}
		return "base", true, nil
	}}
	mux := http.NewServeMux()
	ticket.Register(mux, p, ticket.Config{Reviews: svc})
	root := "/api/v1/workspaces/" + ws
	path := "/tickets/" + tid
	token := cli
	tag := `"v1"`
	call := func(method, url, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, root+url, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", tag)
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	post := func(k, b string) *httptest.ResponseRecorder { return call("POST", path+"/actions", k, b) }
	body := fmt.Sprintf(`{"action":"approve","planId":"%s","planRevision":"1","policyRevision":"1","reason":"test"}`, plan.PlanID)
	if w := post("token", body); w.Code != 403 {
		t.Fatal(w.Code)
	}
	token = "fixture"
	if w := post("staff", `{"action":"takeover"}`); w.Code != 403 {
		t.Fatal(w.Code)
	}
	for b, want := range map[string]int{"deny": 403, "": 403, "changed": 412} {
		base = b
		if w := post("one", body); w.Code != want {
			t.Fatal(b, w.Code, w.Body)
		}
	}
	base = "base"
	if w := call("GET", path, "", ""); !strings.Contains(w.Body.String(), `"allowedActions":["approve","reject"]`) {
		t.Fatal(w.Body)
	}
	access := ticket.AnalysisAccess{Org: org, Workspace: ws, User: user, Ticket: tid, Input: "i1", Source: "s1", Builtin: true}

	if w := post("wrong", strings.Replace(body, `"policyRevision":"1"`, `"policyRevision":"2"`, 1)); w.Code != 412 {
		t.Fatal(w.Code)
	}
	// Exercise rejection in a savepoint so the HTTP race uses the same snapshot.
	e = platform.WithScope(ctx, p, accessScope(access), func(tx pgx.Tx) error {
		sub, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		defer sub.Rollback(ctx)
		err = svc.ReviewPlan(ctx, sub, accessScope(access), tid, analysis.Review{Action: "reject", PlanID: plan.PlanID, PlanRevision: "1", PolicyRevision: "1", Reason: "test"})
		if err != nil {
			return err
		}
		var rejected bool
		err = sub.QueryRow(ctx, `select (select count(*) from repair_approvals where decision='reject')=2 and control='blocked' and phase='handoff' from tickets where id=$1`, tid).Scan(&rejected)
		if err == nil && !rejected {
			return fmt.Errorf("incomplete rejection")
		}
		return err
	})
	if e != nil {
		t.Fatal(e)
	}
	ch := make(chan int, 2)
	for _, k := range []string{"one", "two"} {
		go func() { ch <- post(k, body).Code }()
	}
	a, b := <-ch, <-ch
	if min(a, b) != 202 || max(a, b) != 412 {
		t.Fatal(a, b)
	}
	winner := "one"
	w := post(winner, body)
	if w.Code == 412 {
		winner = "two"
		w = post(winner, body)
	}
	if changed := post(winner, strings.Replace(body, "approve", "reject", 1)); changed.Code != 409 {
		t.Fatal(changed.Code)
	}
	var receipt analysis.Receipt
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || call("GET", "/operations/"+receipt.OperationID, "", "").Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	check := func(want bool, change string) {
		t.Helper()
		err := platform.WithScope(ctx, p, accessScope(access), func(tx pgx.Tx) error {
			if change != "" {
				if _, err := tx.Exec(ctx, change); err != nil {
					return err
				}
			}
			access.Tx = tx
			hidden, err := svc.History(ctx, access, func(context.Context, ticket.AnalysisAccess, analysis.Approval, []string) (bool, error) {
				return false, nil
			})
			if err != nil || len(hidden) != 0 {
				return fmt.Errorf("visibility filter failed: %v", err)
			}
			h, err := svc.History(ctx, access, func(context.Context, ticket.AnalysisAccess, analysis.Approval, []string) (bool, error) {
				return true, nil
			})
			if err != nil {
				return err
			}
			if len(h) != 1 || h[0].Effective != want || h[0].ReviewerID != user {
				return fmt.Errorf("history: %+v", h)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(true, "")
	base = "changed"
	check(false, "")
	base = "base"
	check(false, "delete from member_roles where role='reviewer'")
	if w := post(winner, body); w.Code != 403 {
		t.Fatal(w.Code)
	}

	e = platform.WithScope(ctx, p, accessScope(access), func(tx pgx.Tx) error {
		if err := svc.Invalidate(ctx, tx, tid, run, plan.PlanID, plan.Digest); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", newID(), org, ws, wm)
		return err
	})
	if e != nil {
		t.Fatal(e)
	}
	tag = call("GET", path, "", "").Header().Get("ETag")
	if w := post("return", `{"action":"return_ai"}`); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	if w := call("GET", path, "", ""); !strings.Contains(w.Body.String(), `"inputRevision":"i2"`) || !strings.Contains(w.Body.String(), `"progress":"triage"`) {
		t.Fatal(w.Body)
	}
	check(false, "")
}

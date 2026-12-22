package authority

import (
	"collie/internal/agent"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func database(t *testing.T) *pgx.Conn {
	t.Helper()
	if os.Getenv("R6_POSTGRES") != "1" {
		t.Skip("R6_POSTGRES=1 starts disposable PostgreSQL")
	}
	docker := func(args ...string) string {
		b, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			t.Fatal(err, string(b))
		}
		return strings.TrimSpace(string(b))
	}
	secret := uuid.NewString()
	id := docker("run", "--pull=never", "--rm", "-d", "--tmpfs", "/var/lib/postgresql/data", "-e", "POSTGRES_PASSWORD="+secret, "-p", "127.0.0.1::5432", "postgres:16.11-alpine")
	t.Cleanup(func() { docker("stop", "-t", "1", id) })
	host := docker("port", id, "5432/tcp")
	ctx := context.Background()
	for range 100 {
		conn, err := pgx.Connect(ctx, "postgres://postgres:"+secret+"@"+host+"/postgres?sslmode=disable")
		if err != nil {
			time.Sleep(150 * time.Millisecond)
			continue
		}
		t.Cleanup(func() { conn.Close(ctx) })
		sql, err := os.ReadFile("../../../db/migrations/V1__init.sql")
		if err != nil {
			t.Fatal(err)
		}
		_, err = conn.Exec(ctx, "begin; create role collie_app; create role collie_vault; create table flyway_schema_history(id int);"+string(sql)+";commit;")
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	t.Fatal("postgres unavailable")
	return nil
}

func TestAuthority(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, ticket, version, policy, work, def, task, attempt := id(), id(), id(), id(), id(), id(), id(), id(), id()
	scope := platform.Scope{}
	scope.OrganizationID.Scan(org)
	scope.WorkspaceID.Scan(ws)
	scope.UserID.Scan(id())
	seed := func(table, cols, values string) {
		t.Helper()
		_, err := db.Exec(ctx, fmt.Sprintf("insert into %s(id,organization_id,workspace_id,%s) values('%s','%s','%s',%s)", table, cols, strings.Split(values, "|")[0], org, ws, strings.Split(values, "|")[1]))
		if err != nil {
			t.Fatal(table, err)
		}
	}
	_, err := db.Exec(ctx, fmt.Sprintf(`insert into organizations(id,slug,name,state) values('%s','org','test','active');
 insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values('%s','%s','ws','test','active','X',1,false);`, org, ws, org))
	if err != nil {
		t.Fatal(err)
	}
	binding, connection, grant, provider, instruction := id(), id(), id(), id(), id()
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", binding+"|'builtin','builtin','manual','{}','{read}',now(),1")
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", ticket+"|'"+binding+"','a','a','a','a','open','triage','active',42")
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", version+"|'"+ticket+"',42,'42','digest','test','','{}','{}'")
	seed("policies", "version,max_risk,max_parallel,enabled,token_budget", policy+"|1,1,1,true,10")
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'pm',1,'test','{}','{read}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", provider+"|'"+grant+"','managed',true,'responses','{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','pm','test',1,'test','{text,read}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',0,'"+def+"',true")
	run := id()
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", run+"|'"+ticket+"','"+version+"','"+policy+"',1,'test','running'")
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'"+run+"','triage','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	member, wm, repo := id(), id(), id()
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','test',false)", scope.UserID)
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", member, org, scope.UserID)
	seed("workspace_members", "member_id,state", wm+"|'"+member+"','active'")
	seed("member_roles", "member_id,role", id()+"|'"+wm+"','developer'")
	seed("repositories", "name,mode,locator,base_branch,purpose,stack", repo+"|'test','local','/synthetic','main','test','{}'")
	seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", id()+"|'"+repo+"',1,'read','**','allow',0,'{}'")
	old := id()
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", old+"|'"+ticket+"',41,'41','old','test','','{}','{}'")
	plan, target, approval := id(), id(), id()
	seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", id()+"|'"+repo+"',1,'modify','src/**','allow',0,'{}'")
	seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", plan+"|'"+run+"',1,'plan',1,'src','fix','ok','test'")
	seed("repair_targets", "plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version", target+"|'"+plan+"','"+repo+"','base','{src}',1,1")
	seed("repair_approvals", "target_id,ticket_version_id,reviewer_id,decision,plan_digest,policy_id,reason", approval+"|'"+target+"','"+version+"','"+wm+"','approve','plan','"+policy+"','test'")
	exec("set role collie_app")
	decision := Decision{Tool: true, Caller: true, Source: true, Credential: true, Egress: true, Revision: "v1", Repositories: map[string][]string{repo: {"read"}}}
	receipt := Receipt{Source: "managed", Provider: provider, Protocol: "responses", OperationKey: attempt, Attempt: attempt, External: "remote", Context: "ctx", Proof: "proof", Status: "running"}
	auth, err := New(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (Decision, error) {
		return decision, nil
	}, func(context.Context, pgx.Tx, agent.Task, string) (Receipt, error) { return receipt, nil })
	if err != nil {
		t.Fatal(err)
	}
	s := agent.Store{DB: db, Auth: auth}
	r := agent.Request{WriterEpoch: 1, WorkLease: 1, Task: task, Work: work, Version: version, Policy: policy, Key: "key", Authorization: "digest", Phase: "triage", Required: []string{"text", "read"}, Deadline: time.Now().Add(time.Minute), MaxTokens: 10, Currency: "USD"}
	r.Input = []byte(fmt.Sprintf(`{"schema_version":"1.0","role":"pm","ticket_ref":"%s","input_revision":"42","summary":"test","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"}`, ticket, task, attempt))
	route := agent.Route{Source: "managed", Protocol: "responses", Definition: def}
	scoped := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := platform.WithScope(ctx, db, scope, fn); err != nil {
			t.Fatal(err)
		}
	}
	change := func(sql string) {
		t.Helper()
		scoped(func(tx pgx.Tx) error { _, err := tx.Exec(ctx, sql); return err })
	}
	scoped(func(tx pgx.Tx) error {
		var err error
		r.Authorization, err = auth.Plan(ctx, tx, scope, r, route, 1)
		return err
	})
	deny := func(err error) {
		t.Helper()
		if !errors.Is(err, agent.ErrDenied) {
			t.Fatalf("expected denial, got %v", err)
		}
	}
	scoped(func(tx pgx.Tx) error {
		for _, field := range []string{"instruction_revision", "policy_revision", "input_revision"} {
			bad := r
			bad.Input = []byte(strings.Replace(string(r.Input), `"`+field+`":"`, `"`+field+`":"9`, 1))
			_, err := auth.Plan(ctx, tx, scope, bad, route, 1)
			deny(err)
		}
		l := snapshot{Mode: "controlled_repair", Run: run, Capabilities: []string{"modify"}, Risk: 1}
		in := input{Role: "rd", Stage: "repair", Approval: approval, Repositories: []string{repo}}
		repair := agent.Task{Request: r, Route: agent.Route{Tools: []string{"modify"}}}
		repair.Required = []string{"modify"}
		g := agent.Grant{Approval: true, Repositories: map[string][]string{repo: {"modify"}}}
		check := func() error { return denyMissing(l.repositories(ctx, tx, repair, in, g, agent.Event{})) }
		if err := check(); err != nil {
			return err
		}
		repair.Version = old
		deny(check())
		repair.Version = version
		g.Repositories[repo] = []string{"read"}
		deny(check())
		g.Repositories[repo] = []string{"modify"}
		l.Risk = 0
		deny(check())
		return nil
	})
	decision.Egress = false
	_, err = s.Dispatch(ctx, scope, r, route, "")
	deny(err)
	decision.Egress = true
	a, err := s.Dispatch(ctx, scope, r, route, "")
	if err != nil {
		t.Fatal(err)
	}
	e := agent.Event{Action: "started", Attempt: attempt, Lease: a.Lease, Proof: "proof", External: "remote", Context: "ctx"}
	receipt.OperationKey = "wrong"
	if _, err = s.Apply(ctx, scope, task, e); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	receipt.OperationKey = attempt
	if a, err = s.Apply(ctx, scope, task, e); err != nil {
		t.Fatal(err)
	}
	scoped(func(tx pgx.Tx) error {
		result := []byte(`{"ok":true}`)
		completed := e
		completed.Action = "completed"
		completed.Result = result
		receipt.Status = "completed"
		receipt.Result = result
		if err := auth.Verify(ctx, tx, a, completed); err != nil {
			return err
		}
		completed.Result = []byte(`{"ok":false}`)
		if !errors.Is(auth.Verify(ctx, tx, a, completed), agent.ErrInvalid) {
			t.Fatal("accepted changed result")
		}
		completed.Result = result
		completed.Tokens = 1
		if !errors.Is(auth.Verify(ctx, tx, a, completed), agent.ErrInvalid) {
			t.Fatal("accepted changed usage")
		}
		receipt.Result = nil
		return nil
	})
	e = agent.Event{Action: "tool", Attempt: attempt, Lease: a.Lease, Tool: "read", Repository: id(), OperationKey: "tool", ArgumentsDigest: "digest"}
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)
	e.Repository = repo
	decision.Tool = false
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)
	decision.Tool = true
	if _, err = s.Apply(ctx, scope, task, e); err != nil {
		t.Fatal(err)
	}
	e.Action = "heartbeat"
	decision.Source = false
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)
	decision.Source = true
	change("update workspace_members set state='suspended'")
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)
	change("update workspace_members set state='active'")
	if _, err = s.Apply(ctx, scope, task, e); err != nil {
		t.Fatal(err)
	}
	// Roll back each mutation to isolate the reason for denial.
	for _, sql := range []string{
		"update connection_grants set revoked_at=now()",
		"update connection_grants set actions='{read}'",
		"update source_bindings set allowed_actions='{}'",
		"update tickets set control='manual_takeover'",
		"update workflow_runs set version_id='" + old + "'",
		"update tickets set current_revision=41",
		"update workflow_runs set state='paused'",
		"update role_routes set priority=1",
		"update policies set enabled=false",
		"update work_items set lease_token=2",
		"update repositories set locator='/other'",
	} {
		scoped(func(tx pgx.Tx) error {
			nested, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			if _, err = nested.Exec(ctx, sql); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			_, err = auth.Authorize(ctx, nested, scope, a, e)
			if !errors.Is(err, agent.ErrDenied) {
				t.Fatalf("%s: %v", sql, err)
			}
			return nested.Rollback(ctx)
		})
	}
	decision.Revision = "v2"
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)
	decision.Revision = "v1"
	change("update work_items set lease_until=clock_timestamp()+interval '100 milliseconds'")
	time.Sleep(150 * time.Millisecond)
	_, err = s.Apply(ctx, scope, task, e)
	deny(err)

	decision.Source = false
	decision.Recovery = true
	if _, err = s.Recover(ctx, scope, task); err != nil {
		t.Fatal(err)
	}
	e = agent.Event{Attempt: attempt, Lease: a.Lease, Action: "cancel"}
	if _, err = s.Apply(ctx, scope, task, e); err != nil {
		t.Fatal(err)
	}
	e.Action = "cancelled"
	e.OperationKey = "cancel-key"
	receipt.OperationKey = e.OperationKey
	e.External = "remote"
	e.Context = "ctx"
	e.Proof = "proof"
	e.Stop = "stop"
	e.Release = "release"
	receipt.Status = "cancelled"
	receipt.Stop = "stop"
	if _, err = s.Apply(ctx, scope, task, e); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	receipt.Release = "release"
	receipt.Reconciled = true
	if _, err = s.Apply(ctx, scope, task, e); !errors.Is(err, agent.ErrConflict) {
		t.Fatal("pending tool", err)
	}
	change("update operation_receipts set state='recorded' where action='agent.tool.read'")
	if _, err = s.Apply(ctx, scope, task, e); err != nil {
		t.Fatal(err)
	}
}

func TestMissingVerifiers(t *testing.T) {
	if _, err := New(nil, nil); !errors.Is(err, agent.ErrDenied) {
		t.Fatal(err)
	}
}

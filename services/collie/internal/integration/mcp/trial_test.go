package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"testing"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/agentadmin"
	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPullTrial(t *testing.T) {
	for _, protocol := range []string{"mcp", "bridge"} {
		t.Run(protocol, func(t *testing.T) {
			ctx := t.Context()
			db := database(t)
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(ctx, q, args...); err != nil {
					t.Fatal(err)
				}
			}
			id := func() string { return uuid.Must(uuid.NewV7()).String() }
			org, ws, user, member, wm, conn, grant, ref, provider, def, inst, guide := id(), id(), id(), id(), id(), id(), id(), id(), id(), id(), id(), id()
			session := secret()
			hash := sha256.Sum256([]byte(session))
			endpoint := "https://192.0.2.1/" + protocol
			t.Setenv("COLLIE_CONNECTION_ENDPOINTS", endpoint)
			exec("insert into organizations(id,slug,name,state) values($1,$2,'test','active')", org, id())
			exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','test',false)", user)
			exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", id(), user, base64.RawURLEncoding.EncodeToString(hash[:]))
			exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", member, org, user)
			exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'test','test','active','T',1,false)", ws, org)
			exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, member)
			exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, ws, wm)
			exec("insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'synthetic','1','fixture')", ref, org)
			exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,$3,'test',$4,'fixture',true,'healthy',$5)", conn, org, protocol, endpoint, ref)
			exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fixture','{invoke}')", grant, org, ws, conn)
			exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read}',now(),1)", id(), org, ws)
			exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled,token_budget) values($1,$2,$3,1,1,5,true,10)", id(), org, ws)
			exec("insert into instructions(id,organization_id,workspace_id,role,version,body,knowledge_refs,allowed_tools,allowed_commands) values($1,$2,$3,'pm',1,'private','{}','{read}','{}')", guide, org, ws)
			exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,endpoint_mode,enabled,config) values($1,$2,$3,$4,'external',$5,true,'{}')", provider, org, ws, grant, protocol)
			exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'pm','test',1,'fixture','{text,read}','{}',$5)", def, org, ws, provider, guide)
			exec("insert into agent_instances(id,organization_id,workspace_id,definition_id,name,max_parallel) values($1,$2,$3,$4,'test',2)", inst, org, ws, def)
			cfg, err := pgxpool.ParseConfig(db.Config().ConnString())
			if err != nil {
				t.Fatal("pool")
			}
			cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
				_, err := c.Exec(ctx, "set session authorization collie_app")
				return err
			}
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal("pool")
			}
			defer pool.Close()
			dir := t.TempDir()
			if err = os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			site := agentadmin.Site{Organization: org, Workspace: ws, Provider: provider, Connection: conn, Grant: grant, GrantVersion: 1, ConnectionVersion: 1, Resource: "fixture", SecretRef: ref, Endpoint: endpoint, Address: netip.MustParseAddr("192.0.2.1"), Dir: dir, KeyFile: dir + "/fixture", Trial: &agentadmin.Limits{Tokens: 10, Currency: "USD"}}
			config, _ := json.Marshal([]agentadmin.Site{site})
			if os.WriteFile(site.KeyFile, []byte(secret()), 0600) != nil || os.WriteFile(dir+"/config", config, 0600) != nil {
				t.Fatal("fixture")
			}
			h, err := agentadmin.Load(pool, dir+"/config")
			if err != nil {
				t.Fatal(err)
			}
			mux := http.NewServeMux()
			agentadmin.RegisterServices(mux, pool, agentadmin.Services{Trials: h})
			var scope platform.Scope
			scope.OrganizationID.Scan(org)
			scope.WorkspaceID.Scan(ws)
			service, sm, sw := id(), id(), id()
			scope.UserID.Scan(service)
			exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','test',false)", service)
			exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", sm, org, service)
			exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", sw, org, ws, sm)
			exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", id(), org, ws, sw)
			auth, err := NewAuthority(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (authority.Decision, error) {
				return authority.Decision{}, agent.ErrDenied
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			s := Server{Scope: scope, Store: agent.Store{DB: pool, Auth: auth}}
			allow := true
			check := func(_ context.Context, _ pgx.Tx, sc platform.Scope, task agent.Task, e agent.Event) (authority.Decision, error) {
				return authority.Decision{Caller: sc == scope, Credential: e.Instance == inst, Source: task.Route.Pin.Reason == "confirmed_sample", Egress: allow, Revision: "fixture"}, nil
			}
			mux.Handle("/"+protocol, s.WithTrials(h, check))
			post := func(path, token, key string, payload Object, status int) Object {
				t.Helper()
				b, _ := json.Marshal(payload)
				req := httptest.NewRequest("POST", path, bytes.NewReader(b))
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("Idempotency-Key", key)
				req.Header.Set("If-Match", `"v1"`)
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, req)
				if w.Code != status {
					t.Fatalf("%s got %d want %d", path, w.Code, status)
				}
				var out Object
				if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
					t.Fatal(err)
				}
				return out
			}
			var token string
			call := func(name string, args Object, status int) Object {
				t.Helper()
				out := post("/"+protocol, token, "", Object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": Object{"name": name, "arguments": args}}, status)
				if status != 200 {
					return nil
				}
				return out["result"].(Object)["structuredContent"].(Object)
			}
			start := func(key string, confirmed bool, status int) Object {
				t.Helper()
				return post("/api/v1/workspaces/"+ws+"/agent-trials", session, key, Object{"definitionId": def, "sampleId": "synthetic_basic", "confirmed": confirmed}, status)
			}
			start("no", false, 422)
			start("unpaired", true, 503)
			code, err := s.Issue(ctx, inst)
			if err != nil {
				t.Fatal(err)
			}
			token = call("task_pair", Object{"code": code}, 200)["credential"].(string)
			for _, mode := range []string{"complete", "expired", "revoke"} {
				task := start(mode, true, 200)["taskId"]
				if start(mode, true, 200)["taskId"] != task {
					t.Fatal("replay")
				}
				list := call("task_list", Object{"cursor": ""}, 200)["taskIds"].([]any)
				if len(list) != 1 || list[0] != task {
					t.Fatal("missing sample")
				}
				claim := Object{"taskId": task, "operationKey": "claim"}
				allow = false
				call("task_claim", claim, 403)
				allow = true
				got := call("task_claim", claim, 200)
				call("task_claim", claim, 409)
				if len(got["tools"].([]any)) != 0 || len(got) != 7 {
					t.Fatal("projection")
				}
				beat := Object{"attemptId": got["attemptId"], "leaseToken": 2}
				call("task_heartbeat", beat, 409)
				beat["leaseToken"] = got["leaseToken"]
				if call("task_heartbeat", beat, 200)["decision"] != "continue" {
					t.Fatal("renew")
				}
				call("task_tool_call", Object{"attemptId": got["attemptId"], "leaseToken": 1, "tool": "read", "arguments": Object{"repository": "fixture"}, "operationKey": "tool"}, 403)
				result := got["input"].(Object)
				delete(result, "ticket_ref")
				result["classification"] = "bug"
				result["questions"] = []string{}
				result["next_action"] = "handoff"
				submit := Object{"result": result, "attemptId": got["attemptId"], "leaseToken": 1, "operationKey": "submit"}
				result["evidence_refs"] = []string{"unapproved"}
				call("task_submit", submit, 422)
				result["evidence_refs"] = []string{}
				want := "completed"
				if mode == "complete" {
					submit["operationKey"] = "claim"
					call("task_submit", submit, 409)
					submit["operationKey"] = "submit"
					call("task_submit", submit, 200)
				} else {
					if mode == "expired" {
						exec("update agent_attempts set lease_until=now()-interval '1 second' where task_id=$1", task)
					} else {
						exec("update credentials set revoked_at=now() where user_id=$1", user)
						call("task_submit", submit, 403)
						exec("update agent_instances set revoked_at=now() where id=$1", inst)
					}
					call("task_heartbeat", beat, 403)
					if err = s.Sweep(ctx); err != nil {
						t.Fatal(err)
					}
					want = "reconciling"
				}
				call("task_submit", submit, 403)
				var ok bool
				err = db.QueryRow(ctx, `select count(*)=2 and bool_and(a.trial and a.state=$2 and u.quality='unknown' and u.amount is null
 and (a.output is null)=($2!='completed') and x.deleted_at is not null and x.status='closed')
 and not exists(select from workflow_runs) and not exists(select from tickets where deleted_at is null)
 from agent_usage u join agent_attempts a on u.attempt_id=a.id join agent_tasks t on t.id=a.task_id
 join ticket_versions v on v.id=t.input_version_id join tickets x on x.id=v.ticket_id where t.id=$1`, task, want).Scan(&ok)
				if err != nil || !ok {
					t.Fatal("trial isolation", err)
				}
			}
		})
	}
}

func TestSampleEvidence(t *testing.T) {
	for _, role := range []string{"rd", "qa", "reviewer"} {
		fields := Object{"role": role, "task_ref": "task", "attempt_ref": "attempt", "input_revision": "1", "instruction_revision": "1", "policy_revision": "1", "schema_version": "1.0"}
		input, _ := json.Marshal(fields)
		fields["summary"] = "sample"
		fields["evidence_refs"] = []string{}
		switch role {
		case "rd":
			factors := Object{}
			for _, name := range []string{"cause_or_requirement", "implementation", "impact", "scope_and_checks", "verification"} {
				factors[name] = Object{"score": 1, "reason": "sample", "evidence_refs": []string{}}
			}
			fields["assessment"] = factors
			fields["stage"] = "analysis"
			fields["risk_level"] = "R0"
			fields["repositories"] = []string{"synthetic-counter"}
			fields["verification_plan"] = []string{}
			fields["proposed_changes"] = []string{}
		case "qa":
			fields["outcome"] = "plan"
			fields["coverage"] = []string{}
			fields["gaps"] = []string{}
		case "reviewer":
			fields["verdict"] = "blocked"
			fields["findings"] = []string{}
			fields["diff_refs"] = []string{"synthetic-diff"}
		}
		raw, _ := json.Marshal(fields)
		if !sampleResult(input, raw) {
			t.Fatal(role)
		}
		fields[map[string]string{"rd": "repositories", "qa": "run_refs", "reviewer": "diff_refs"}[role]] = []string{"unapproved"}
		raw, _ = json.Marshal(fields)
		if sampleResult(input, raw) {
			t.Fatal("unverified", role)
		}
	}
}

package mcp

import (
	"bytes"
	"collie/internal/agent/authority"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"

	"collie/internal/agent"
	"context"

	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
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

func exercise(t *testing.T, protocol, mode string) {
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
	parallel := "1"
	if mode == "capacity" {
		parallel = "2"
	}
	seed("policies", "version,max_risk,max_parallel,enabled,token_budget", policy+"|1,1,"+parallel+",true,10")
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'pm',1,'test','{}','{read}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'"+protocol+"','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", provider+"|'"+grant+"','external',true,'"+protocol+"','{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','pm','test',1,'test','{text,read}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',0,'"+def+"',true")
	run := id()
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", run+"|'"+ticket+"','"+version+"','"+policy+"',1,'test','running'")
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'"+run+"','triage','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	seedSQL := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	member, wm, repo := id(), id(), id()
	seedSQL("insert into users(id,kind,display_name,platform_admin) values($1,'service','test',false)", scope.UserID)
	seedSQL("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", member, org, scope.UserID)
	seed("workspace_members", "member_id,state", wm+"|'"+member+"','active'")
	seed("member_roles", "member_id,role", id()+"|'"+wm+"','admin'")
	seed("repositories", "name,mode,locator,base_branch,purpose,stack", repo+"|'test','local','/synthetic','main','test','{}'")
	seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", id()+"|'"+repo+"',1,'read','**','allow',0,'{}'")
	instance := id()
	seed("agent_instances", "definition_id,name", instance+"|'"+def+"','test'")
	seed("pairing_codes", "instance_id,digest,created_at,expires_at", id()+"|'"+instance+"','"+digest([]byte("expired"))+"',now()-interval '20 minutes',now()-interval '11 minutes'")
	seedSQL("set role collie_app")
	var verified authority.Receipt
	auth, err := NewAuthority(func(ctx context.Context, tx pgx.Tx, s platform.Scope, t agent.Task, e agent.Event) (authority.Decision, error) {
		return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Revision: "test", Recovery: true, Revoke: true, Tool: true, Repositories: map[string][]string{repo: {"read"}}}, nil
	}, func(context.Context, pgx.Tx, agent.Task, string) (authority.Receipt, error) { return verified, nil })
	if err != nil {
		t.Fatal(err)
	}
	store := agent.Store{DB: db, Auth: auth}
	var runs atomic.Int32
	server := Server{Store: store, Scope: scope, Run: func(_ context.Context, task agent.Task, e agent.Event, _ json.RawMessage) ([]string, error) {
		runs.Add(1)
		if mode == "cancel_tool" {
			_, err := store.Apply(ctx, scope, task.Task, agent.Event{Action: "cancel", Attempt: e.Attempt, Instance: e.Instance, Lease: e.Lease, OperationKey: "cancel"})
			if err != nil {
				return nil, err
			}
		}
		return []string{"test"}, nil
	}}
	finished := make(chan bool, 1)
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		server.ServeHTTP(w, r)
		if mode == "process" && r.URL.Path == "/bridge" && r.Header.Get("Accept") != "" && len(r.Header.Get("Authorization")) > 60 {
			state, err := server.Store.Recover(ctx, scope, task)
			if err == nil && state.State == "completed" {
				select {
				case finished <- true:
				default:
				}
			}
		}
	}))
	defer h.Close()
	path := protocol
	token := ""
	call := func(name string, args Object, status int) Object {
		t.Helper()
		b, _ := json.Marshal(Object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": Object{"name": name, "arguments": args}})
		req, _ := http.NewRequest("POST", h.URL+"/"+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := h.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("%s got %d want %d", name, res.StatusCode, status)
		}
		var body struct {
			Result struct{ StructuredContent Object }
		}
		if err = json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Result.StructuredContent
	}
	code, err := server.Issue(ctx, instance)
	if err != nil {
		t.Fatal(err)
	}
	lastSeen := func() time.Time {
		t.Helper()
		var seen *time.Time
		if err := server.scoped(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "select last_seen_at from agent_instances where id=$1", instance).Scan(&seen)
		}); err != nil {
			t.Fatal(err)
		}
		if seen == nil {
			return time.Time{}
		}
		return *seen
	}
	token = code
	call("task_heartbeat", Object{"attemptId": attempt, "leaseToken": 1}, 403)
	if !lastSeen().IsZero() {
		t.Fatal("unpaired heartbeat recorded")
	}
	call("task_pair", Object{"code": "expired"}, 403)
	path = map[string]string{"mcp": "bridge", "bridge": "mcp"}[protocol]
	call("task_pair", Object{"code": code}, 403)
	path = protocol
	dir := t.TempDir()
	if mode == "process" {
		build := exec.Command("go", "build", "-o", dir+"/bridge", ".")
		build.Dir = "../../../../../runtimes/agent-bridge"
		build.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		if b, err := build.CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		pair := exec.Command(dir+"/bridge", "-pair", "-endpoint", h.URL+"/bridge", "-credential", dir+"/token")
		pair.Stdin = strings.NewReader(code)
		if err = pair.Run(); err != nil {
			t.Fatal("pair", err)
		}
	} else {
		token = call("task_pair", Object{"code": code}, 200)["credential"].(string)
	}
	call("task_pair", Object{"code": code}, 403)
	r := agent.Request{WriterEpoch: 1, WorkLease: 1, Task: task, Work: work, Version: version, Policy: policy, Key: "key", Authorization: "digest", Phase: "triage", Required: []string{"text", "read"}, Deadline: time.Now().Add(5 * time.Minute), MaxTokens: 10, Currency: "USD"}
	r.Input = []byte(fmt.Sprintf(`{"schema_version":"1.0","role":"pm","ticket_ref":"%s","input_revision":"42","summary":"test","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"}`, ticket, task, attempt))
	route := agent.Route{Source: "external", Protocol: protocol, Instance: instance, Definition: def}
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		var err error
		r.Authorization, err = auth.Plan(ctx, tx, scope, r, route, 1)
		return err
	})
	if err != nil {
		t.Fatal("plan", err)
	}
	if mode == "capacity" {
		// A trial awaiting reconciliation consumes only the instance's last
		// slot. The workspace policy still has capacity for one more job.
		trial, trialAttempt := id(), id()
		trialWork, trialTicket, trialVersion := id(), id(), id()
		err = server.scoped(ctx, func(tx pgx.Tx) error {
			b := &pgx.Batch{}
			b.Queue(`insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision,closed_at,deleted_at)
 values($1,$2,$3,$4,'agent-trial','sample','sample','synthetic','closed','completed','cancelled',1,now(),now())`, trialTicket, org, ws, binding)
			b.Queue(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot)
 values($1,$2,$3,$4,1,'1','sample','sample','sample','{}','{}')`, trialVersion, org, ws, trialTicket)
			b.Queue(`insert into work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch)
 values($1,$2,$3,'agent_trial','trial','reconciling',0,now(),1,1,1)`, trialWork, org, ws)
			b.Queue(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 values($1,$2,$3,$4,'pm',$5,$6,'trial','sample','{}','reconciling',now()+interval '1 minute')`, trial, org, ws, trialWork, trialVersion, policy)
			b.Queue(`insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,trial,dispatch_snapshot,lease_token,state,started_at)
 values($1,$2,$3,$4,1,$5,true,$6,1,'reconciling',now())`, trialAttempt, org, ws, trial, def, Object{"route": Object{"Instance": instance, "Protocol": protocol}})
			return tx.SendBatch(ctx, b).Close()
		})
		if err != nil {
			t.Fatal(err)
		}
		choose := func() error {
			return server.scoped(ctx, func(tx pgx.Tx) error {
				selected, err := agent.AvailableInstance(ctx, tx, scope, def, instance)
				if err == nil && selected != instance {
					return agent.ErrInvalid
				}
				return err
			})
		}
		other, err := pgx.ConnectConfig(ctx, db.Config().Copy())
		if err != nil {
			t.Fatal("lock test connection")
		}
		defer other.Close(ctx)
		lock, err := other.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = lock.Exec(ctx, "select pg_advisory_xact_lock(hashtextextended($1,0))", ws); err != nil {
			t.Fatal(err)
		}
		if err := choose(); !errors.Is(err, agent.ErrConflict) {
			t.Fatal("workspace lock", err)
		}
		if err = lock.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if err := choose(); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("selection ignored trial", err)
		}
		if _, err := server.Store.Dispatch(ctx, scope, r, route, ""); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("admission ignored trial", err)
		}
		err = server.scoped(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "update agent_attempts set state='cancelled',ended_at=now() where id=$1", trialAttempt)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := choose(); err != nil {
			t.Fatal("slot not released", err)
		}
	}
	a, err := server.Store.Dispatch(ctx, scope, r, route, "")
	if err != nil {
		t.Fatal("dispatch", err)
	}
	if mode == "capacity" {
		// A valid paired credential cannot see or claim a formal dispatch
		// on the management trial listener.
		only := TrialsOnly(server)
		for _, name := range []string{"task_list", "task_claim"} {
			args := Object{"cursor": ""}
			if name == "task_claim" {
				args = Object{"taskId": task, "operationKey": "formal"}
			}
			b, _ := json.Marshal(Object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": Object{"name": name, "arguments": args}})
			req := httptest.NewRequest("POST", "/bridge", bytes.NewReader(b))
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			only.ServeHTTP(w, req)
			if name == "task_list" && (w.Code != 200 || !strings.Contains(w.Body.String(), `"taskIds":[]`)) || name == "task_claim" && w.Code != 403 {
				t.Fatal("formal scope", name, w.Code)
			}
		}
		call("task_claim", Object{"taskId": task, "operationKey": "formal"}, 200)
		return
	}
	if mode == "process" {
		out := Object{}
		json.Unmarshal(r.Input, &out)
		delete(out, "ticket_ref")
		out["classification"] = "bug"
		out["questions"] = []string{}
		out["next_action"] = "handoff"
		b, _ := json.Marshal(out)
		if err := os.WriteFile(dir+"/runner", []byte("#!/bin/sh\ncat >/dev/null\necho '"+string(b)+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		child := exec.Command(dir+"/bridge", "-endpoint", h.URL+"/bridge", "-credential", dir+"/token", "-runner", dir+"/runner")
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { child.Process.Signal(os.Interrupt); child.Wait() }()
		select {
		case <-finished:
			return
		case <-time.After(8 * time.Second):
			t.Fatal("no submission")
		}
	}
	list := Object{"cursor": ""}
	if len(call("task_list", list, 200)["taskIds"].([]any)) != 1 {
		t.Fatal("missing")
	}
	claim := Object{"taskId": task, "operationKey": "claim"}
	got := call("task_claim", claim, 200)
	if got["attemptId"] != attempt || len(got) != 7 {
		t.Fatal("projection")
	}
	call("task_claim", claim, 409)
	if len(call("task_list", list, 200)["taskIds"].([]any)) != 0 {
		t.Fatal("redelivery")
	}
	beat := Object{"attemptId": attempt, "leaseToken": a.Lease}
	beat["leaseToken"] = a.Lease + 1
	call("task_heartbeat", beat, 409)
	if !lastSeen().IsZero() {
		t.Fatal("heartbeat recorded before valid lease")
	}
	beat["leaseToken"] = a.Lease
	if call("task_heartbeat", beat, 200)["decision"] != "continue" {
		t.Fatal("unexpected stop")
	}
	first := lastSeen()
	if first.IsZero() || call("task_heartbeat", beat, 200)["decision"] != "continue" {
		t.Fatal("missing heartbeat or renewal")
	}
	seen := lastSeen()
	if !seen.After(first) {
		t.Fatal("heartbeat did not refresh last_seen_at")
	}
	tool := Object{"attemptId": attempt, "leaseToken": a.Lease, "operationKey": "tool", "tool": "read", "arguments": Object{"repository": id()}}
	call("task_tool_call", tool, 403)
	tool["arguments"] = Object{"repository": repo}
	if mode == "cancel_tool" {
		call("task_tool_call", tool, 403)
		state, err := store.Recover(ctx, scope, task)
		if err != nil || state.State != "cancelling" || runs.Load() != 1 {
			t.Fatal(state.State, err)
		}
		return
	}
	call("task_tool_call", tool, 200)
	call("task_tool_call", tool, 200)
	tool["arguments"] = Object{"repository": repo, "path": "different"}
	call("task_tool_call", tool, 409)
	if runs.Load() != 1 {
		t.Fatal("tool replay")
	}
	out := got["input"].(map[string]any)
	delete(out, "ticket_ref")
	out["classification"] = "bug"
	out["questions"] = []string{}
	out["next_action"] = "handoff"
	submit := Object{"attemptId": attempt, "leaseToken": a.Lease, "operationKey": "submit", "result": out}
	want := "completed"
	switch mode {
	case "revoke", "mismatch":
		if err := server.Store.RevokeInstance(ctx, scope, instance); err != nil {
			t.Fatal(err)
		}
		call("task_heartbeat", beat, 403)
		if !lastSeen().Equal(seen) {
			t.Fatal("revoked heartbeat recorded")
		}
		call("task_list", list, 403)
		call("task_submit", submit, 403)
		want = "cancelling"
	case "expired", "lost":
		err = server.scoped(ctx, func(tx pgx.Tx) error {
			until := time.Now().UTC().Add(-time.Second).Truncate(time.Microsecond)
			if _, err := tx.Exec(ctx, "update agent_attempts set lease_until=$1 where id=$2", until, attempt); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "update operation_receipts set result=jsonb_set(result,'{Until}',to_jsonb($1::text)) where id=$2", until.Format(time.RFC3339Nano), a.ReceiptID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if mode == "expired" {
			if call("task_heartbeat", beat, 200)["decision"] != "stop" || !lastSeen().Equal(seen) {
				t.Fatal("expired heartbeat renewed")
			}
		}
		if mode == "lost" {
			if err = server.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
		}
		call("task_submit", submit, 409)
		want = "reconciling"
	default:
		call("task_submit", submit, 200)
		call("task_submit", submit, 403)
	}
	state, err := server.Store.Recover(ctx, scope, task)
	if err != nil || state.State != want {
		t.Fatal(state.State, want, err)
	}
	if protocol == "mcp" {
		return
	}
	if mode == "revoke" || mode == "lost" || mode == "mismatch" {
		action, status, key := "found_failed", "failed", attempt
		if mode != "lost" {
			action, status, key = "cancelled", "cancelled", "cancel"
		}
		checkCleanup := func(state, proof string) {
			t.Helper()
			if err := server.scoped(ctx, func(tx pgx.Tx) error {
				var n int
				return tx.QueryRow(ctx, `select 1 from operation_receipts where action='external.cleanup'
				 and actor_ref=$1 and state=$2 and coalesce(external_ref,'')=$3
				 and (state!='recorded' or checked_at is not null)`, "cleanup:"+attempt, state, proof).Scan(&n)
			}); err != nil {
				t.Fatal(state, err)
			}
		}
		{
			report, _ := json.Marshal(Object{"attemptId": attempt, "leaseToken": a.Lease, "stopRef": strings.Repeat("a", 32), "releaseRef": strings.Repeat("b", 32), "exitCode": -1})
			req, _ := http.NewRequest("POST", h.URL+"/bridge/report", bytes.NewReader(report))
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := h.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				t.Fatal(resp.StatusCode)
			}
			checkCleanup("reconciling", "")
		}
		e := agent.Event{Action: action, Attempt: attempt, Lease: a.Lease, Instance: instance, OperationKey: key, External: attempt, Context: instance, Proof: "proof", Stop: strings.Repeat("a", 32), Release: strings.Repeat("b", 32)}
		if mode == "mismatch" {
			e.Release = strings.Repeat("c", 32)
		}
		lookup := func(_ context.Context, h agent.Handle) (agent.Event, error) {
			if h.Attempt != attempt {
				t.Fatal("wrong handle")
			}
			return e, nil
		}
		if _, err = server.Reconcile(ctx, task, lookup); err == nil {
			t.Fatal("unverified cleanup")
		}
		verified = authority.Receipt{Source: "external", Protocol: protocol, Provider: provider, Attempt: attempt, OperationKey: key, External: attempt, Context: instance, Proof: e.Proof, Stop: e.Stop, Release: e.Release, Status: status}
		verified.OperationKey = "wrong"
		if _, err = server.Reconcile(ctx, task, lookup); err == nil {
			t.Fatal("wrong operation")
		}
		checkCleanup("reconciling", "")
		verified.OperationKey = key
		resolved, err := server.Reconcile(ctx, task, lookup)
		if err != nil || resolved.State != status {
			t.Fatal("reconcile", err, resolved.State)
		}
		if mode == "mismatch" {
			checkCleanup("reconciling", "")
			return
		}
		checkCleanup("recorded", e.Proof)
		// Simulate a pre-fix worker that committed only the dispatch receipt.
		if err := server.scoped(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `update operation_receipts set state='reconciling', external_ref=null
				where action='external.cleanup' and actor_ref=$1`, "cleanup:"+attempt)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := server.Reconcile(ctx, task, nil); err != nil {
			t.Fatal(err)
		}
		checkCleanup("recorded", e.Proof)
	}
}
func TestTrialCapacity(t *testing.T) { exercise(t, "bridge", "capacity") }

func TestPostgres(t *testing.T) {
	for _, mode := range []string{"process", "complete", "revoke", "mismatch", "expired", "lost"} {
		protocol := "bridge"
		if mode == "complete" {
			protocol = "mcp"
		}
		t.Run(mode, func(t *testing.T) { exercise(t, protocol, mode) })
	}
	t.Run("bridge_complete", func(t *testing.T) { exercise(t, "bridge", "complete") })
	for _, mode := range []string{"revoke", "expired", "lost", "cancel_tool"} {
		t.Run("mcp_"+mode, func(t *testing.T) { exercise(t, "mcp", mode) })
	}
}

package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	rt "agent-runtime"
	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type synthetic struct{ Journal }

func (synthetic) Authorize(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (agent.Grant, error) {
	return agent.Grant{Repositories: map[string][]string{"repo": {"read"}}, Recovery: true, Fallback: true, Revoke: true, Workspace: true, Source: true, Egress: true, Digest: "digest", Capabilities: []string{"text", "read"}, References: []string{"q", "s"}}, nil
}
func (a synthetic) Verify(_ context.Context, _ pgx.Tx, t agent.Task, e agent.Event) error {
	_, err := a.Journal.Verify(t, e)
	return err
}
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

func TestHosted(t *testing.T) {
	for _, mode := range []string{"chat_completions", "responses", "deny", "lost", "cancel", "execute", "pending", "before", "interrupt", "budget", "knowledge", "badresult"} {
		t.Run(mode, func(t *testing.T) { hosted(t, mode) })
	}
}

// Both managed protocols are valid, but only the registered one may dispatch.
func TestHostedProtocolMismatch(t *testing.T) {
	db, scope, r, route := hostedSeed(t, "responses")
	route.Protocol = "chat_completions"
	s := agent.Store{DB: db, Auth: synthetic{Journal(t.TempDir())}}
	if _, err := s.Dispatch(t.Context(), scope, r, route, ""); !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, agent.ErrDenied) {
		t.Fatal("mismatched provider protocol", err)
	}
}

func hostedSeed(t *testing.T, protocol string) (*pgx.Conn, platform.Scope, agent.Request, agent.Route) {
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
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'pm',1,'test','{guide}','{read}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	if _, err = db.Exec(ctx, `insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,endpoint_mode,config)
 values($1,$2,$3,$4,'managed',true,$5,'{}')`, provider, org, ws, grant, protocol); err != nil {
		t.Fatal(err)
	}
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','pm','test',1,'test','{text,read}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',0,'"+def+"',true")
	run, member, wm := id(), id(), id()
	if _, err = db.Exec(ctx, "insert into users(id,kind,display_name,platform_admin) values($1,'service','test',false)", scope.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, "insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", member, org, scope.UserID); err != nil {
		t.Fatal(err)
	}
	seed("workspace_members", "member_id,state", wm+"|'"+member+"','active'")
	seed("member_roles", "member_id,role", id()+"|'"+wm+"','developer'")
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", run+"|'"+ticket+"','"+version+"','"+policy+"',1,'test','running'")
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'"+run+"','triage','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	if _, err = db.Exec(ctx, "set role collie_app"); err != nil {
		t.Fatal(err)
	}
	r := agent.Request{WriterEpoch: 1, WorkLease: 1, Task: task, Work: work, Version: version, Policy: policy, Key: "key", Authorization: "digest", Phase: "triage", Required: []string{"text", "read"}, Deadline: time.Now().Add(time.Minute), MaxTokens: 10, MaxCost: 12, Currency: "USD"}
	r.Input = []byte(fmt.Sprintf(`{"schema_version":"1.0","role":"pm","ticket_ref":"%s","input_revision":"42","summary":"test","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"}`, ticket, task, attempt))
	route := agent.Route{Source: "managed", Protocol: protocol, Definition: def}
	return db, scope, r, route
}
func hosted(t *testing.T, mode string) {
	protocol := "responses"
	chat := mode == "chat_completions"
	if chat {
		protocol = mode
	}
	db, scope, r, route := hostedSeed(t, protocol)
	ctx := context.Background()
	task, work := r.Task, r.Work
	j := Journal(t.TempDir())
	s := agent.Store{DB: db, Auth: synthetic{j}}
	if mode == "budget" {
		r.MaxCost = 6
	}
	a, err := s.Dispatch(ctx, scope, r, route, "")
	if err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		n := count.Add(1)
		raw, _ := io.ReadAll(req.Body)
		body := string(raw)
		if !strings.Contains(body, "pinned") || !strings.Contains(body, "scoped") || strings.Contains(body, work) || strings.Contains(body, "synthetic-key") || req.Header.Get("Authorization") != "Bearer synthetic-key" || n == 1 && req.Header.Get("Idempotency-Key") != a.Attempt {
			t.Error("projection")
		}
		if mode == "interrupt" {
			close(started)
			<-req.Context().Done()
			return
		}
		if mode == "lost" {
			w.WriteHeader(503)
			return
		}
		repo := "repo"
		if mode == "deny" {
			repo = "other"
		}
		args := fmt.Sprintf(`{"repository":%q}`, repo)
		out := map[string]any{}
		json.Unmarshal(r.Input, &out)
		delete(out, "ticket_ref")
		out["classification"] = "bug"
		if mode == "badresult" {
			out["input_revision"] = "41"
		}
		out["questions"] = []string{}
		out["next_action"] = "handoff"
		result, _ := json.MarshalIndent(out, "", " ")
		if n == 2 && !strings.Contains(body, "evidence-s") {
			t.Error("missing tool evidence")
		}
		if chat {
			if req.URL.Path != "/v1/chat/completions" || !strings.Contains(body, `"messages"`) || !strings.Contains(body, `"max_completion_tokens":2`) {
				t.Error("chat request")
			}
			msg := fmt.Sprintf(`"finish_reason":"stop","message":{"role":"assistant","content":%q}`, result)
			if n == 1 {
				msg = fmt.Sprintf(`"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"c","type":"function","function":{"name":"read","arguments":%q}}]}`, args)
			}
			fmt.Fprintf(w, `{"choices":[{%s}],"usage":{"prompt_tokens":2,"completion_tokens":2,"total_tokens":4}}`, msg)
		} else {
			if req.URL.Path != "/v1/responses" || !strings.Contains(body, `"instructions"`) || !strings.Contains(body, `"max_output_tokens":2`) {
				t.Error("responses request")
			}
			item := fmt.Sprintf(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}`, result)
			if n == 1 {
				item = fmt.Sprintf(`{"type":"function_call","name":"read","call_id":"c","arguments":%q}`, args)
			}
			fmt.Fprintf(w, `{"status":"completed","output":[%s],"usage":{"input_tokens":2,"output_tokens":2,"total_tokens":4}}`, item)
		}
	}))
	defer server.Close()
	f := &fixture{url: server.URL, denyKnowledge: mode == "knowledge", pending: mode == "pending"}
	x, err := New(s, scope, a, f, f, j)
	if err != nil {
		t.Fatal(err)
	}
	if mode == "knowledge" {
		got, err := x.Execute(ctx)
		if err == nil || got.State != "failed" || count.Load() != 0 || f.runs != 0 {
			t.Fatal(got.State, err)
		}
		return
	}
	if mode == "before" {
		e, err := x.Cancel(ctx, a.Handle())
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Apply(ctx, scope, task, e)
		if err != nil || got.State != "cancelled" || count.Load() != 0 {
			t.Fatal(got.State, err)
		}
		return
	}
	if mode == "interrupt" {
		ctx, stop := context.WithTimeout(ctx, 5*time.Second)
		defer stop()
		result := make(chan agent.Event, 1)
		go func() { e, _ := x.Send(ctx, a.Assignment()); result <- e }()
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if _, err = x.Cancel(ctx, a.Handle()); err != rt.ErrUnknown {
			t.Fatal(err)
		}
		if e := <-result; e.Action != "unknown" {
			t.Fatal(e.Action)
		}
		got, err := s.Recover(ctx, scope, task)
		if err != nil || got.State != "cancelling" || count.Load() != 1 {
			t.Fatal(got.State, err)
		}
		return
	}
	if mode == "budget" {
		got, err := x.Execute(ctx)
		if err == nil || got.State != "failed" || got.Cost != 6 || f.runs != 0 || count.Load() != 1 {
			t.Fatal(got.State, err)
		}
		return
	}
	if mode == "badresult" {
		if _, err = x.Execute(ctx); err == nil {
			t.Fatal("stale result")
		}
		got, err := s.Recover(ctx, scope, task)
		if err != nil || got.State == "completed" {
			t.Fatal(got.State, err)
		}
		return
	}
	if mode == "execute" {
		got, err := x.Execute(ctx)
		if err != nil || got.State != "completed" {
			t.Fatal(got.State, err)
		}
		if _, err = x.Send(ctx, a.Assignment()); err != agent.ErrConflict {
			t.Fatal(err)
		}
		return
	}
	e, err := x.Send(ctx, a.Assignment())
	if mode == "pending" {
		if e.Action != "unknown" || f.runs != 1 {
			t.Fatal(e.Action, err)
		}
		if err = x.RecoverTool(ctx, f.permit); err != nil || f.runs != 1 {
			t.Fatal(err)
		}
		return
	}
	if mode == "lost" || mode == "deny" {
		if err == nil || f.runs != 0 || count.Load() != 1 {
			t.Fatal(e.Action, err)
		}
		got, err := s.Apply(ctx, scope, task, e)
		if err != nil || mode == "lost" && got.State != "reconciling" || mode == "deny" && got.State != "failed" {
			t.Fatal(got.State, err)
		}
		return
	}
	if err != nil || e.Action != "completed" || e.Tokens != 8 || e.Cost != 12 || f.runs != 1 {
		t.Fatal(e.Action, e.Tokens, e.Cost, f.runs, err)
	}
	// Simulate a worker disappearing before terminal Apply.
	action := "unknown"
	want := "completed"
	if mode == "cancel" {
		action = "cancel"
		want = "cancelled"
	}
	snap, err := s.Apply(ctx, scope, task, agent.Event{Action: action, Attempt: a.Attempt, Lease: a.Lease})
	if err != nil {
		t.Fatal(err)
	}
	// A clean process reads the same durable attempt with no loader or key.
	data, _ := json.Marshal(snap)
	child := exec.Command(os.Args[0], "-test.run=^TestReadAfterRestart$")
	child.Env = []string{"SYNTHETIC_JOURNAL=" + string(j)}
	child.Stdin = strings.NewReader(string(data))
	if b, err := child.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	restart, err := New(s, scope, snap, nil, nil, j)
	if err != nil {
		t.Fatal(err)
	}
	got, err := restart.Reconcile(ctx)
	if err != nil || got.State != want || count.Load() != 2 || mode == "cancel" && (got.Stop == "" || got.Release == "" || len(got.Result) > 0 && string(got.Result) != "null") {
		t.Fatal(got.State, err)
	}
}

type fixture struct {
	url           string
	runs          int
	denyKnowledge bool
	pending       bool
	permit        agent.Event
}

func (f *fixture) Resolve(_ context.Context, _ platform.Scope, r agent.Route) (rt.Config, string, error) {
	return rt.Config{BaseURL: f.url + "/v1", Model: r.Target, Protocol: r.Protocol, Currency: "USD", InputPrice: 1, OutputPrice: 2, MaxOutput: 2, MaxTurns: 3, Capabilities: []string{"text", "read"}, Key: func(context.Context) (string, error) { return "synthetic-key", nil }, Bound: func(string, []byte) (int64, error) { return 2, nil }}, "pinned", nil
}
func (f *fixture) Knowledge(_ context.Context, _ platform.Scope, k string) (string, error) {
	if f.denyKnowledge || k != "guide" {
		return "", agent.ErrDenied
	}
	return "scoped", nil
}
func (f *fixture) Run(_ context.Context, _ platform.Scope, e agent.Event, _ string) ([]string, error) {
	f.runs++
	f.permit = e
	if f.pending {
		return nil, rt.ErrUnknown
	}
	return []string{"evidence-s"}, nil
}
func (f *fixture) Lookup(_ context.Context, _ platform.Scope, e agent.Event) ([]string, error) {
	if e.OperationKey != f.permit.OperationKey {
		return nil, agent.ErrInvalid
	}
	return []string{"evidence-s"}, nil
}

func TestReadAfterRestart(t *testing.T) {
	j := Journal(os.Getenv("SYNTHETIC_JOURNAL"))
	if j == "" {
		t.Skip("child only")
	}
	var a agent.Task
	if err := json.NewDecoder(os.Stdin).Decode(&a); err != nil {
		t.Fatal(err)
	}
	x := &Executor{task: a, journal: j}
	e, err := x.Lookup(t.Context(), a.Handle())
	if err != nil || e.Action != "found_completed" || e.Tokens != 8 {
		t.Fatal(e.Action, err)
	}
	e.Cost++
	if _, err = j.Verify(a, e); err == nil {
		t.Fatal("tampered receipt")
	}
}

func TestToolArguments(t *testing.T) {
	for _, raw := range []string{
		`{"repository":"other","repository":"repo"}`,
		`{"repository":"repo","payload":null}`,
		`{"repository":"repo","command":"unexpected"}`,
		`{"repository":"repo"} {}`,
	} {
		if _, err := toolArgs(rt.Call{Name: "read", Arguments: raw}); err != agent.ErrInvalid {
			t.Fatal(raw)
		}
	}
}

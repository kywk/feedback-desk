package analysisworker

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/openai"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/verificationagent/remote"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Real RLS, Plan, Dispatch, receipt verification and retry. No send is issued.
func TestWorkerFallbackPG(t *testing.T) {
	dsn := os.Getenv("R13_WORKER_TEST_URL")
	if dsn == "" {
		t.Skip("isolated synthetic V1 required")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close(ctx)
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, user, member, wm, ticket, version, policy, work, run := id(), id(), id(), id(), id(), id(), id(), id(), id(), id()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("insert into organizations(id,slug,name,state)values($1,$2,'sample','active')", org, id())
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)values($1,$2,'sample','sample','active','T',1,false)", ws, org)
	exec("insert into users(id,kind,display_name,platform_admin)values($1,'service','sample',false)", user)
	exec("insert into organization_members(id,organization_id,user_id,role,state)values($1,$2,$3,'member','active')", member, org, user)
	seed := func(table, cols, values string, args ...any) {
		t.Helper()
		exec("insert into "+table+"(organization_id,workspace_id,"+cols+")values($1,$2,"+values+")", append([]any{org, ws}, args...)...)
	}
	seed("workspace_members", "id,member_id,state", "$3,$4,'active'", wm, member)
	seed("member_roles", "id,member_id,role", "$3,$4,'developer'", id(), wm)
	c := fixture(t)
	c.AllowFallback = true
	c.Connection = id()
	c.Grant = id()
	c.ConnectionVersion = 1
	c.GrantVersion = 1
	alt := fixture(t)
	alt.Binding = c.Binding
	alt.AllowFallback = true
	alt.Protocol = "a2a_1.0"
	alt.Target = "bot"
	alt.PublicKey, _, _ = ed25519.GenerateKey(nil)
	observer, _, _ := ed25519.GenerateKey(nil)
	alt.Remote = remote.Approval{Source: "external", Connection: id(), Grant: id(), ConnectionVersion: 1, GrantVersion: 1, Card: c.SummarySHA256[0], Scope: "service", Address: "192.0.2.3", Service: "sample", AuthScheme: "bearer", EvidenceDir: alt.Journal, ObserverKey: observer}
	c.Alternatives = []config{alt}
	seed("source_bindings", "id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "$3,'builtin','builtin','manual','{}','{read}',now(),1", c.Binding)
	seed("tickets", "id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$3,$4,'builtin','sample','T-1','sample','open','triage','active',1", ticket, c.Binding)
	seed("ticket_versions", "id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$3,$4,1,'1','sample','sample','','{}','{}'", version, ticket)
	seed("policies", "id,version,max_risk,max_parallel,enabled,token_budget", "$3,1,1,1,true,10", policy)
	seed("workflow_runs", "id,ticket_id,version_id,policy_id,round,trigger_ref,state", "$3,$4,$5,$6,1,'sample','running'", run, ticket, version, policy)
	seed("agent_rule_sets", "role,phase,active_version", "'pm','triage',1")
	alt.Instruction = c.Instruction
	c.Alternatives[0] = alt
	seed("instructions", "id,role,version,body,knowledge_refs,allowed_tools,allowed_commands", "$3,'pm',1,'sample','{}','{}','{}'", c.Instruction)
	for index, d := range c.options() {
		secret := id()
		exec("insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'synthetic','1',$3)", secret, org, id())
		conn, grant, resource, kind, src := d.Connection, d.Grant, d.Target, "llm", "managed"
		var scheme *string
		params := map[string]string{}
		if index > 0 {
			conn, grant, resource, kind, src = d.Remote.Connection, d.Remote.Grant, d.Remote.Scope, "a2a", "external"
			scheme = &d.Remote.AuthScheme
			params["scope_ref"] = resource
			params["card_digest"] = d.Remote.Card
		}
		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id,auth_scheme)values($1,$2,$3,$3,$4,$3,true,'healthy',$5,$6)", conn, org, kind, d.Endpoint, secret, scheme)
		seed("connection_grants", "id,connection_id,resource_ref,actions", "$3,$4,$5,'{invoke,read,cancel,discover}'", grant, conn, resource)
		seed("ai_providers", "id,grant_id,kind,enabled,endpoint_mode,config", "$3,$4,$5,true,$6,'{}'", d.Provider, grant, src, d.Protocol)
		seed("agent_definitions", "id,provider_id,role,name,version,target,capabilities,params,instruction_id", "$3,$4,'pm',$5,1,$6,'{text}',$7,$8", d.Definition, d.Provider, kind, d.Target, params, d.Instruction)
		seed("agent_rules", "id,role,phase,priority,definition_id,enabled,conditions,budget,fallback", `$3,'pm','triage',$4,$5,true,'{"capabilities":["text"]}','{"currency":"USD","tokenLimit":10,"costLimit":100}',$6`, id(), index, d.Definition, index == 0)
		if index > 0 {
			seed("ai_catalogs", "id,provider_id,provider_version,connection_version,grant_version,scope_ref,targets,state,last_success_at", "$3,$4,1,1,1,$5,$6,'ready',now()", id(), d.Provider, resource, []map[string]any{{"alias": d.Target, "cardDigest": d.Remote.Card, "roles": []string{"pm"}, "capabilities": []string{"text"}, "state": "available", "mode": "execution"}})
		}
	}
	path := filepath.Join(c.Journal, "config")
	data, _ := json.Marshal(c)
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("test configuration")
	}
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		_, err := conn.Exec(ctx, "set session authorization collie_app")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("test pool")
	}
	defer pool.Close()
	q := queue.Store{Scope: source.Scope{Org: org, Workspace: ws, User: user, Pool: pool}, TTL: time.Minute, Limit: 1, MaxAttempts: 2}
	w, err := New(ctx, q, nil, path)
	if err != nil {
		t.Fatal(err)
	}
	seed("work_items", "id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", "$3,$4,'triage','sample','leased',1,now(),1,$5,now()+interval '5 minutes',1,1", work, run, w.owner)
	store, scope := w.engine.Agents, w.engine.Scope
	req := agent.Request{Task: id(), Work: work, Version: version, Policy: policy, Key: "sample", Phase: "triage", WorkLease: 1, WriterEpoch: 1, Required: []string{"text"}, Currency: "USD", MaxTokens: 10, MaxCost: 100, AllowFallback: true, Deadline: time.Now().UTC().Truncate(time.Microsecond).Add(time.Minute)}
	dispatch := func(d config, src, retry string, n int64) (agent.Task, error) {
		req.Input = []byte(fmt.Sprintf(`{"schema_version":"1.0","role":"pm","ticket_ref":"%s","input_revision":"1","summary":"sample","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"}`, ticket, req.Task, id()))
		route := agent.Route{Definition: d.Definition, Protocol: d.Protocol, Source: src}
		err := q.Within(ctx, func(tx pgx.Tx) error {
			var err error
			req.Authorization, err = store.Auth.(*authority.Authority).Plan(ctx, tx, scope, req, route, n)
			return err
		})
		if err != nil {
			return agent.Task{}, err
		}
		return store.Dispatch(ctx, scope, req, route, retry)
	}
	first, err := dispatch(c, "managed", "", 1)
	if err != nil {
		t.Fatal("primary", err)
	}
	if _, err = dispatch(alt, "external", first.Attempt, 2); !errors.Is(err, agent.ErrConflict) {
		t.Fatal("unconfirmed retry", err)
	}
	ev := agent.Event{Attempt: first.Attempt, Lease: first.Lease, Action: "failed", External: "synthetic", Context: first.Task, Stop: "stop", Release: "release", Cost: 2, Tokens: 3}
	raw, _ := json.Marshal(openai.Evidence{Provider: c.Provider, Version: 1, Protocol: c.Protocol, Model: c.Target, Event: ev})
	ev.Proof = fmt.Sprintf("%x", sha256.Sum256(raw))
	if err = os.WriteFile(filepath.Join(c.Journal, ev.Proof), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Apply(ctx, scope, first.Task, ev); err != nil {
		t.Fatal("failure", err)
	}
	second, err := dispatch(alt, "external", first.Attempt, 2)
	if err != nil {
		t.Fatal("fallback", err)
	}
	// The reason identifies the candidate in the ordered rule chain.
	if second.Route.Pin.Reason != "fallback_before_send" || second.Route.Definition != alt.Definition ||
		second.Route.Source != "external" || second.Number != 2 || second.Attempt == first.Attempt {
		t.Fatal("fallback route", second.Route.Pin.Reason, second.Route.Source, second.Number)
	}
	if second.BaseTokens != 3 || second.BaseCost != 2 || second.Assignment().RemainingTokens != 7 || second.Assignment().RemainingCost != 98 || second.Route.Claim() {
		t.Fatal("retry snapshot")
	}
	x := executor{Worker: w}
	current, err := x.task(ctx, second.Handle())
	if err != nil {
		t.Fatal("recover", err)
	}
	if _, err = x.bind(ctx, current, false); err != nil {
		t.Fatal("bind", err)
	}
	exec("update connection_grants set revoked_at=now() where id=$1", alt.Remote.Grant)
	if _, err = store.Apply(ctx, scope, second.Task, agent.Event{Action: "heartbeat", Attempt: second.Attempt, Lease: second.Lease}); err == nil {
		t.Fatal("revoked grant")
	}
}

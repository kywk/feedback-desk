package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/source"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func database(t *testing.T) *pgx.Conn {
	t.Helper()
	if os.Getenv("R7_POSTGRES") != "1" {
		t.Skip("R7_POSTGRES=1 starts disposable PostgreSQL")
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
		sql, err := os.ReadFile("../../db/migrations/V1__init.sql")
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

func TestPostgresEngine(t *testing.T) {
	for _, mode := range []string{"rotation", "loss", "oldCatalog", "stale", "preflight", "blocked", "retry", "manual", "a2a", "consultation", "delivered", "unknown", "takeover", "revoked", "observe", "technical_analysis", "rd", "outbox"} {
		t.Run(mode, func(t *testing.T) { testProcess(t, mode) })
	}
}
func testProcess(t *testing.T, mode string) {
	db := database(t)
	ctx := context.Background()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, ticket, version, policy, def := id(), id(), id(), id(), id(), id()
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
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", binding+"|'builtin','builtin','manual','{}','{read,comment}',now(),1")
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", ticket+"|'"+binding+"','builtin','a','a','a','open','intake','active',42")
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", version+"|'"+ticket+"',42,'source-9','digest','test','','{}','{}'")
	seed("policies", "version,max_risk,max_parallel,enabled,token_budget,cost_limit", policy+"|1,1,1,true,10,0.01")
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'pm',1,'test','{}','{read}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", provider+"|'"+grant+"','managed',true,'responses','{\"currency\":\"USD\"}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','pm','test',1,'test','{text,read}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',0,'"+def+"',true")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var selected string
	switch mode {
	case "rotation", "loss", "oldCatalog", "stale", "preflight", "blocked", "retry", "manual", "a2a", "consultation", "unknown":
		selected = installRules(t, db, mode, org, ws, ticket, version, provider, grant, connection, def, instruction)
	}
	member, wm := id(), id()
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','test',false)", scope.UserID)
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", member, org, scope.UserID)
	seed("workspace_members", "member_id,state", wm+"|'"+member+"','active'")
	seed("member_roles", "member_id,role", id()+"|'"+wm+"','developer'")
	cfg, err := pgxpool.ParseConfig(db.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error { _, err := c.Exec(ctx, "set role collie_app"); return err }
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	f := &fixture{mode: mode}
	repo := id()
	if mode == "rd" {
		guide, rd := id(), id()
		seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", guide+"|'rd',1,'test','{}','{read}','{}'")
		seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", rd+"|'"+provider+"','rd','rd',1,'test','{text,read}','{}','"+guide+"'")
		seed("role_routes", "role,priority,definition_id,enabled", id()+"|'rd',0,'"+rd+"',true")
		seed("repositories", "name,mode,locator,base_branch,purpose,stack", repo+"|'test','local','/synthetic','main','test','{}'")
		seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", id()+"|'"+repo+"',1,'read','**','allow',0,'{}'")
	}
	if mode == "observe" {
		exec("update policies set mode='observe'")
	}
	if mode == "rotation" || mode == "loss" {
		f.hook = func() error {
			if mode == "rotation" {
				exec("update secrets set key_version='2'")
			} else {
				exec("update connection_grants set revoked_at=now()")
			}
			return nil
		}
	}
	if mode == "takeover" {
		f.hook = func() error {
			return (source.Scope{Pool: pool, Org: org, Workspace: ws, User: scope.UserID.String()}).Within(ctx, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, "update tickets set control='manual_takeover' where id=$1", ticket); err != nil {
					return err
				}
				return queue.StopVersion(ctx, tx, version, "takeover")
			})
		}
	}
	auth, err := authority.New(func(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (authority.Decision, error) {
		var repos map[string][]string
		if mode == "rd" {
			repos = map[string][]string{repo: {"read"}}
		}
		revision := "1"
		if mode == "revoked" && f.lookups > 0 {
			revision = "2"
		}
		return authority.Decision{Caller: true, Fallback: true, Source: true, Credential: true, Egress: true, Revision: revision, Recovery: true, Repositories: repos}, nil
	}, func(_ context.Context, _ pgx.Tx, a agent.Task, _ string) (authority.Receipt, error) {
		if a.State == "cancelling" {
			return authority.Receipt{Source: a.Route.Source, Provider: provider, Protocol: a.Route.Protocol, OperationKey: "cancel/" + a.Attempt, Attempt: a.Attempt, External: "remote", Context: "ctx", Proof: "stop", Status: "cancelled", Reconciled: true, Stop: "stop", Release: "release"}, nil
		}
		if mode == "retry" && a.Number == 1 {
			return authority.Receipt{Source: "managed", Provider: provider, Protocol: "responses", OperationKey: a.Attempt, Attempt: a.Attempt, External: "remote", Context: "ctx", Proof: "failure", Status: "failed", Stop: "stop", Release: "release", Tokens: 2}, nil
		}
		return authority.Receipt{Tokens: a.Tokens, Source: a.Route.Source, Provider: a.Route.Provider, Protocol: a.Route.Protocol, OperationKey: a.Attempt, Attempt: a.Attempt, External: "remote", Context: "ctx", Proof: "proof", Status: "completed", Result: f.result}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := queue.Store{Scope: source.Scope{Pool: pool, Org: org, Workspace: ws, User: scope.UserID.String()}, Limit: 1, TTL: time.Minute, MaxAttempts: 3}
	writer := &fakeWriter{}
	if mode == "outbox" {
		conn, g := id(), id()
		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','synthetic','synthetic','external',true,'healthy')", conn, org)
		seed("connection_grants", "connection_id,resource_ref,actions", g+"|'"+conn+"','test','{read,comment}'")
		seed("external_accounts", "instance_key,external_user_id,member_id,verified_at", id()+"|'external','user','"+wm+"',now()")
		exec("update source_bindings set kind='airedale',sync_mode='webhook',grant_id=$1", g)
		exec("update tickets set instance_key='external'")
		q.Reader = writer
	}
	e := Engine{Queue: q, Scope: scope, Agents: agent.Store{DB: pool, Auth: auth}, Executor: f, Conversation: f}
	if err = q.Within(ctx, func(tx pgx.Tx) error { _, err := queue.ScheduleAnalysis(ctx, tx, version, "test"); return err }); err != nil {
		t.Fatal(err)
	}
	if mode == "outbox" {
		e.Writer = writer
	}
	stages := []string{"analyze", "triage"}
	if mode == "rd" {
		e.Decision = f
		e.SelectRepositories = func(context.Context, pgx.Tx, Run) ([]ID, error) { return []ID{repo}, nil }
		stages = append(stages, "analysis")
	}
	for _, stage := range stages {
		j, err := q.Claim(ctx, "worker")
		if err != nil || j.Stage != stage {
			t.Fatal(stage, j, err)
		}
		if stage == "triage" && (mode == "manual" || mode == "stale") {
			choose(t, db, mode, org, ws, ticket, version, provider, grant, connection, selected)
		}
		f.lease = j.Token
		err = e.Process(ctx, j)
		if stage == "triage" && (mode == "rotation" || mode == "loss" || mode == "takeover" || mode == "unknown" || mode == "revoked") {
			if mode == "rotation" {
				var fenced bool
				if err := db.QueryRow(ctx, `select c.row_version=4 and k.connection_version=3 and a.dispatch_snapshot#>>'{route,Pin,ConnectionVersion}'='3' from connections c cross join ai_catalogs k cross join agent_attempts a`).Scan(&fenced); err != nil || !fenced {
					t.Fatal("rotation fence", err)
				}
			}
			if err == nil {
				t.Fatal("accepted stale result")
			}
			if err = e.Reconcile(ctx); err != nil {
				t.Fatal(err)
			}
			var ok bool
			err = db.QueryRow(ctx, `select a.state='cancelled' and exists(select from agent_attempt_events where attempt_id=a.id and kind='cancelling' and summary->>'waitReason'<>'') and exists(select from agent_attempt_events where attempt_id=a.id and kind='cancelled' and summary @> '{"stopVerified":true,"releaseVerified":true}') and a.ended_at is not null and not exists(select from analyses) and not exists(select from ticket_comments) and (t.control='manual_takeover' or t.phase='handoff') from agent_attempts a cross join tickets t`).Scan(&ok)
			if err != nil || !ok || f.sent != 1 || f.cancelled != 1 {
				t.Fatal(err, ok, f.sent, f.cancelled)
			}
			return
		}
		if err != nil {
			t.Fatal(stage, err)
		}
	}
	if mode == "outbox" && f.delivered != 0 {
		t.Fatal("accepted counted")
	}
	if err = e.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if selected != "" {
		if mode == "oldCatalog" || mode == "stale" || mode == "blocked" || mode == "consultation" {
			if err = db.QueryRow(ctx, "select phase='handoff' and not exists(select from agent_attempts) from tickets").Scan(&ok); err != nil || !ok || f.sent != 0 {
				t.Fatal("unexpected dispatch", err, ok, f.sent)
			}
			return
		}
		sends := 1
		if mode == "retry" {
			sends = 2
		}
		err = db.QueryRow(ctx, `select definition_id=$1 and message_id=id::text and instance_id is null and dispatch_snapshot->>'tokenLimit'='8'
 and (select count(*) from agent_attempt_events where attempt_id=a.id and kind='completed')=1
 and (select count(*) from agent_usage where attempt_id=a.id and quality='unknown' and amount is null)=2
 from agent_attempts a where state='completed'`, selected).Scan(&ok)
		if err != nil || !ok || f.sent != sends || f.delivered != 1 {
			t.Fatal("route", err, ok, f.sent, f.delivered)
		}
		if mode == "retry" {
			if err = db.QueryRow(ctx, `select sum(amount)=2 from agent_usage where unit='tokens'`).Scan(&ok); err != nil || !ok {
				t.Fatal("usage", err, ok)
			}
		}
		return
	}
	if mode == "outbox" {
		if err = e.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		if f.delivered != 1 || writer.posts != 1 {
			t.Fatal(f.delivered, writer.posts)
		}
		return
	}
	if mode == "rd" {
		err = db.QueryRow(ctx, "select phase='handoff' and (select count(*) from work_items where state='completed')=3 from tickets").Scan(&ok)
		if err != nil || !ok || f.sent != 2 || !f.rd {
			t.Fatal(err, ok, f.sent, f.rd)
		}
		return
	}
	if mode == "observe" || mode == "technical_analysis" {
		err = db.QueryRow(ctx, `select t.phase='handoff' and not exists(select from ticket_comments) and exists(select from analyses) from tickets t`).Scan(&ok)
		if err != nil || !ok || f.sent != 1 || f.delivered != 0 {
			t.Fatal(err, ok)
		}
		return
	}
	err = db.QueryRow(ctx, `select t.current_revision=42 and t.phase='waiting_input' and f.state='waiting_input' and c.body='public' and r.state='recorded' and r.external_ref=c.comment_ref and (select count(*) from analyses)=1
 from tickets t join workflow_runs f on f.ticket_id=t.id join ticket_comments c on c.ticket_id=t.id join operation_receipts r on r.id::text=c.comment_ref`).Scan(&ok)
	if err != nil || !ok || f.sent != 1 || f.delivered != 1 || f.lookups != 1 {
		t.Fatal(err, ok, f.sent, f.delivered, f.lookups)
	}
}

type fixture struct {
	rd                       bool
	mode                     string
	hook                     func() error
	cancelled                int
	lease                    int64
	sent, delivered, lookups int
	result                   []byte
}

func (f *fixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	f.sent++
	if f.mode == "retry" && f.sent == 1 {
		return agent.Event{Action: "failed", Attempt: a.Attempt, Lease: f.lease, External: "remote", Context: "ctx", Proof: "failure", Stop: "stop", Release: "release", Tokens: 2}, nil
	}
	if f.mode == "retry" && a.RemainingTokens != 6 {
		return agent.Event{}, agent.ErrInvalid
	}
	if f.hook != nil {
		if err := f.hook(); err != nil {
			return agent.Event{}, err
		}
	}
	var in map[string]any
	if err := json.Unmarshal(a.Input, &in); err != nil {
		return agent.Event{}, err
	}
	if in["role"] == "rd" && in["stage"] == "analysis" && len(a.Tools) == 0 {
		delete(in, "ticket_ref")
		factors := map[string]Factor{}
		for _, key := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
			factors[key] = Factor{Reason: "test", EvidenceRefs: List{}}
		}
		in["risk_level"], in["assessment"], in["verification_plan"], in["proposed_changes"] = "R0", factors, List{}, List{}
		f.result, _ = json.Marshal(in)
		return agent.Event{Action: "completed", Attempt: a.Attempt, External: "remote", Context: "ctx", Lease: f.lease, Proof: "proof", Result: f.result}, nil
	}
	if in["input_revision"] != "42" || in["role"] != "pm" || a.RemainingCost != 1000000 {
		return agent.Event{}, agent.ErrInvalid
	}
	delete(in, "ticket_ref")
	in["classification"] = "needs_information"
	in["next_action"] = "ask"
	in["questions"] = []string{"internal"}
	f.result, _ = json.Marshal(in)
	return agent.Event{}, context.DeadlineExceeded
}
func (f *fixture) Lookup(_ context.Context, h agent.Handle) (agent.Event, error) {
	f.lookups++
	if f.mode == "unknown" {
		return agent.Event{Action: "unknown"}, nil
	}
	var tokens int64
	if f.mode == "retry" {
		tokens = 2
	}
	return agent.Event{Tokens: tokens, Action: "found_completed", Attempt: h.Attempt, External: "remote", Context: "ctx", Lease: f.lease, Proof: "proof", Result: f.result}, nil
}
func (f *fixture) Cancel(_ context.Context, h agent.Handle) (agent.Event, error) {
	f.cancelled++
	return agent.Event{Action: "cancelled", OperationKey: "cancel/" + h.Attempt, Attempt: h.Attempt, Lease: f.lease, External: "remote", Context: "ctx", Proof: "stop", Stop: "stop", Release: "release"}, nil
}
func (f *fixture) RecordPM(_ context.Context, _ pgx.Tx, r Run, t agent.Task) (PM, *PublicMessage, error) {
	if r.InputRevision != "i42" || t.State != "completed" {
		return PM{}, nil, agent.ErrInvalid
	}
	if f.mode == "technical_analysis" || f.mode == "rd" {
		return PM{Classification: "bug", Summary: "test", NextAction: "technical_analysis"}, nil, nil
	}
	return PM{Classification: "needs_information", Summary: "internal", NextAction: "ask", Questions: []string{"internal"}}, &PublicMessage{Body: "public"}, nil
}
func (f *fixture) RecordDelivery(_ context.Context, _ pgx.Tx, _ string, d Delivery) error {
	if d.OperationID == "" || d.ReceiptRef == "" || d.State != "delivered" {
		return agent.ErrInvalid
	}
	f.delivered++
	return nil
}

func (f *fixture) RecordRD(_ context.Context, _ pgx.Tx, r Run, t agent.Task) (RD, *Plan, error) {
	f.rd = r.Job.Stage == "analysis" && t.Phase == "analysis" && t.State == "completed"
	return RD{Decision: "handoff"}, nil, nil
}

type fakeWriter struct{ posts int }

func (*fakeWriter) Kind() string { return "airedale" }
func (*fakeWriter) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	return source.Snapshot{TicketID: r.ExternalID, Control: "active", Status: "open", Version: "source-9", ETag: `"strong"`}, nil
}
func (w *fakeWriter) Post(_ context.Context, c source.Comment) (string, error) {
	if c.Body != "public" || c.Operation == "" || c.ETag != `"strong"` {
		return "", source.Hidden
	}
	w.posts++
	return "synthetic-ref", nil
}
func (*fakeWriter) Lookup(context.Context, source.Comment) (string, error) { return "", source.Unknown }

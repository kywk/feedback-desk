package agent

import (
	"context"
	"encoding/json"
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
	"github.com/jackc/pgx/v5/pgtype"
)

type synthetic struct{}

func (synthetic) Authorize(context.Context, pgx.Tx, platform.Scope, Task, Event) (Grant, error) {
	return Grant{Recovery: true, Fallback: true, Revoke: true, Workspace: true, Source: true, Egress: true, Digest: "digest", Capabilities: []string{"text"}, References: []string{"q", "s"}}, nil
}
func (synthetic) Verify(_ context.Context, _ pgx.Tx, _ Task, e Event) error {
	if e.Proof != "verified" {
		return ErrInvalid
	}
	return nil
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

func TestPostgresRecovery(t *testing.T) {
	for _, mode := range []string{"cancel", "takeover", "complete", "revoke"} {
		t.Run(mode, func(t *testing.T) { runRecovery(t, mode) })
	}
}
func runRecovery(t *testing.T, mode string) {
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
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", binding+"|'builtin','builtin','manual','{}','{}',now(),1")
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", ticket+"|'"+binding+"','a','a','a','a','open','triage','active',42")
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", version+"|'"+ticket+"',42,'42','digest','test','','{}','{}'")
	seed("policies", "version,max_risk,max_parallel,enabled,token_budget", policy+"|1,1,1,true,10")
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'pm',1,'test','{}','{}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", provider+"|'"+grant+"','managed',true,'responses','{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','pm','test',1,'test','{text}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',0,'"+def+"',true")
	seed("work_items", "stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'triage','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	external, extDef, instance := id(), id(), id()
	connection, grant = id(), id()
	if _, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'bridge','bridge','synthetic','bridge',true,'healthy')", connection, org); err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", external+"|'"+grant+"','external',true,'bridge','{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", extDef+"|'"+external+"','pm','bridge',1,'test','{text}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'pm',1,'"+extDef+"',true")
	seed("agent_instances", "definition_id,name,credential_hash", instance+"|'"+extDef+"','test','synthetic'")
	if _, err = db.Exec(ctx, "set role collie_app"); err != nil {
		t.Fatal(err)
	}
	s := Store{db, synthetic{}}
	r := Request{WriterEpoch: 1, WorkLease: 1, Task: task, Work: work, Version: version, Policy: policy, Key: "key", Authorization: "digest", Phase: "triage", Required: []string{"text"}, Deadline: time.Now().Add(time.Minute), MaxTokens: 11, Currency: "USD"}
	r.Input = []byte(fmt.Sprintf(`{"schema_version":"1.0","role":"pm","ticket_ref":"%s","input_revision":"42","summary":"test","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"}`, ticket, task, attempt))
	route := Route{Source: "managed", Protocol: "responses", Definition: def}
	if _, err = s.Dispatch(ctx, scope, r, route, ""); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	r.MaxTokens = 10
	r.AllowFallback = mode == "revoke"
	a, err := s.Dispatch(ctx, scope, r, route, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Dispatch(ctx, scope, r, route, ""); err == nil {
		t.Fatal("double admission")
	}
	other := scope
	other.WorkspaceID = pgtype.UUID{Bytes: uuid.Must(uuid.NewV7()), Valid: true}
	if _, err = s.Recover(ctx, other, task); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	e := Event{Attempt: attempt, Lease: a.Lease, External: "remote", Context: "context", Action: "started"}
	if _, err = s.Apply(ctx, scope, task, e); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	e.Proof = "verified"
	apply := func(action, state string) {
		t.Helper()
		e.Action = action
		got, err := s.Apply(ctx, scope, task, e)
		if err != nil || got.State != state {
			t.Fatal(action, got.State, err)
		}
	}
	apply("started", "running")
	e.Reference = "q"
	apply("wait", "waiting_input")
	e.Reference = "s"
	apply("resume", "running")
	apply("unknown", "reconciling")
	next := r
	nextID := id()
	next.Input = []byte(strings.Replace(string(r.Input), attempt, nextID, 1))
	alt := Route{Source: "external", Protocol: "bridge", Definition: extDef, Instance: instance}
	if _, err = s.Dispatch(ctx, scope, next, alt, attempt); !errors.Is(err, ErrConflict) {
		t.Fatal("uncertain retry", err)
	}
	apply("found", "running")
	switch mode {
	case "takeover":
		err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "update tickets set control='manual_takeover' where id=$1", ticket)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		apply("heartbeat", "cancelling")
	case "complete", "revoke":
		e.Stop = "stop"
		e.Release = "release"
		apply("failed", "failed")
		if mode == "complete" {
			if _, err = s.Dispatch(ctx, scope, next, alt, attempt); !errors.Is(err, ErrDenied) {
				t.Fatal("fallback", err)
			}
			alt = route
		}
		a, err = s.Dispatch(ctx, scope, next, alt, attempt)
		if err != nil || a.Number != 2 {
			t.Fatal("retry", err)
		}
		e.Attempt = nextID
		e.Instance = alt.Instance
		e.External = "next"
		e.Stop = ""
		e.Release = ""
		apply("started", "running")
		if mode == "complete" {
			out := parse(next.Input)
			delete(out, "ticket_ref")
			out["classification"] = "bug"
			out["questions"] = []string{}
			out["next_action"] = "handoff"
			e.Result, _ = json.Marshal(out)
			apply("completed", "completed")
			// Completing a triage task must not admit a different task on its work.
			otherTask := r
			otherTask.Task, otherTask.Key = id(), id()
			input := parse(r.Input)
			input["task_ref"], input["attempt_ref"] = otherTask.Task, id()
			otherTask.Input, err = json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.Dispatch(ctx, scope, otherTask, route, ""); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("second triage task: %v", err)
			}
			got, err := s.Recover(ctx, scope, task)
			if err != nil || len(got.Result) == 0 {
				t.Fatal("missing result", err)
			}
			return
		}
		if err = s.RevokeInstance(ctx, scope, instance); err != nil {
			t.Fatal(err)
		}
	default:
		apply("cancel", "cancelling")
	}
	s = Store{db, synthetic{}}
	got, err := s.Recover(ctx, scope, task)
	if err != nil || got.External != e.External || got.State != "cancelling" {
		t.Fatal(got.State, err)
	}
	apply("completed", "cancelling")
	e.Stop = "stop"
	e.Release = "release"
	apply("cancelled", "cancelled")
}

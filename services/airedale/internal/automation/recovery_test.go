package automation

import (
	"errors"
	"os"
	"testing"
	"time"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Run against an isolated synthetic V1. Provisioning a provider requires a
// fixture owner. All workflow operations run as the application role.
func TestRecovery(t *testing.T) {
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" || os.Getenv("WORKER_TEST_SOCKET") == "" {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	cfg, err := pgx.ParseConfig("user=postgres dbname=worker_final sslmode=disable")
	must(err)
	if !os.IsPathSeparator(os.Getenv("WORKER_TEST_SOCKET")[0]) {
		t.Fatal("Unix socket required")
	}
	cfg.Host = os.Getenv("WORKER_TEST_SOCKET")
	cfg.Fallbacks = nil
	db, err := pgx.ConnectConfig(ctx, cfg)
	must(err)
	defer db.Close(ctx)
	scope := platform.Scope{OrganizationID: platform.NewID(), WorkspaceID: platform.NewID(), UserID: platform.NewID()}
	org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
	id := func() string { return platform.NewID().String() }
	ticket, binding, ref, provider, definition, holder := id(), id(), id(), id(), id(), id()
	var tx pgx.Tx
	run := func(fn func()) {
		t.Helper()
		must(platform.WithScope(ctx, db, scope, func(x pgx.Tx) error { tx = x; fn(); return nil }))
	}
	exec := func(q string, args ...any) { t.Helper(); _, e := tx.Exec(ctx, q, args...); must(e) }
	evidence := func(target, action, external, result string) string {
		t.Helper()
		r := id()
		exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result,checked_at)
 VALUES($1,$2,$3,$4,'worker','key',$5,$6,'digest','recorded',$7,$8,clock_timestamp())`, org, ws, r, id(), action, target, external, result)
		return r
	}
	run(func() {
		exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,'worker','active')", org, "w"+org[24:])
		exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'worker','worker','active','WF',1,true)", ws, org)
		exec("INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled) VALUES($1,$2,$3,$4,'external','bridge',true)", org, ws, provider, id())
	})
	_, err = db.Exec(ctx, "SET ROLE airedale_app")
	must(err)
	newTask := func(stage string) string {
		task := id()
		exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 VALUES($1,$2,$3,$4,1,'i1','1',1,1,$5,$6)`, org, ws, task, ticket, stage, definition)
		return task
	}
	var l Lease
	run(func() {
		exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
 VALUES($1,$2,$3,'WF-1','ref','title','original','{}','open',false,false,1,now())`, ticket, org, ws)
		exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind) VALUES($1,$2,$3,'native')", org, ws, binding)
		exec("INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id) VALUES($1,$2,$3,$4,'native','1',$5)", org, ws, ref, binding, ticket)
		exec(`INSERT INTO tickets(organization_id,workspace_id,id,source_ref_id,receipt_id,display_key,source_revision,input_revision)
 VALUES($1,$2,$3,$4,$5,'WF-1','1','i1')`, org, ws, ticket, ref, evidence(ticket, "createTicket", "create", "{}"))
		exec(`INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,instruction_revision,capabilities)
 VALUES($1,$2,$3,$4,'pm',1,'{text}')`, org, ws, definition, provider)
		exec(`INSERT INTO agent_instances(organization_id,workspace_id,id,definition_id,instance_name,concurrency,code_digest,expires_at)
 VALUES($1,$2,$3,$4,'worker',10,repeat('a',64),now()+interval '1 hour')`, org, ws, holder, definition)
		exec("UPDATE agent_instances SET state='paired',credential_digest=replace(id::text,'-','')||repeat('a',32),code_digest=NULL WHERE id=$1", holder)
		l, err = Claim(ctx, tx, org, ws, newTask("synthetic_pm"), holder)
		must(err)
	})
	fenced := func(e error) {
		t.Helper()
		if !errors.Is(e, ErrFenced) {
			t.Fatalf("wanted fence, got %v", e)
		}
	}
	phase := func(a Lease, want string) {
		t.Helper()
		var got string
		must(tx.QueryRow(ctx, "SELECT phase FROM task_attempts WHERE id=$1", a.AttemptID).Scan(&got))
		if got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	sweep := func() { t.Helper(); must(Sweep(ctx, db, scope)) }
	sweep()
	var result string
	run(func() {
		phase(l, "claimed")
		fenced(Guard(ctx, tx, org, ws, l))
		_, err = Claim(ctx, tx, org, ws, l.TaskID, holder)
		fenced(err)
		bad := l
		bad.Token++
		_, err = Heartbeat(ctx, tx, org, ws, bad)
		fenced(err)
		bad = l
		bad.Holder = id()
		_, err = Heartbeat(ctx, tx, org, ws, bad)
		fenced(err)
		l, err = Heartbeat(ctx, tx, org, ws, l)
		must(err)
		must(Guard(ctx, tx, org, ws, l))
		phase(l, "running")
		result = evidence(l.AttemptID, "result", "result", "{}")
		must(Commit(ctx, tx, org, ws, l, result))
		phase(l, "committed_unacked")
	})
	sweep()
	sweep()
	var lost, unknown, live, unsent Lease
	run(func() {
		phase(l, "completed")
		must(Ack(ctx, tx, org, ws, l.AttemptID, result))
		fenced(Ack(ctx, tx, org, ws, l.AttemptID, id()))
		fenced(Commit(ctx, tx, org, ws, l, result))
		lost, err = Claim(ctx, tx, org, ws, newTask("lost"), holder)
		must(err)
		unknown, err = Claim(ctx, tx, org, ws, newTask("unknown"), holder)
		must(err)
		live, err = Claim(ctx, tx, org, ws, newTask("live"), holder)
		must(err)
		must(MarkSending(ctx, tx, org, ws, unknown))
		fenced(Guard(ctx, tx, org, ws, unknown))
		unsent, err = Claim(ctx, tx, org, ws, newTask("not-sent"), holder)
		must(err)

		must(RecordVerification(ctx, tx, org, ws, unsent, Verification{Status: "not_sent", ProofRef: "verified"}))
		phase(unsent, "not_sent")
		_, err = Heartbeat(ctx, tx, org, ws, unsent)
		fenced(err)
		exec("UPDATE task_attempts SET lease_until=clock_timestamp()+interval '100 milliseconds' WHERE id=$1", lost.AttemptID)
	})
	time.Sleep(120 * time.Millisecond)
	sweep()
	run(func() {
		phase(lost, "stopping")
		phase(unknown, "stopping")
		phase(unsent, "not_sent")
		_, err = Claim(ctx, tx, org, ws, lost.TaskID, holder)
		fenced(err)
		evidence(lost.AttemptID, "reconcile", "check", `{"status":"cancelled","proofRef":"proof","stopRef":"stop","releaseRef":"release"}`)
		evidence(lost.AttemptID, "stop", "stop", "{}")
		must(Reconcile(ctx, tx, org, ws, lost.AttemptID))
		phase(lost, "stopping")
		evidence(unknown.AttemptID, "release", "release", "{}")
		must(Reconcile(ctx, tx, org, ws, lost.AttemptID))
		phase(lost, "stopping")
		evidence(lost.AttemptID, "release", "release", "{}")
		v := Verification{Status: "cancelled", ProofRef: "checked", StopRef: "stop"}
		fenced(RecordVerification(ctx, tx, org, ws, unknown, v))
		v.ReleaseRef = "verified-release"
		must(RecordVerification(ctx, tx, org, ws, unknown, v))
		must(RecordVerification(ctx, tx, org, ws, unknown, v))
		v.StopRef = "different"
		fenced(RecordVerification(ctx, tx, org, ws, unknown, v))
	})
	sweep()
	run(func() {
		phase(lost, "released")
		phase(unknown, "released")
		retry, e := Claim(ctx, tx, org, ws, lost.TaskID, holder)
		must(e)
		if retry.Token != 2 {
			t.Fatal("stale token")
		}
		_, err = Heartbeat(ctx, tx, org, ws, lost)
		fenced(err)
		_, err = Heartbeat(ctx, tx, org, ws, live)
		must(err)
		// Revocation must fail closed even before cancellation has run.
		for _, q := range []string{
			"UPDATE source_bindings SET enabled=false",
			"UPDATE agent_instances SET state='revoked'",
			"UPDATE workspaces SET state='disabled'",
			"UPDATE reports SET revision=revision+1,status='closed'",
			"UPDATE tickets SET input_revision='i2'",
		} {
			exec("SAVEPOINT revocation")
			exec(q)
			fenced(Commit(ctx, tx, org, ws, live, id()))
			exec("ROLLBACK TO SAVEPOINT revocation")
		}
		must(Guard(ctx, tx, org, ws, live))
		must(CancelTask(ctx, tx, org, ws, retry.TaskID))
		phase(retry, "stopping")
		queued := newTask("queued")
		must(CancelTask(ctx, tx, org, ws, queued))
		_, err = Claim(ctx, tx, org, ws, queued, holder)
		fenced(err)
	})
	// A separate late writer must observe the control fence even if it
	// started while takeover was still uncommitted.
	other, e := pgx.ConnectConfig(ctx, cfg)
	must(e)
	defer other.Close(ctx)
	_, e = other.Exec(ctx, "SET ROLE airedale_app")
	must(e)
	done := make(chan error, 1)
	started := make(chan struct{})
	run(func() {
		exec("SELECT id FROM reports WHERE id=$1 FOR UPDATE", ticket)
		go func() {
			done <- platform.WithScope(ctx, other, scope, func(x pgx.Tx) error {
				close(started)
				return Commit(ctx, x, org, ws, live, id())
			})
		}()
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("writer unavailable")
		}
		exec("UPDATE tickets SET control='manual_takeover',control_version=2,write_blocked=true WHERE id=$1", ticket)
		must(StopTicket(ctx, tx, org, ws, ticket))
		phase(live, "stopping")
		fenced(Commit(ctx, tx, org, ws, live, id()))
	})
	fenced(<-done)
	sweep()
	run(func() { phase(live, "stopping"); phase(l, "completed") })
}

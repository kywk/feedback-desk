package platform

import (
	"dbcheck"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"airedale/internal/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// TestWorkflow uses one connection for the app and the worker, including after
// failed writes. Only db/test.sh provisions this isolated, synthetic database.
func TestWorkflow(t *testing.T) {
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" {
		t.Skip("run sh db/test.sh")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, "host=127.0.0.1 user=airedale_app sslmode=disable dbname=airedale")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	// Fixtures exercise both the source and destination of a migration.
	if err := dbcheck.VerifyMigration(ctx, db, serviceName, manifestPath()); err != nil {
		t.Fatal(err)
	}
	// A matching legacy manifest is valid for migration checks only.
	legacy := filepath.Base(manifestPath()) == "manifest-v1.json"
	if err := CheckSchema(ctx, db); (err != nil) != legacy {
		t.Fatalf("runtime schema check (legacy=%t): %v", legacy, err)
	}

	a := Scope{NewID(), NewID(), NewID()}
	o, w := a.OrganizationID, a.WorkspaceID
	binding, ref, report, ticket, receipt, task, lease := NewID(), NewID(), NewID(), NewID(), NewID(), NewID(), NewID()

	write := func(scope Scope, code, statement string, args ...any) {
		t.Helper()
		err := WithScope(ctx, db, scope, func(tx pgx.Tx) error {
			result, err := tx.Exec(ctx, statement, args...)
			if err == nil && result.RowsAffected() != 1 {
				t.Fatalf("wanted one changed row: %s", statement)
			}
			return err
		})
		var pgErr *pgconn.PgError
		if code == "" && err == nil {
			return
		}
		if !errors.As(err, &pgErr) || pgErr.Code != code {
			t.Fatalf("%s: expected %q, got %v", statement, code, err)
		}
	}
	exec := func(q string, args ...any) { t.Helper(); write(a, "", q, args...) }
	deny := func(code, q string, args ...any) { t.Helper(); write(a, code, q, args...) }
	const workspace = "INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,$3,'W','active',$4,1,true)"
	const source = "INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id) VALUES($1,$2,$3,$4,$5,'17',$6)"
	const operation = `INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
        VALUES($1,$2,$3,$4,'actor','key',$5,$6,$7,'recorded','{}')`

	const claim = `INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
        VALUES($1,$2,$3,$4,$5,'r1',$6,1,'worker',clock_timestamp()+$7::interval)`
	const start = "UPDATE task_attempts SET phase='running',execution_ref='run',started_at=now() WHERE id=$1"
	const finish = "UPDATE task_attempts SET phase='committed_unacked',receipt_id=$2 WHERE id=$1"
	const release = "UPDATE task_attempts SET phase='released',reconciliation_id=$2,stop_receipt_id=$3,release_receipt_id=$4 WHERE id=$1"
	evidence := func(action string, attempt pgtype.UUID) pgtype.UUID {
		t.Helper()
		id := NewID()
		// Recovery proofs must refer to this exact attempt and to distinct
		// checked worker receipts, just as the release trigger requires.
		if action == "result" {
			exec(operation, o, w, id, NewID(), action, attempt.String(), "digest")
		} else {
			exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,checked_at,result)
 VALUES($1,$2,$3,$3,'worker',$4||':'||$5,$4,$5,'digest','recorded',$4||':'||$5,clock_timestamp(),
 jsonb_build_object('status','cancelled','proofRef','proof:'||$5,'stopRef','stop:'||$5,'releaseRef','release:'||$5))`, o, w, id, action, attempt.String())
		}
		return id
	}

	// E01. The same key may identify different targets, never two creations.
	exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,'workflow','W','active')", o)
	exec(workspace, w, o, "first", "WF")
	testfixture.Workflow(exec, o.String(), w.String())
	exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
        VALUES($1,$2,$3,'WF-1','ref','title','original','{}','open',false,false,1,now())`, report, o, w)
	exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind) VALUES($1,$2,$3,'native')", o, w, binding)
	exec(source, o, w, ref, binding, "native", report)
	deny("23514", source, o, w, NewID(), binding, "native", nil)
	deny("23514", source, o, w, NewID(), binding, "jira", report)
	exec(operation, o, w, receipt, NewID(), "createTicket", "product", "digest")
	deny("23505", operation, o, w, NewID(), NewID(), "createTicket", "product", "changed")
	exec(operation, o, w, NewID(), NewID(), "createTicket", "another", "digest")
	deny("23514", "UPDATE operation_receipts SET result='{}' WHERE id=$1", receipt)
	withWorkflowFixture(t, db, a, func(seed testfixture.Exec) {
		testfixture.Ticket(seed, o.String(), w.String(), ticket.String(), ref.String(), receipt.String(), "WF-1", "r1")
	})
	exec(testfixture.EnableAgent, ticket)
	deny("23514", "UPDATE tickets SET severity='S5' WHERE id=$1", ticket)
	exec("UPDATE tickets SET severity='S2', due_at=now() WHERE id=$1", ticket)
	exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
        VALUES($1,$2,$3,$4,'accepted','ticket.accepted','{}',now(),0,0)`, NewID(), o, w, receipt)
	exec(testfixture.Dispatch, task, ticket, "triage", "project", "triage")
	deny("23505", testfixture.Dispatch, NewID(), ticket, "triage", "another-target", "triage")
	deny("42501", "UPDATE reports SET description='summary' WHERE id=$1", report)
	deny("23514", claim, o, w, lease, task, 1, 1, "-1 minute")
	exec(claim, o, w, lease, task, 1, 1, "1 hour")
	deny("23514", "UPDATE task_attempts SET phase='running' WHERE id=$1", lease)
	exec(start, lease)

	other := Scope{o, NewID(), a.UserID}
	write(other, "", workspace, other.WorkspaceID, o, "second", "WS")
	write(other, "23503", source, o, other.WorkspaceID, NewID(), binding, "native", report)
	write(other, "42501", source, o, w, NewID(), binding, "native", report)
	for _, s := range []Scope{other, {NewID(), w, a.UserID}} {
		if err := WithScope(ctx, db, s, func(tx pgx.Tx) error {
			var hidden bool
			if err := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM tickets) AND NOT EXISTS(SELECT FROM task_attempts)
                AND NOT EXISTS(SELECT FROM workflows) AND NOT EXISTS(SELECT FROM workflow_versions)
                AND NOT EXISTS(SELECT FROM work_items) AND NOT EXISTS(SELECT FROM stage_visits)
                AND NOT EXISTS(SELECT FROM operation_receipts) AND NOT EXISTS(SELECT FROM outbox_events)`).Scan(&hidden); err != nil {
				return err
			}
			if !hidden {
				t.Fatal("tenant data leaked")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var hidden bool
	if err := db.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM tasks)").Scan(&hidden); err != nil || !hidden {
		t.Fatal("scope leaked after transaction", err)
	}

	checkPMStorage(t, db, a, ticket, report)
	checkConnectionStorage(t, db, a, other, write)

	// A single task can be cancelled while its ticket stays active.
	cancelled, active := NewID(), NewID()
	exec(testfixture.Dispatch, cancelled, ticket, "triage", "cancel", "cancel")
	exec(claim, o, w, active, cancelled, 1, 1, "1 hour")
	exec(start, active)
	exec("UPDATE tasks SET write_blocked=true WHERE id=$1", cancelled)
	deny("23514", "UPDATE tasks SET write_blocked=false WHERE id=$1", cancelled)
	deny("23514", "UPDATE task_attempts SET lease_until=now()+interval '2 hours' WHERE id=$1", active)
	deny("23514", finish, active, evidence("result", active))
	exec("UPDATE task_attempts SET phase='stopping' WHERE id=$1", active)
	deny("23514", release, active, evidence("reconcile", active), evidence("stop", NewID()), evidence("release", active))
	deny("23514", claim, o, w, NewID(), cancelled, 2, 1, "1 hour")

	// E06. Fence before cancellation. Neither a late result nor an unrelated
	// receipt may complete the old execution.
	result := evidence("result", lease)
	exec("UPDATE tickets SET control='awaiting_human',control_version=2 WHERE id=$1", ticket)
	deny("23514", finish, lease, result)
	deny("23514", testfixture.Dispatch, NewID(), ticket, "triage", "other", "other")
	exec("UPDATE task_attempts SET phase='stopping' WHERE id=$1", lease)
	reconcile, stop, freed := evidence("reconcile", lease), evidence("stop", lease), evidence("release", lease)
	deny("23514", release, lease, reconcile, stop, nil)
	deny("23514", release, lease, reconcile, stop, result)
	exec("UPDATE tickets SET control='active',control_version=3 WHERE id=$1", ticket)
	deny("23514", claim, o, w, NewID(), task, 2, 3, "1 hour")
	exec(release, lease, reconcile, stop, freed)
	deny("23514", finish, lease, result)

	// E12. No retry until reconciled. ACK replays the committed receipt.
	// Resuming the ticket cannot renew a task pinned to control version 1.
	deny("23514", claim, o, w, NewID(), task, 2, 3, "1 hour")
	// The same logical subtask can run again on a new visit.
	withWorkflowFixture(t, db, a, func(seed testfixture.Exec) {
		testfixture.Revisit(seed, ticket.String(), 2)
	})
	task = NewID()
	exec(testfixture.Dispatch, task, ticket, "triage", "project", "triage")
	next, last := NewID(), NewID()
	exec(claim, o, w, next, task, 1, 3, "1 hour")
	deny("23505", claim, o, w, NewID(), task, 2, 3, "1 hour")
	deny("42501", "UPDATE task_attempts SET lease_token=DEFAULT WHERE id=$1", next)
	exec("UPDATE task_attempts SET phase='sent_unknown' WHERE id=$1 AND lease_token=1", next)
	deny("23505", claim, o, w, NewID(), task, 2, 3, "1 hour")
	exec("UPDATE task_attempts SET phase='not_sent',reconciliation_id=$2 WHERE id=$1", next, evidence("reconcile", next))
	exec(claim, o, w, last, task, 2, 3, "1 hour")
	exec(start, last)
	deny("23514", finish, last, result)
	exec(finish, last, evidence("result", last))
	deny("23505", claim, o, w, NewID(), task, 3, 3, "1 hour")
	deny("23514", "UPDATE task_attempts SET phase='completed',receipt_id=$2 WHERE id=$1", last, result)
	exec("UPDATE task_attempts SET phase='completed' WHERE id=$1", last)
	deny("23505", claim, o, w, NewID(), task, 3, 3, "1 hour")

	// Leave one durable row at each crash boundary for the post-restart check.
	for _, phase := range []string{"claimed", "sent_unknown", "stopping", "committed_unacked"} {
		job, attempt := NewID(), NewID()
		exec(testfixture.Dispatch, job, ticket, "recovery", phase, "recovery:"+phase)
		exec(claim, o, w, attempt, job, 1, 3, "1 hour")
		switch phase {
		case "sent_unknown", "stopping":
			exec("UPDATE task_attempts SET phase=$2 WHERE id=$1", attempt, phase)
		case "committed_unacked":
			exec(start, attempt)
			exec(finish, attempt, evidence("result", attempt))
		}
	}

	job, stale := NewID(), NewID()
	exec(testfixture.Dispatch, job, ticket, "review", "project", "review")
	exec(claim, o, w, stale, job, 1, 3, "1 hour")
	exec(start, stale)
	staleResult := evidence("result", stale)
	exec("UPDATE tickets SET input_revision='i2' WHERE id=$1", ticket)
	deny("23514", finish, stale, staleResult)
	deny("23514", "UPDATE tickets SET input_revision='i1' WHERE id=$1", ticket)
	exec("UPDATE source_bindings SET enabled=false WHERE id=$1", binding)
	deny("23514", testfixture.Dispatch, NewID(), ticket, "review", "project", "disabled")

	pending := NewID()
	exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
        VALUES($1,$2,$3,'WF-2','ref','title','original','{}','open',false,false,1,now())`, pending, o, w)
	// A private message can touch row_version without a public revision.
	exec("UPDATE reports SET revision=revision WHERE id=$1", pending)
	deny("23514", "UPDATE reports SET takeover=true WHERE id=$1", pending)
	deny("23514", "UPDATE reports SET revision=3 WHERE id=$1", pending)
	exec("UPDATE reports SET status='waiting',confirmation_started_at=now(),revision=2 WHERE id=$1", pending)
	deny("23514", "UPDATE reports SET revision=1 WHERE id=$1", pending)
	const remind = "UPDATE reports SET reminded_days=$2,revision=revision+1 WHERE id=$1"
	exec(remind, pending, []int32{3})
	deny("23514", remind, pending, []int32{3, 3})
	deny("23514", remind, pending, []int32{7})
	deny("23514", remind, pending, []int32{3, 0})
	exec(remind, pending, []int32{3, 7})
	exec("UPDATE reports SET auto_close_blocked=true,revision=revision+1 WHERE id=$1", pending)
	const expire = "UPDATE reports SET status='expired',completed_at=now(),confirmation_started_at=NULL,revision=revision+1 WHERE id=$1"
	deny("23514", expire, pending)
	exec("UPDATE reports SET auto_close_blocked=false,revision=revision+1 WHERE id=$1", pending)
	exec(expire, pending)
}

func withWorkflowFixture(t *testing.T, db *pgx.Conn, scope Scope, seed func(testfixture.Exec)) {
	t.Helper()
	ctx := t.Context()
	if err := WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		seed(exec)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

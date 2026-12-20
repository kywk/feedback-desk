package conversation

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

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestDisclosure(t *testing.T) {
	for _, tc := range []struct {
		class, action, visible, mode, want string
		publish                            bool
	}{
		{"duplicate", "ask", "", "collaborative", "handoff", false},
		{"change_request", "technical_analysis", "", "controlled_repair", "handoff", false},
		{"unclassified", "reply", "", "collaborative", "handoff", false},
		{"bug", "technical_analysis", "", "collaborative", "technical_analysis", false},
		{"bug", "ask", "請轉真人", "collaborative", "handoff", false},
		{"bug", "ask", "無法重現", "collaborative", "handoff", false},
		{"bug", "ask", "", "observe", "ask", false},
		{"bug", "ask", "", "collaborative", "ask", true},
		{"explanation", "reply", "", "collaborative", "reply", true},
	} {
		p := analysis.PM{Classification: tc.class, NextAction: tc.action, EvidenceRefs: []string{"private"}}
		if tc.action == "ask" {
			p.Questions = []string{"操作步驟 private"}
		}
		if tc.action == "reply" {
			p.ReplyDraft = "補件 private"
		}
		x := review{mode: tc.mode, visible: tc.visible, limit: 2, perRound: 3, comment: true}
		msg := x.decide(&p)
		if (msg != nil) != tc.publish || p.Delivery != nil || p.NextAction != tc.want || msg != nil && strings.Contains(msg.Body, "private") {
			t.Fatal(tc, p, msg)
		}
	}
}

func database(t *testing.T) *pgx.Conn {
	t.Helper()
	if os.Getenv("R7_CONVERSATION_POSTGRES") != "1" {
		t.Skip("R7_CONVERSATION_POSTGRES=1 starts disposable PostgreSQL")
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

func TestPostgres(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	org, ws, user, binding, ticket, policy := id(), id(), id(), id(), id(), id()
	exec := func(sql string, args ...any) { t.Helper(); _, e := db.Exec(ctx, sql, args...); must(e) }
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','X',1,false)", ws, org)
	exec("insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read,comment}',now(),1)", binding, org, ws)
	exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,'a','a','a','reporter','open','triage','active',1)", ticket, org, ws, binding)
	exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", policy, org, ws)
	scoped := func(f func(pgx.Tx)) {
		t.Helper()
		tx, e := db.Begin(ctx)
		must(e)
		defer tx.Rollback(ctx)
		_, e = tx.Exec(ctx, "set local role collie_app")
		must(e)
		_, e = tx.Exec(ctx, "select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, user)
		must(e)
		f(tx)
		must(tx.Commit(ctx))
	}
	svc := Service{}
	record := func(n int, q, want string) analysis.Delivery {
		t.Helper()
		r := analysis.Run{PolicyID: policy, RunID: id()}
		r.Job.ID, r.Job.Version, r.Job.Ticket, r.Job.Epoch = id(), id(), ticket, 1
		r.Job.Owner, r.Job.Token = "worker", 1
		a := agent.Task{State: "completed", Attempt: id()}
		a.Task = id()
		a.Result = json.RawMessage(fmt.Sprintf(`{"role":"pm","task_ref":%q,"attempt_ref":%q,"summary":"private","classification":"needs_information","questions":[%q],"next_action":"ask","evidence_refs":["private"],"suggested_repositories":["private"]}`, a.Task, a.Attempt, q))
		if q == "" {
			a.Result = json.RawMessage(fmt.Sprintf(`{"role":"pm","task_ref":%q,"attempt_ref":%q,"summary":"private","classification":"explanation","questions":[],"next_action":"reply","reply_draft":"補件 private","evidence_refs":[],"suggested_repositories":["private"]}`, a.Task, a.Attempt))
		}
		exec("update tickets set current_revision=$1 where id=$2", n, ticket)
		exec("insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,$5,'r','digest','demo','original','{}','{}')", r.Job.Version, org, ws, ticket, n)
		exec("insert into workflow_runs(id,organization_id,workspace_id,ticket_id,version_id,policy_id,round,trigger_ref,state) values($1,$2,$3,$4,$5,$6,$7,'demo','running')", r.RunID, org, ws, ticket, r.Job.Version, policy, n+10)
		exec("insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch,lease_owner,lease_until) values($1,$2,$3,$4,'triage',$5,'leased',0,now(),1,1,1,'worker',now()+interval '1 minute')", r.Job.ID, org, ws, r.RunID, id())
		exec("insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'pm',$5,$6,$7,'digest','{}','completed',now())", a.Task, org, ws, r.Job.ID, r.Job.Version, policy, id())
		var d analysis.Delivery
		scoped(func(tx pgx.Tx) {
			p, msg, e := svc.RecordPM(ctx, tx, r, a)
			if want == "stop" {
				if !errors.Is(e, pgx.ErrNoRows) {
					t.Fatal(e)
				}
				return
			}
			must(e)
			if p.NextAction != want || len(p.SuggestedRepositories) != 1 || (msg != nil) != (want == "ask" || want == "reply") {
				t.Fatal(n, p, msg)
			}
			if msg == nil {
				return
			}
			p.Delivery = &analysis.Delivery{OperationID: id(), State: "pending"}
			_, e = tx.Exec(ctx, `insert into analyses(id,organization_id,workspace_id,run_id,task_id,classification,summary,findings,risk,route)
 values($1,$2,$3,$4,$5,$6,$7,$8,0,$9)`, id(), org, ws, r.RunID, a.Task, p.Classification, p.Summary, p, p.NextAction)
			must(e)
			d = *p.Delivery
			d.State = "delivered"
			d.ReceiptRef = d.OperationID
			_, e = tx.Exec(ctx, "insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body) values($1,$2,$3,$4,$5,'pm','public','v1',$6)", id(), org, ws, ticket, d.OperationID, msg.Body)
			must(e)
			_, e = tx.Exec(ctx, "insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result) values($1,$2,$3,'pm',$4,'postMessage',$5,'digest','accepted',jsonb_build_object('ticketId',$5::text))", d.OperationID, org, ws, id(), ticket)
			must(e)
		})
		return d
	}
	deliver := func(d analysis.Delivery, ok bool) {
		t.Helper()
		scoped(func(tx pgx.Tx) {
			e := svc.RecordDelivery(ctx, tx, ticket, d)
			if ok {
				must(e)
			} else if !errors.Is(e, pgx.ErrNoRows) {
				t.Fatal(e)
			}
		})
	}
	first := record(1, "操作步驟？", "ask")
	deliver(first, false)
	exec("update operation_receipts set state='reconciling' where id=$1", first.OperationID)
	deliver(first, false)
	record(2, "時間？", "handoff")
	exec("update operation_receipts set state='recorded' where id=$1", first.OperationID)
	forged := first
	forged.ReceiptRef = "wrong"
	deliver(forged, false)
	deliver(first, true)
	deliver(first, true)
	record(3, "操作步驟？", "handoff")
	second := record(4, "時間？", "ask")
	exec("update operation_receipts set state='recorded' where id=$1", second.OperationID)
	deliver(second, true)
	record(5, "環境？", "handoff")
	exec("update tickets set control='manual_takeover' where id=$1", ticket)
	record(6, "環境？", "stop")
	scoped(func(tx pgx.Tx) {
		var x review
		must(x.history(ctx, tx, ticket))
		if x.rounds != 2 || x.pending || len(x.previous) != 2 {
			t.Fatal(x)
		}
	})

	conn, grant := id(), id()
	binding, ticket = id(), id()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','demo','https://test.invalid','site',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{read,comment}')", grant, org, ws, conn)
	exec("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'airedale','hybrid','automatic','{}','{read,comment}',now(),1)", binding, org, ws, grant)
	exec("insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,'site','b','b','reporter','open','triage','active',1)", ticket, org, ws, binding)
	deliver(first, false)
	reply := record(1, "", "reply")
	exec("update operation_receipts set state='recorded',external_ref='source-proof' where id=$1", reply.OperationID)
	deliver(reply, false)
	reply.ReceiptRef = "source-proof"
	deliver(reply, true)
	failed := record(2, "環境？", "ask")
	exec("update operation_receipts set state='failed' where id=$1", failed.OperationID)
	deliver(failed, false)
	scoped(func(tx pgx.Tx) {
		var x review
		must(x.history(ctx, tx, ticket))
		if x.rounds != 0 || x.pending {
			t.Fatal(x)
		}
	})
	exec("update connection_grants set actions='{read}' where id=$1", grant)
	record(3, "環境？", "handoff")
}

func TestQuestionPolicy(t *testing.T) {
	x := review{mode: "collaborative", limit: 2, perRound: 3, comment: true, visible: "Chrome，無法重現"}
	ask := func(questions ...string) *analysis.PublicMessage {
		return x.decide(&analysis.PM{Classification: "needs_information", NextAction: "ask", Questions: questions})
	}
	if ask("操作步驟？", "裝置？") != nil || ask("時間？", "篩選？", "附件？", "預期？") != nil {
		t.Fatal("known or excessive questions published")
	}
	msg := ask("時間？", "篩選？", "附件？")
	if msg == nil || strings.Count(msg.Body, "？") != 3 || !strings.Contains(msg.Body, "不知道或無法重現") {
		t.Fatal(msg)
	}
	x.perRound = 1
	if ask("時間？", "附件？") != nil {
		t.Fatal("custom question limit ignored")
	}
	x.limit = 0
	if ask("時間？") != nil {
		t.Fatal("questions disabled")
	}
}

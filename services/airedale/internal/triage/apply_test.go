package triage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"airedale/internal/platform"
	"github.com/jackc/pgx/v5"
)

// Use a fresh synthetic V1 on a local Unix socket. Each scenario rolls back.
func TestApply(t *testing.T) {
	socket := os.Getenv("TRIAGE_TEST_SOCKET")
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" || !filepath.IsAbs(socket) {
		t.Skip("requires synthetic V1 socket")
	}
	ctx := t.Context()
	cfg, err := pgx.ParseConfig("user=postgres dbname=decision_test sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host, cfg.Fallbacks = socket, nil
	db, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	for _, scenario := range []string{"reply", "rounds", "draft", "stale", "revoked", "takeover", "objection", "rollback", "policy", "digest", "manual_grade", "manual_p0_reply", "manual_p0_ask", "manual_downgrade"} {
		t.Run(scenario, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			scope := platform.Scope{OrganizationID: platform.NewID(), WorkspaceID: platform.NewID(), UserID: platform.NewID()}
			org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
			id := func() string { return platform.NewID().String() }
			ticket, binding := id(), id()
			rollback := errors.New("rollback fixture")
			err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
				exec := func(sql string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, sql, args...); must(err) }
				receipt := func(action, target, payload string) string {
					r := id()
					exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result,checked_at)
 VALUES($1,$2,$3,$4,'worker','key',$5,$6,$8,'recorded',$7,'{}',clock_timestamp())`, org, ws, r, id(), action, target, r, fmt.Sprintf("%x", sha256.Sum256([]byte(payload))))
					return r
				}
				exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,'synthetic','synthetic','active')", org)
				exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'worker','worker','active','WF',1,true)", ws, org)
				// Only the developer may see this report. The other subscriber
				// is a reporter on the same workspace but does not own this ticket.
				subscriber := func(role string) string {
					user, member, wm, endpoint, sid := id(), id(), id(), id(), id()
					exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','synthetic',false)", user)
					exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", member, org, user)
					exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", wm, org, ws, member)
					exec("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,$5)", id(), org, ws, wm, role)
					exec(`INSERT INTO notification_endpoints(organization_id,workspace_id,id,member_id,url,secret_ref,approved,verified)
 VALUES($1,$2,$3,$4,'http://127.0.0.1','fixture',true,true)`, org, ws, endpoint, wm)
					exec("INSERT INTO subscriptions(organization_id,workspace_id,id,member_id,endpoint_id) VALUES($1,$2,$3,$4,$5)", org, ws, sid, wm, endpoint)
					return sid
				}
				allowed := subscriber("developer")
				subscriber("reporter")
				exec("SET LOCAL ROLE airedale_app")
				checkQueue := func(count int) {
					t.Helper()
					var total, eligible int
					must(tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE subscription_id=$1 AND ticket_id=$2 AND state='pending' AND revision IN (2,4)) FROM notifications`, allowed, ticket).Scan(&total, &eligible))
					if total != count || eligible != count {
						t.Fatalf("notifications total=%d eligible=%d want=%d", total, eligible, count)
					}
				}
				exec(`INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,'{"enabled":true,"mode":"collaborative","maxRounds":2,"questionsPerRound":3,"autoScore":8,"maxRisk":0,"routes":[{"role":"pm","enabled":true}]}')`, org, ws)
				exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
 VALUES($1,$2,$3,'WF-1','ref','title','original','{}','open',false,false,1,now())`, ticket, org, ws)
				exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind) VALUES($1,$2,$3,'native')", org, ws, binding)
				exec("INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id) VALUES($1,$2,$3,$4,'native','1',$3)", org, ws, ticket, binding)
				exec(`INSERT INTO tickets(organization_id,workspace_id,id,source_ref_id,receipt_id,display_key,source_revision,input_revision)
 VALUES($1,$2,$3,$3,$4,'WF-1','1','i1')`, org, ws, ticket, receipt("createTicket", ticket, ""))
				for n := 1; n <= 3; n++ {
					task, attempt := id(), id()
					rev := strconv.Itoa(2*n - 1)
					p0 := scenario == "manual_p0_reply" || scenario == "manual_p0_ask"
					if p0 || scenario == "manual_downgrade" {
						first, latest := "P2", "P0"
						if !p0 {
							first, latest = latest, first
						}
						for i, priority := range []string{first, latest} {
							exec(`INSERT INTO report_events(organization_id,workspace_id,id,report_id,revision,kind,actor_ref,occurred_at,payload)
 VALUES($1,$2,$3,$4,$5,'ticket.updated','engineer',now(),jsonb_build_object('action','classify','severity','S2','priority',$6::text,'reason','review'))`, org, ws, id(), ticket, i+1, priority)
							exec("UPDATE reports SET revision=revision+1 WHERE id=$1", ticket)
						}
						exec(`INSERT INTO report_events(organization_id,workspace_id,id,report_id,revision,kind,actor_ref,occurred_at,payload)
 VALUES($1,$2,$3,$4,3,'ticket.updated','engineer',now(),'{"action":"analyze"}')`, org, ws, id(), ticket)
						exec("UPDATE tickets SET severity='S2',source_revision='3',input_revision='i3' WHERE id=$1", ticket)
						rev = "3"
					}
					if n > 1 {
						exec("UPDATE reports SET revision=revision+1 WHERE id=$1", ticket)
						exec("UPDATE tickets SET source_revision=$1,input_revision=$2 WHERE id=$3", rev, "i"+strconv.Itoa(n), ticket)
					}
					if scenario == "objection" {
						exec("UPDATE reports SET revision=revision+1,status='reopened'")
						exec("UPDATE tickets SET round=2,input_revision='i2',source_revision='2'")
						rev = "2"
					}
					exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT organization_id,workspace_id,$1,id,round,input_revision,source_revision,control_version,1,'pm','pm:1:1' FROM tickets WHERE id=$2`, task, ticket)
					exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 VALUES($1,$2,$3,$4,1,$5,1,1,'pm-worker',now()+interval '1 minute')`, org, ws, attempt, task, rev)
					exec("UPDATE task_attempts SET phase='running',execution_ref=id::text,started_at=clock_timestamp() WHERE id=$1", attempt)

					raw := answer
					if scenario == "manual_grade" && n == 2 {
						exec(`INSERT INTO report_events(organization_id,workspace_id,id,report_id,revision,kind,actor_ref,occurred_at,payload)
 VALUES($1,$2,$3,$4,3,'ticket.updated','engineer',now(),'{"action":"classify","severity":"S3","priority":"P2","reason":"人工確認"}')`, org, ws, id(), ticket)
					}
					if scenario == "rounds" || scenario == "manual_p0_ask" || (scenario == "manual_grade" && n == 1) {
						raw = ask
					}
					if scenario == "draft" {
						raw = "合成草稿"
					}
					raw = strings.Replace(raw, "REF", "report:"+ticket+":"+rev, 1)
					exec("UPDATE task_attempts SET phase='committed_unacked',receipt_id=$1 WHERE id=$2", receipt("result", attempt, raw), attempt)
					switch scenario {
					case "stale":
						exec("UPDATE tickets SET input_revision='i2'")
					case "revoked":
						exec("UPDATE source_bindings SET enabled=false")
					case "takeover":
						exec("UPDATE tickets SET control='manual_takeover',write_blocked=true,control_version=2")
					case "digest":
						raw += " "
					case "policy":
						exec("UPDATE analysis_policies SET revision=revision+1")
					case "rollback":
						exec("INSERT INTO report_events(organization_id,workspace_id,id,report_id,revision,kind,actor_ref,occurred_at,payload) VALUES($1,$2,$3,$4,2,'ticket.updated','fixture',now(),'{}')", org, ws, id(), ticket)
						exec("SAVEPOINT before_apply")
					case "draft":
						must(SaveDraft(ctx, tx, org, ws, ticket, task, attempt, "合成草稿"))
						checkQueue(0)
						exec("RESET ROLE")
						must(tx.QueryRow(ctx, "SELECT 1 FROM message_drafts WHERE id=$1 AND origin='ai_generated'", task).Scan(nil))
						return rollback
					}
					applyOnce := func() error {
						return Apply(ctx, tx, org, ws, ticket, task, attempt, []byte(raw))
					}
					err := applyOnce()
					if p0 {
						must(err)
						checkQueue(0)
						must(tx.QueryRow(ctx, `SELECT 1 FROM tickets t JOIN pm_results p ON p.ticket_id=t.id
 WHERE p.task_id=$1 AND p.decision='handoff' AND t.progress='manual' AND t.control='awaiting_human'
 AND t.write_blocked AND t.severity='S2' AND NOT EXISTS(SELECT FROM pm_publications)
 AND NOT EXISTS(SELECT FROM messages WHERE visibility='public')`, task).Scan(nil))
						return rollback
					}
					if scenario == "objection" {
						must(err)
						checkQueue(0)
						must(tx.QueryRow(ctx, `SELECT 1 FROM pm_results WHERE decision='draft' AND result->>'reassessment'='true' AND NOT EXISTS(SELECT FROM pm_publications)`).Scan(nil))
						return rollback
					}
					if scenario == "rollback" {
						if err == nil {
							t.Fatal("event collision not detected")
						}
						exec("ROLLBACK TO SAVEPOINT before_apply")
						checkQueue(0)
						must(tx.QueryRow(ctx, `SELECT 1 FROM reports WHERE revision=1 AND NOT EXISTS(SELECT FROM pm_publications) AND NOT EXISTS(SELECT FROM pm_results) AND NOT EXISTS(SELECT FROM messages)`).Scan(nil))
						return rollback
					}
					if scenario != "reply" && scenario != "manual_downgrade" && scenario != "rounds" && scenario != "manual_grade" {
						if !errors.Is(err, pgx.ErrNoRows) {
							t.Fatalf("stale result %v", err)
						}
						return rollback
					}
					must(err)
					if !errors.Is(applyOnce(), pgx.ErrNoRows) {
						t.Fatal("replayed")
					}
					var progress string
					var publications, messages int
					must(tx.QueryRow(ctx, `SELECT progress,(SELECT count(*) FROM pm_publications),(SELECT count(*) FROM messages WHERE origin='ai_generated' AND visibility='public') FROM tickets WHERE id=$1`, ticket).Scan(&progress, &publications, &messages))
					checkQueue(min(n, 2))
					if publications != min(n, 2) || messages != publications {
						t.Fatal(publications, messages)
					}
					if scenario == "manual_grade" && n == 2 {
						must(tx.QueryRow(ctx, `SELECT 1 FROM tickets t JOIN pm_results p ON p.ticket_id=t.id
 WHERE p.task_id=$1 AND t.severity='S3' AND p.result#>>'{classification,severity}'='S4'`, task).Scan(nil))
						break
					}
					if scenario == "reply" || scenario == "manual_downgrade" {
						must(tx.QueryRow(ctx, "SELECT 1 FROM reports WHERE id=$1 AND status='waiting' AND confirmation_started_at IS NOT NULL AND description='original'", ticket).Scan(nil))
						if progress != "waiting_confirmation" {
							t.Fatal(progress)
						}
						break
					}
					if n < 3 && progress != "waiting_input" || n == 3 && progress != "manual" {
						t.Fatal(n, progress)
					}
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
}

package automation

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"airedale/internal/gateway"
	"airedale/internal/platform"
	"airedale/internal/testfixture"
	"github.com/jackc/pgx/v5"
)

func TestPMRedaction(t *testing.T) {
	got := redactPM("操作失敗 https://invalid.test/path user@example.test 0912345678 Bearer not-for-model")
	if !strings.HasPrefix(got, "操作失敗") || strings.ContainsAny(got, "@0123456789") || strings.Contains(got, "invalid") || strings.Contains(got, "not-for-model") {
		t.Fatal(got)
	}
}

type pmTestClient struct {
	dispatch, reconcile, cancel func(gateway.Request) gateway.Receipt
}

func (c pmTestClient) Dispatch(_ context.Context, r gateway.Request) (gateway.Receipt, error) {
	return c.dispatch(r), nil
}
func (c pmTestClient) Reconcile(_ context.Context, r gateway.Request) (gateway.Receipt, error) {
	return c.reconcile(r), nil
}
func (c pmTestClient) Cancel(_ context.Context, r gateway.Request) (gateway.Receipt, error) {
	return c.cancel(r), nil
}

// Use the same isolated V1 socket and application role as TestRecovery.
func TestPM(t *testing.T) {
	socket := os.Getenv("WORKER_TEST_SOCKET")
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" || !strings.HasPrefix(socket, "/") {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	for _, name := range []string{"managed", "restart", "unknown", "takeover", "policy", "disabled", "unsent", "draft", "inputs", "parallel", "incomplete", "stale", "budget"} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			cfg, e := pgx.ParseConfig("user=postgres dbname=worker_final sslmode=disable")
			must(e)
			cfg.Host, cfg.Fallbacks = socket, nil
			db, e := pgx.ConnectConfig(ctx, cfg)
			must(e)
			defer db.Close(ctx)
			scope := platform.Scope{OrganizationID: platform.NewID(), WorkspaceID: platform.NewID(), UserID: platform.NewID()}
			id := func() string { return platform.NewID().String() }
			org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
			ticket, grant, p, d, b, ref, receipt := id(), id(), id(), id(), id(), id(), id()
			var tx pgx.Tx
			run := func(fn func()) {
				t.Helper()
				must(platform.WithScope(ctx, db, scope, func(x pgx.Tx) error { tx = x; fn(); return nil }))
			}
			exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); must(err) }
			run(func() {
				exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,'pm','active')", org, "p"+org[24:])
				exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'pm','pm','active','PM',1,true)", ws, org)
				testfixture.Workflow(exec, org, ws)
			})
			_, e = db.Exec(ctx, "SET ROLE airedale_app")
			must(e)
			run(func() {
				exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
 VALUES($1,$2,$3,'PM-1','ref','title','original example@example.test','{}','open',false,false,1,now())`, ticket, org, ws)
				exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind) VALUES($1,$2,$3,'native')", org, ws, b)
				exec("INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id,report_id) VALUES($1,$2,$3,$4,'native','1',$5)", org, ws, ref, b, ticket)
				exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state)
 VALUES($1,$2,$3,$4,'worker','key','createTicket',$5,'digest','recorded')`, org, ws, receipt, id(), ticket)
				testfixture.Ticket(exec, org, ws, ticket, ref, receipt, "PM-1", "1")
				exec(testfixture.EnableAgent, ticket)
				must(EnqueuePM(ctx, tx, org, ws, ticket))
				must(tx.QueryRow(ctx, "SELECT 1 WHERE NOT EXISTS(SELECT FROM tasks)").Scan(nil))
				exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled,binding_state,sync_state,dispatch_allowed,connection_version,last_success_at,catalog)
 VALUES($1,$2,$3,$4,'managed','chat_completions',true,'active','ready',true,1,now(),'[{"alias":"testmodel","name":"testmodel","roles":["pm"],"state":"available","mode":"execution","capabilities":["text"]}]')`, org, ws, p, grant)
				exec(`INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,target,instruction_revision,capabilities)
 VALUES($1,$2,$3,$4,'pm','testmodel',1,'{text}')`, org, ws, d, p)
				exec(`INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,$3)`, org, ws, fmt.Sprintf(`{"routes":[{"definitionId":"%s","enabled":true,"role":"pm","priority":1}],"enabled":true,"minutes":30,"mode":"collaborative","maxAttempts":2,"maxParallel":1,"tokenBudget":50000,"costLimit":"1","autoScore":8,"maxRisk":0,"maxRounds":2,"questionsPerRound":3}`, d))
				exec(`INSERT INTO agent_budgets(organization_id,workspace_id,currency,max_tokens,max_cost,revision) VALUES($1,$2,'USD',50000,100000,1)`, org, ws)
				exec(`INSERT INTO agent_rules(organization_id,workspace_id,role,phase,revision,draft,active_version,active) VALUES($1,$2,'pm','pm',1,'[]',1,$3)`, org, ws, fmt.Sprintf(`[{"definitionId":"%s","dataLevel":"basic","currency":"USD","tokenLimit":16000,"costLimit":1000}]`, d))
				for range 2 {
					must(EnqueuePM(ctx, tx, org, ws, ticket))
				}
			})
			output := fmt.Sprintf(`{"kind":"operation","severity":"S4","priority":"P3","confidence":0.9,"impact":"個人","rationale":"已查原單","summary":"操作問題","evidenceRefs":["report:%s:1"],"gaps":[],"missingTools":[],"risk":"R0","questions":[],"replyDraft":"請開啟設定。" }`, ticket)
			var sends atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/v1/models" {
					fmt.Fprint(w, `{"object":"list","data":[{"id":"testmodel","object":"model","owned_by":"local"}]}`)
					return
				}
				raw, _ := io.ReadAll(r.Body)
				if r.URL.Path != "/v1/chat/completions" || !strings.Contains(string(raw), "original") || strings.Contains(string(raw), "example.test") {
					t.Error("unexpected inference request")
				}
				sends.Add(1)
				fmt.Fprintf(w, `{"model":"testmodel","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":30,"completion_tokens":50,"total_tokens":80}}`, output)
			}))
			defer server.Close()
			t.Setenv("AIREDALE_GATEWAY_CONFIG", fmt.Sprintf(`[{"organizationId":"%s","workspaceId":"%s","grantId":"%s","kind":"managed","protocol":"chat_completions","endpoint":"%s/v1","authType":"bearer","secret":"synthetic-only","version":1,"approved":true}]`, org, ws, grant, server.URL))
			done := gateway.Receipt{Status: "completed", ExecutionRef: "remote", Output: []byte(output)}
			client := pmTestClient{dispatch: func(r gateway.Request) gateway.Receipt {
				sends.Add(1)
				switch name {
				case "unknown":
					return gateway.Receipt{Status: "unknown", ExecutionRef: "remote"}
				case "draft":
					return gateway.Receipt{Status: "draft", ExecutionRef: "remote", Draft: "請人工確認"}
				case "disabled":
					run(func() { exec("UPDATE source_bindings SET enabled=false") })
				case "restart":
					return gateway.Receipt{Status: "running", ExecutionRef: "remote"}
				case "takeover", "incomplete":
					run(func() {
						exec("UPDATE tickets SET control='manual_takeover',control_version=2,write_blocked=true")
						must(StopTicket(ctx, tx, org, ws, ticket))
					})
				case "policy":
					run(func() { exec("UPDATE analysis_policies SET revision=revision+1") })
				case "unsent":
					return gateway.Receipt{Status: "unsent"}
				}
				return done
			}, reconcile: func(r gateway.Request) gateway.Receipt {
				if r.ExecutionRef != "remote" || len(r.Input) != 0 {
					t.Fatal("wrong lookup")
				}
				return done
			}, cancel: func(r gateway.Request) gateway.Receipt {
				if r.ExecutionRef != "remote" || len(r.Input) != 0 {
					t.Fatal("wrong cancellation")
				}
				return gateway.Receipt{Status: "cancelled", ExecutionRef: "remote", Stopped: true, Reclaimed: name != "incomplete", StopRef: "stop", ReleaseRef: "capacity", ReconciliationRef: "checked"}
			}}
			worker := pmWorker{db, scope, client}
			if name == "managed" {
				worker.client = gateway.Client{}
			}
			if name == "stale" || name == "budget" {
				run(func() {
					if name == "stale" {
						exec("UPDATE tickets SET input_revision='i2'")
					} else {
						exec("UPDATE agent_budgets SET max_tokens=0,revision=2")
					}
				})
				must(worker.run(ctx))
				run(func() {
					must(tx.QueryRow(ctx, "SELECT 1 FROM tasks WHERE write_blocked AND NOT EXISTS (SELECT FROM task_attempts) AND NOT EXISTS (SELECT FROM agent_charges)").Scan(nil))
				})
				if sends.Load() != 0 {
					t.Fatal("dispatched fenced work")
				}
				return
			}
			if name == "inputs" {
				run(func() {
					exec(`INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,payload)
 VALUES($1,$2,$3,$4,1,'ticket.updated','ref',now(),'{"summary":"newtitle","description":"newbody"}')`, id(), org, ws, ticket)
					mid := id()
					exec(`INSERT INTO messages(id,organization_id,workspace_id,report_id,author_ref,revision,author_kind,visibility,body)
 VALUES($1,$2,$3,$4,'ref',3,'reporter','public','edited')`, mid, org, ws, ticket)
					exec(`INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,payload,message_id)
 VALUES($1,$2,$3,$4,2,'ticket.updated','ref',now(),'{"action":"supplement"}',null),
 ($5,$2,$3,$4,2,'comment.created','ref',now(),'{}',$6)`, id(), org, ws, ticket, id(), mid)
					exec(`INSERT INTO report_acceptances(id,organization_id,workspace_id,report_id,revision,reporter_ref,outcome,comment,receipt_id)
 VALUES($1,$2,$3,$4,4,'ref','unresolved','disputed',$5)`, id(), org, ws, ticket, receipt)
					raw, err := pmInput(ctx, tx, ticket)
					must(err)
					for _, part := range []string{"edited", "disputed", "newtitle", "newbody"} {
						if !strings.Contains(string(raw), part) {
							t.Fatal("missing current input", part)
						}
					}
					exec("UPDATE messages SET revision=revision+1,deleted_at=now(),body='' WHERE id=$1", mid)
					raw, err = pmInput(ctx, tx, ticket)
					must(err)
					if strings.Contains(string(raw), "edited") || strings.Contains(string(raw), "original") {
						t.Fatal("obsolete input")
					}
				})
				return
			}
			if name == "parallel" {
				other, err := pgx.ConnectConfig(ctx, cfg)
				must(err)
				defer other.Close(ctx)
				_, err = other.Exec(ctx, "SET ROLE airedale_app")
				must(err)
				run(func() {
					must(tx.QueryRow(ctx, "SELECT id FROM reports FOR UPDATE").Scan(nil))
					must(platform.WithScope(ctx, other, scope, func(tx pgx.Tx) error {
						j, e := claimPM(ctx, tx)
						if j.TaskID != "" {
							t.Fatal("claimed locked source")
						}
						return e
					}))
				})
			}
			must(worker.run(ctx))
			must(Sweep(ctx, db, scope))
			must(worker.run(ctx))
			must(Sweep(ctx, db, scope))
			must(worker.run(ctx))
			run(func() {
				if name == "unsent" {
					must(tx.QueryRow(ctx, "SELECT 1 FROM tickets WHERE progress='manual'").Scan(nil))
				}
				if name == "managed" {
					must(tx.QueryRow(ctx, "SELECT 1 FROM agent_charges WHERE tokens=80 AND cost IS NULL").Scan(nil))
				}
				var phase, state string
				var tasks, results, publications int
				must(tx.QueryRow(ctx, `SELECT phase,state,(SELECT count(*) FROM tasks),(SELECT count(*) FROM pm_results),(SELECT count(*) FROM pm_publications)
 FROM task_attempts a JOIN agent_charges c ON a.id=c.attempt_id ORDER BY attempt DESC LIMIT 1`).Scan(&phase, &state, &tasks, &results, &publications))
				wantPhase, wantState, n, calls := "completed", "settled", 1, 1
				switch name {
				case "incomplete":
					wantPhase, wantState, n = "stopping", "reserved", 0
				case "takeover", "policy", "disabled":
					wantPhase, n = "released", 0
				case "unsent":
					wantPhase, wantState, n, calls = "not_sent", "released", 0, 2
				}
				published := n
				if name == "draft" {
					published = 0
				}
				if tasks != 1 || sends.Load() != int32(calls) || phase != wantPhase || state != wantState || results != n || publications != published {
					t.Fatalf("tasks %d sends %d phase %s state %s results %d publications %d", tasks, sends.Load(), phase, state, results, publications)
				}
			})
		})
	}
}

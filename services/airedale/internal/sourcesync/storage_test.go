package sourcesync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"airedale/internal/automation"
	"airedale/internal/platform"
	"airedale/internal/source"
	"airedale/internal/testfixture"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

// Use only a disposable, migrated local database. Reconnect between commits
// so no in-memory state can substitute for a durable receipt or source fence.
func TestSourceSyncStorage(t *testing.T) {
	socket := os.Getenv("AIREDALE_SYNC_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires isolated PostgreSQL socket")
	}
	if socket[0] != '/' {
		t.Fatal("local socket required")
	}
	ctx := t.Context()
	scope := platform.Scope{OrganizationID: platform.NewID(), WorkspaceID: platform.NewID(), UserID: platform.NewID()}
	org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
	cfg, err := pgx.ParseConfig("user=airedale_app dbname=sync_test sslmode=disable port=5432")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host = socket
	cfg.Fallbacks = nil
	run := func(f func(pgx.Tx) error) {
		t.Helper()
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		if err := platform.WithScope(ctx, conn, scope, f); err != nil {
			t.Fatal(err)
		}
	}
	b := source.Binding{ID: id(), Kind: "jira", Version: 1, Config: []byte(`{"trigger":{"kind":"manual"}}`)}
	now := time.Now().UTC()
	i := tracker.Issue{ID: "42", Title: "synthetic", Revision: "1", UpdatedAt: now}
	var tid string
	run(func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		secret, connection, grant := id(), id(), id()
		exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,'test','active')", org, org)
		exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'w','W','active','A',1,true)", ws, org)
		testfixture.Workflow(exec, org, ws)
		exec("INSERT INTO vault_secrets(organization_id,id,provider,key_version) VALUES($1,$2,'builtin','one')", org, secret)
		exec("INSERT INTO vault_versions(organization_id,secret_id,key_version,master_version,ciphertext) VALUES($1,$2,'one','v1','synthetic')", org, secret)
		exec("INSERT INTO connections(organization_id,id,name,kind,endpoint,secret_id,secret_version,instance_key) VALUES($1,$2,'tracker','jira','https://127.0.0.1/tracker',$3,'one','tracker')", org, connection, secret)
		exec("INSERT INTO connection_grants(organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions) VALUES($1,$2,$3,$4,'tracker','demo','{read,sync}')", org, ws, grant, connection)
		exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind,grant_id,connection_id,project_ref) VALUES($1,$2,$3,'jira',$4,$5,'demo')", org, ws, b.ID, grant, connection)
		tid, err = Apply(ctx, tx, org, ws, b, i)
		return err
	})
	run(func(tx pgx.Tx) error {
		same, err := Apply(ctx, tx, org, ws, b, i)
		if err != nil {
			return err
		}
		if same != tid {
			t.Fatal("duplicate ticket")
		}
		i.Closed, i.Revision, i.UpdatedAt = true, "2", now.Add(time.Second)
		_, err = Apply(ctx, tx, org, ws, b, i)
		return err
	})
	run(func(tx pgx.Tx) error {
		i.Closed, i.Revision, i.UpdatedAt = false, "3", now.Add(2*time.Second)
		if _, err := Apply(ctx, tx, org, ws, b, i); err != nil {
			return err
		}
		stale := i
		stale.UpdatedAt, stale.Revision, stale.Closed = now, "1", true
		if _, err := Apply(ctx, tx, org, ws, b, stale); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT round=2 AND write_blocked AND input_revision='i3' AND source_revision='3' AND (SELECT count(*) FROM source_changes)=3 FROM tickets WHERE id=$1`, tid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			t.Fatal("stale or repeated input changed lifecycle")
		}
		if _, err := Reconcile(ctx, tx, org, ws, b, i); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT NOT write_blocked FROM tickets WHERE id=$1", tid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			t.Fatal("source fence not reconciled")
		}
		task := id()
		if _, err := tx.Exec(ctx, testfixture.EnableAgent, tid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, testfixture.Dispatch, task, tid, "pm", "synthetic", "pm"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,1,'synthetic',now()+interval '1 hour' FROM tasks WHERE id=$2`, id(), task)
		return err
	})
	// Persist the request and the task atomically. A later overlap with a
	// history import or a retry across connections must not recreate work.
	b.Config = []byte(`{"autoTriage":true,"trigger":{"kind":"automatic"}}`)
	b.Grant.Version, b.Grant.GrantVersion = 1, 1
	p, d, grant := id(), id(), id()
	run(func(tx pgx.Tx) error {
		exec := func(q string, args ...any) {
			t.Helper()
			if _, e := tx.Exec(ctx, q, args...); e != nil {
				t.Fatal(e)
			}
		}
		exec(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,enabled,binding_state,sync_state,dispatch_allowed,connection_version,last_success_at,catalog)
 VALUES($1,$2,$3,$4,'managed','chat_completions',true,'active','ready',true,1,now(),'[{"alias":"testmodel","name":"testmodel","roles":["pm"],"state":"available","mode":"execution","capabilities":["text"]}]')`, org, ws, p, grant)
		exec(`INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,target,instruction_revision,capabilities)
 VALUES($1,$2,$3,$4,'pm','testmodel',1,'{text}')`, org, ws, d, p)
		exec(`INSERT INTO analysis_policies(organization_id,workspace_id,policy) VALUES($1,$2,$3)`, org, ws, fmt.Sprintf(`{"routes":[{"definitionId":"%s","enabled":true,"role":"pm","priority":1}],"enabled":true,"minutes":30,"mode":"collaborative","maxAttempts":2,"maxParallel":1,"tokenBudget":50000,"costLimit":"1","autoScore":8,"maxRisk":0,"maxRounds":2,"questionsPerRound":3}`, d))
		exec(`INSERT INTO agent_budgets(organization_id,workspace_id,currency,max_tokens,max_cost,revision) VALUES($1,$2,'USD',50000,100000,1)`, org, ws)
		exec(`INSERT INTO agent_rules(organization_id,workspace_id,role,phase,revision,draft,active_version,active) VALUES($1,$2,'pm','pm',1,'[]',1,$3)`, org, ws, fmt.Sprintf(`[{"definitionId":"%s","ticketTypes":["defect"],"dataLevel":"basic","currency":"USD","tokenLimit":16000,"costLimit":1000}]`, d))
		if _, err := tx.Exec(ctx, "UPDATE source_bindings SET config=$1 WHERE id=$2", b.Config, b.ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT row_version FROM source_bindings WHERE id=$1", b.ID).Scan(&b.Version); err != nil {
			return err
		}
		testfixture.PublishPM(exec, org, ws)
		i.ID = "43"
		if _, err := apply(ctx, tx, org, ws, b, i, true); err != nil {
			return err
		}
		i.ID = "44"
		_, err := Apply(ctx, tx, org, ws, b, i)
		return err
	})
	run(func(tx pgx.Tx) error {
		for _, number := range []string{"43", "44"} {
			i.ID = number
			if _, err := Apply(ctx, tx, org, ws, b, i); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `SELECT 1 WHERE NOT EXISTS(SELECT FROM reports)
 AND (SELECT count(*)=1 AND bool_and(e.is_history AND e.kind='ticket.imported')
 FROM source_changes e JOIN tickets t ON t.id=e.ticket_id JOIN source_refs r ON r.id=t.source_ref_id
 WHERE r.external_id='43')
 AND NOT EXISTS(SELECT FROM work_items wi JOIN tickets t ON t.id=wi.ticket_id JOIN source_refs r ON r.id=t.source_ref_id WHERE r.external_id='43')
 AND (SELECT count(*) FROM work_items wi JOIN tickets t ON t.id=wi.ticket_id JOIN source_refs r ON r.id=t.source_ref_id WHERE r.external_id='44')=1
 AND (SELECT count(*)=2 AND bool_and(NOT e.is_history)
 FROM source_changes e JOIN tickets t ON t.id=e.ticket_id JOIN source_refs r ON r.id=t.source_ref_id
 WHERE r.external_id='44')
 AND (SELECT count(*) FROM source_changes WHERE kind='analysis.requested')=1
 AND (SELECT count(*) FROM tasks WHERE target LIKE 'external:%')=1
 AND EXISTS(SELECT FROM tasks k JOIN source_changes e ON e.id=k.id
 JOIN tickets t ON t.id=e.ticket_id JOIN source_refs r ON r.id=t.source_ref_id
 JOIN work_items wi ON wi.ticket_id=t.id AND wi.id=k.work_item_id AND wi.current_visit_id=k.visit_id
 JOIN stage_visits v ON v.id=k.visit_id AND v.work_item_id=wi.id
 WHERE r.external_id='44' AND t.progress='manual' AND e.kind='analysis.requested'
 AND k.ticket_id=t.id AND k.stage='pm' AND v.node_id='pm' AND wi.processor='ai' AND wi.state='waiting_agent')`).Scan(nil)
	})
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var task string
	run(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT id FROM tasks WHERE target LIKE 'external:%'").Scan(&task)
	})
	output := fmt.Sprintf(`{"kind":"operation","severity":"S4","priority":"P3","confidence":0.9,"impact":"個人","rationale":"已查原單","summary":"操作問題","evidenceRefs":["report:%s:1"],"gaps":[],"missingTools":[],"risk":"R0","questions":[],"replyDraft":"請開啟設定。" }`, task)
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/models" {
			fmt.Fprint(w, `{"object":"list","data":[{"id":"testmodel","object":"model","owned_by":"local"}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v1/chat/completions" || !strings.Contains(string(raw), "original") || !strings.Contains(string(raw), "report:"+task+":1") || strings.Contains(string(raw), "example.test") {
			t.Error("unexpected inference request")
		}
		sends.Add(1)
		fmt.Fprintf(w, `{"model":"testmodel","choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":30,"completion_tokens":50,"total_tokens":80}}`, output)
	}))
	defer server.Close()
	t.Setenv("AIREDALE_GATEWAY_CONFIG", fmt.Sprintf(`[{"organizationId":"%s","workspaceId":"%s","grantId":"%s","kind":"managed","protocol":"chat_completions","endpoint":"%s/v1","authType":"bearer","secret":"synthetic-only","version":1,"approved":true}]`, org, ws, grant, server.URL))

	// Lose the ACK after the transaction that saved the classification.
	// This synthetic reader substitutes only the tracker, never the route,
	// charge, gateway or result guards.
	db := &loseAck{Database: conn}
	reads := 0
	read := func(_ context.Context, _ pgx.Tx, taskID string) (automation.ExternalReport, error) {
		if taskID != task {
			t.Fatal("unrelated task")
		}
		reads++
		db.fail = reads == 3
		return automation.ExternalReport{Title: "example@example.test", Description: "original example@example.test", IssueType: "defect"}, nil
	}
	if e := automation.RunExternalPM(ctx, db, scope, read); !errors.Is(e, errLostAck) {
		t.Fatalf("expected lost ACK, reads=%d err=%v", reads, e)
	}
	run(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT 1 FROM task_attempts WHERE task_id=$1 AND phase='committed_unacked'", task).Scan(nil)
	})
	if e := automation.RunExternalPM(ctx, conn, scope, read); e != nil {
		t.Fatal(e)
	}
	if reads != 3 || sends.Load() != 1 {
		t.Fatalf("reads=%d sends=%d", reads, sends.Load())
	}
	run(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT 1 FROM pm_results p JOIN task_attempts a ON a.id=p.attempt_id
 JOIN agent_charges c ON c.attempt_id=a.id WHERE p.task_id=$1 AND a.phase='completed'
 AND p.decision='handoff' AND p.result#>>'{classification,kind}'='operation'
 AND p.result#>>'{pm,nextAction}'='handoff' AND NOT (p.result->'pm'?'replyDraft')
 AND c.state='settled' AND c.tokens=80 AND (SELECT count(*) FROM agent_charges)=1
 AND NOT EXISTS(SELECT FROM pm_publications) AND NOT EXISTS(SELECT FROM reports)`, task).Scan(nil)
	})
	// Reject a nonmatching live type before reserving. For a matching
	// issue revoked after claim, the original dispatcher can prove no send.
	for _, number := range []string{"45", "46"} {
		i.ID = number
		run(func(tx pgx.Tx) error {
			_, e := Apply(ctx, tx, org, ws, b, i)
			return e
		})
		calls := 0
		err = automation.RunExternalPM(ctx, conn, scope, func(context.Context, pgx.Tx, string) (automation.ExternalReport, error) {
			calls++
			if calls > 1 {
				return automation.ExternalReport{}, automation.ErrFenced
			}
			kind := "defect"
			if number == "45" {
				kind = "operation"
			}
			return automation.ExternalReport{Title: "synthetic", IssueType: kind}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if sends.Load() != 1 {
		t.Fatal("unauthorized dispatch")
	}
	run(func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT 1 WHERE (SELECT count(*) FROM agent_charges)=2
 AND EXISTS(SELECT FROM agent_charges c JOIN task_attempts a ON a.id=c.attempt_id
 WHERE c.state='released' AND a.phase='not_sent' AND a.reconciliation_id IS NOT NULL)`).Scan(nil)
	})
	// A real resolve must fence this unapproved synthetic endpoint.
	if err = Run(ctx, conn, scope, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected denied binding, got %v", err)
	}
	run(func(tx pgx.Tx) error {
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT write_blocked AND EXISTS(SELECT FROM task_attempts WHERE phase='stopping')
 AND EXISTS(SELECT FROM source_sync WHERE health='unavailable' AND watermark IS NULL)
 FROM tickets WHERE id=$1`, tid).Scan(&blocked); err != nil {
			return err
		}
		if !blocked {
			t.Fatal("revocation fence lost")
		}
		return nil
	})
}

var errLostAck = errors.New("synthetic ACK loss")

type loseAck struct {
	platform.Database
	fail bool
}

func (db *loseAck) BeginTx(ctx context.Context, opt pgx.TxOptions) (pgx.Tx, error) {
	if db.fail {
		return nil, errLostAck
	}
	return db.Database.BeginTx(ctx, opt)
}

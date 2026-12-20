package analysisapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collie/internal/analysis"
	"collie/internal/analysisworker"
	"collie/internal/queue"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

func testManagedPM(t *testing.T, s source.Scope, call func(string, string, string, string, string, int) *httptest.ResponseRecorder, connection, provider, definition, instruction string) {
	ctx := t.Context()
	var sent atomic.Int32
	model := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		var req struct {
			Input        []struct{ Content string }
			Instructions string
		}
		var data struct{ Task map[string]any }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Input) != 1 || !strings.HasPrefix(req.Instructions, "demo\n") || json.Unmarshal([]byte(req.Input[0].Content), &data) != nil || data.Task["summary"] != "case\nbody" {
			t.Error("unexpected model input")
			w.WriteHeader(400)
			return
		}
		out := data.Task
		delete(out, "ticket_ref")
		out["summary"] = "private"
		out["classification"] = "needs_information"
		out["next_action"] = "ask"
		out["questions"] = []string{"private 操作步驟？"}
		raw, _ := json.Marshal(out)
		fmt.Fprintf(w, `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`, raw)
	}))
	defer model.Close()
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Chmod(dir, 0700))
	must(os.WriteFile(dir+"/ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: model.Certificate().Raw}), 0600))
	t.Setenv("SSL_CERT_FILE", dir+"/ca.pem")
	var binding string
	must(s.Within(ctx, func(tx pgx.Tx) error {
		om, wm := id(), id()
		exec := func(sql string, args ...any) { _, err := tx.Exec(ctx, sql, args...); must(err) }
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','worker',false)", s.User)
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, s.Org, s.User)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, s.Org, s.Workspace, om)
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", id(), s.Org, s.Workspace, wm)
		exec("update connections set endpoint=$1 where id=$2", model.URL, connection)
		return tx.QueryRow(ctx, "select id::text from source_bindings where kind='builtin'").Scan(&binding)
	}))
	runCase := func(guide string, comment bool) {
		var receipt analysis.Receipt
		must(json.Unmarshal(call("reporter", "POST", "/tickets", "", `{"summary":"case","description":"body"}`, 202).Body.Bytes(), &receipt))
		path := "/tickets/" + receipt.ResourceID
		tag := call("developer", "GET", path, "", "", 200).Header().Get("ETag")
		call("developer", "POST", path+"/actions", tag, `{"action":"analyze"}`, 202)
		raw, err := json.Marshal(map[string]any{"Binding": binding, "Provider": provider, "Definition": definition, "Instruction": instruction,
			"Target": "fake", "Protocol": "responses", "Endpoint": model.URL, "Currency": "USD", "Version": 1,
			"Guide": guide, "Key": "synthetic", "Journal": dir, "MaxOutput": 512, "InputPrice": 1, "OutputPrice": 1, "FramingTokens": 32,
			"SummarySHA256": []string{fmt.Sprintf("%x", sha256.Sum256([]byte("case\nbody")))}})
		must(err)
		must(os.WriteFile(dir+"/route", raw, 0600))

		worker, err := analysisworker.New(ctx, queue.Store{Scope: s, Limit: 1, TTL: 30 * time.Second, MaxAttempts: 5}, nil, dir+"/route")
		must(err)
		run, cancel := context.WithTimeout(ctx, 7*time.Second)
		done := make(chan struct{})
		go func() { defer close(done); worker.Run(run) }()
		defer func() { cancel(); <-done }()
		var phase string
		for run.Err() == nil {
			must(s.Within(ctx, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, "select phase from tickets where id=$1", receipt.ResourceID).Scan(&phase)
			}))
			if phase == "waiting_input" || phase == "handoff" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if guide != "demo" {
			if phase != "handoff" || sent.Load() != 0 {
				t.Fatalf("unauthorized guide phase=%s calls=%d", phase, sent.Load())
			}
			return
		}
		var a analysis.Analysis
		must(json.Unmarshal(call("developer", "GET", "/tickets/"+receipt.ResourceID+"/analysis", "", "", 200).Body.Bytes(), &a))
		if !comment {
			if phase != "handoff" || sent.Load() != 2 || a.DeliveredRounds != 0 || a.Pm == nil || a.Pm.NextAction != "handoff" || a.Pm.Delivery != nil {
				t.Fatal("comment without permission", phase, a)
			}
			return
		}
		if phase != "waiting_input" || sent.Load() != 1 || a.DeliveredRounds != 1 || a.Pm == nil || a.Pm.Summary != "private" || a.Pm.Delivery == nil || a.Pm.Delivery.State != "delivered" {
			t.Fatalf("phase=%s calls=%d analysis=%+v", phase, sent.Load(), a)
		}
		var n int
		must(s.Within(ctx, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `select count(*) from ticket_comments c join workflow_events e on e.receipt_id::text=c.comment_ref and e.stage='pm.delivered' where c.ticket_id=$1 and c.visibility='public' and c.comment_ref=$2 and c.body like '發生問題前做了哪些操作？%' and c.body not like '%private%'`, receipt.ResourceID, a.Pm.Delivery.OperationID).Scan(&n)
		}))
		if n != 1 {
			t.Fatal("public delivery", n)
		}
	}
	runCase("wrong", true)
	runCase("demo", true)
	setActions := func(actions string) {
		must(s.Within(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "update source_bindings set allowed_actions=$1::text::text[] where id=$2", actions, binding)
			return err
		}))
	}
	setActions("{read}")
	defer setActions("{read,comment}")
	runCase("demo", false)
}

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

func testManagedPM(t *testing.T, s source.Scope, call func(string, string, string, string, string, int) *httptest.ResponseRecorder, connection, provider, definition, instruction, rd, rdInstruction string) {
	ctx := t.Context()
	var sent atomic.Int32
	var technical, missing atomic.Bool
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
		if technical.Load() {
			out["classification"], out["next_action"], out["questions"] = "bug", "technical_analysis", []string{}
			if out["role"] == "rd" {
				for _, k := range []string{"classification", "next_action", "questions"} {
					delete(out, k)
				}
				refs, ok := out["evidence_refs"].([]any)
				if !ok || (len(refs) == 0) != missing.Load() || len(refs) > 1 || strings.Contains(req.Input[0].Content, "src/main") {
					t.Error("inspection projection")
				}
				factors := map[string]any{}
				for _, k := range []string{"cause_or_requirement", "implementation", "impact", "scope_and_checks", "verification"} {
					factors[k] = map[string]any{"score": 2, "reason": "synthetic", "evidence_refs": out["evidence_refs"]}
				}
				out["assessment"], out["risk_level"] = factors, "R1"
				out["proposed_changes"], out["verification_plan"], out["acceptance_criteria"] = []string{"model.go"}, []string{"check"}, []string{"accept"}
			}
		}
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
	var repo analysis.Repository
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
		if technical.Load() {
			var cfg, route map[string]any
			must(json.Unmarshal(raw, &cfg))
			must(json.Unmarshal(raw, &route))
			route["Definition"], route["Instruction"] = rd, rdInstruction
			if repo.RepositoryID != "" {
				must(s.Within(ctx, func(tx pgx.Tx) error {
					p := analysisworker.Proof{Repository: repo.RepositoryID, Branch: "main", RuleVersion: 1, BaseCommit: strings.Repeat("a", 40), Risk: "R1", PermissionChange: true, Paths: []string{"src/main.go"}}
					var rev string
					if err := tx.QueryRow(ctx, "select w.version_id::text,w.policy_id::text,'i'||v.revision from workflow_runs w join ticket_versions v on v.id=w.version_id where w.ticket_id=$1", receipt.ResourceID).Scan(&p.Version, &p.Policy, &rev); err != nil {
						return err
					}
					b, _ := json.Marshal(p)
					ref, pin := id(), fmt.Sprintf("sha256:%x", sha256.Sum256(b))
					route["Proofs"] = map[string]string{ref: pin}
					if missing.Load() {
						route["Proofs"] = map[string]string{ref: "sha256:" + strings.Repeat("0", 64)}
					}
					_, err := tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at) values($1,$2,$3,$4,'repository_inspection',$5,$6,$7,'internal',now()+interval '1 hour')`, ref, s.Org, s.Workspace, receipt.ResourceID, string(b), rev, pin)
					return err
				}))
			}
			cfg["RD"] = route
			raw, err = json.Marshal(cfg)
			must(err)
		}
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
			if phase == "approval" || phase == "waiting_input" || phase == "handoff" {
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
		if technical.Load() {
			if repo.RepositoryID == "" {
				if phase != "handoff" || a.Pm == nil || a.Rd != nil || len(a.Gaps) != 1 || a.Gaps[0] != "repositories" || sent.Load() != 3 {
					t.Fatal("empty", phase, a, sent.Load())
				}
				return
			}
			if missing.Load() {
				if phase != "handoff" || a.Rd == nil || a.Rd.Total != 10 || a.Rd.Decision != "supplement" || a.Plan != nil {
					t.Fatalf("untrusted proof %+v", a)
				}
				return
			}
			if phase != "approval" || a.Rd == nil || a.Rd.Total != 10 || a.Rd.Risk != "R3" || !a.Rd.IndependentReview || a.Rd.Decision != "approval_required" || a.Plan == nil || len(a.Plan.Targets) != 1 || a.Plan.Targets[0].AllowedPaths[0] != "src/main.go" || len(a.History) != 0 {
				t.Fatalf("RD %s %+v %+v calls=%d", phase, a, a.Rd, sent.Load())
			}
			// Simulate a T19 receipt without calling or implementing review.
			must(s.Within(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `insert into repair_approvals(id,organization_id,workspace_id,target_id,ticket_version_id,reviewer_id,decision,plan_digest,policy_id,reason)
 select $1,x.organization_id,x.workspace_id,x.id,w.version_id,(select member_id from member_roles where role='reviewer' limit 1),'approve',p.digest,w.policy_id,'fixture'
 from repair_targets x join repair_plans p on p.id=x.plan_id join workflow_runs w on w.id=p.run_id where p.id=$2`, id(), a.Plan.PlanID)
				return err
			}))
			for _, active := range []bool{true, false} {
				if !active {
					t.Setenv("COLLIE_REPOSITORY_ROOT", "")
				}
				var view analysis.Analysis
				must(json.Unmarshal(call("reviewer", "GET", path+"/analysis", "", "", 200).Body.Bytes(), &view))
				if len(view.History) != 1 || view.History[0].Effective != active || view.History[0].PlanDigest != a.Plan.Digest || (view.Plan != nil) != active || (view.Rd != nil) != active {
					t.Fatalf("history %+v", view)
				}
			}
			return
		}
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
	setActions("{read,comment}")
	technical.Store(true)
	runCase("demo", true)
	t.Setenv("COLLIE_REPOSITORY_ROOT", dir)
	must(os.MkdirAll(dir+"/repo/.git/objects", 0700))
	must(os.WriteFile(dir+"/repo/.git/HEAD", []byte("synthetic"), 0600))
	input := analysis.RepositoryInput{Name: "sample", Mode: "local", Locator: dir + "/repo", BaseBranch: "main", Purpose: "fixture", Stack: []string{}, Dependencies: []string{}}
	for _, action := range []string{"read", "modify"} {
		input.Rules = append(input.Rules, analysis.Rule{Action: action, Effect: "allow", PathPattern: "src/**", RiskFloor: 1, Sources: []string{}, Modules: []string{}, Keywords: []string{}})
	}
	b, _ := json.Marshal(input)
	must(json.Unmarshal(call("admin", "POST", "/repositories", "", string(b), 201).Body.Bytes(), &repo))
	missing.Store(true)
	runCase("demo", true)
	missing.Store(false)
	runCase("demo", true)
}

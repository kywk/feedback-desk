package policy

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
	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func database(t *testing.T) *pgx.Conn {
	t.Helper()
	if os.Getenv("T18_POSTGRES") != "1" {
		t.Skip("T18_POSTGRES=1 starts disposable PostgreSQL")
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

func TestV16(t *testing.T) {
	db := database(t)
	ctx := context.Background()

	org, ws, ticket, version, policy, work, repo, task, attempt := id(), id(), id(), id(), id(), id(), id(), id(), id()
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
	binding := id()
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", binding+"|'builtin','builtin','manual','{}','{read}',now(),1")
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", ticket+"|'"+binding+"','a','a','a','a','open','analysis','active',42")
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", version+"|'"+ticket+"',42,'42','digest','test','','{}','{}'")
	seed("policies", "mode,version,max_risk,max_parallel,enabled,token_budget", policy+"|'autonomous_repair',1,2,1,true,10")
	connection, grant, provider, instruction, def := id(), id(), id(), id(), id()
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'rd',1,'test','{}','{read}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,config", provider+"|'"+grant+"','managed',true,'{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','rd','test',1,'test','{text,read}','{}','"+instruction+"'")
	run := id()
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", run+"|'"+ticket+"','"+version+"','"+policy+"',1,'test','running'")
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'"+run+"','analysis','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	other, ev := id(), id()
	for i, x := range []string{repo, other} {
		seed("repositories", "name,mode,locator,base_branch,purpose,stack", fmt.Sprintf("%s|'repo%d','local','/synthetic','main','test','{}'", x, i))
		for _, op := range []string{"read", "modify"} {
			seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", id()+"|'"+x+"',1,'"+op+"','src/**','allow',0,'{}'")
		}
	}
	seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility", ev+"|'"+ticket+"','test','fixture','i42','digest','internal'")
	expired := id()
	seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility,expires_at", expired+"|'"+ticket+"','test','fixture','i42','digest','internal',now()-interval '1 minute'")
	r := analysis.Run{RunID: run, Scope: scope, PolicyID: policy, InputRevision: "i42", PolicyRevision: "1", Policy: analysis.Policy{Enabled: true, Mode: "autonomous_repair", MaxRisk: 2, AutoScore: 8}}
	r.Job.Ticket, r.Job.Version, r.Job.ID, r.Job.Stage, r.Job.Revision = ticket, version, work, "analysis", "42"
	a := agent.Task{State: "completed", Attempt: attempt}
	a.Task, a.Work, a.Version, a.Policy = task, work, version, policy
	in := map[string]any{"schema_version": "1.0", "task_ref": task, "attempt_ref": attempt, "role": "rd", "stage": "analysis", "ticket_ref": ticket, "summary": "fixture", "input_revision": "42", "instruction_revision": "1", "policy_revision": "1", "repositories": []string{repo, other}, "evidence_refs": []string{ev}, "acceptance_criteria": []string{}}
	a.Input, _ = json.Marshal(in)
	seed("agent_tasks", "work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline", task+"|'"+work+"','rd','"+version+"','"+policy+"','op','digest','"+string(a.Input)+"','completed',now()")
	if _, err = db.Exec(ctx, "set role collie_app"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, scores, mode, risk, want string }{
		{"expired", "22222", "", "R1", "supplement"}, {"tampered", "22222", "", "R1", "deny"},
		{"mixed", "22222", "", "R1", "supplement"},
		{"four", "11110", "", "R1", "supplement"},
		{"five", "11111", "", "R1", "engineer_review"},
		{"seven", "22111", "", "R1", "engineer_review"},
		{"eight", "22211", "", "R1", "repair_candidate"},
		{"zero", "22220", "", "R1", "supplement"},
		{"missing", "22222", "", "R1", "supplement"},
		{"hidden", "22222", "", "R1", "supplement"},
		{"criteria", "22222", "", "R1", "supplement"},
		{"none", "22222", "", "R1", "supplement"},
		{"permission", "22222", "", "R1", "approval_required"},
		{"cross", "22222", "", "R1", "approval_required"},
		{"partial", "22222", "", "R1", "supplement"},
		{"denied", "22222", "", "R1", "deny"},
		{"readonly", "22222", "", "R0", "proposal"},
		{"floor", "22222", "", "R1", "approval_required"},
		{"blocked", "22222", "", "R4", "proposal"},
		{"two", "22222", "", "R2", "repair_candidate"},
		{"observe", "22222", "observe", "R1", "proposal"},
		{"default", "22222", "collaborative", "R1", "proposal"},
		{"controlled", "22222", "controlled_repair", "R1", "approval_required"},
		{"manual", "22222", "", "R1", "approval_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := r
			a := a
			if tc.mode != "" {
				rr.Policy.Mode = tc.mode
			}
			var assessment analysis.Assessment
			total := 0
			for i, f := range []*analysis.Factor{&assessment.CauseOrRequirement, &assessment.Implementation, &assessment.Impact, &assessment.ScopeAndChecks, &assessment.Verification} {
				n := int(tc.scores[i] - '0')
				total += n
				*f = analysis.Factor{Score: int64(n), Reason: "test", EvidenceRefs: []string{ev}}
			}
			if tc.name == "missing" {
				assessment.Impact.EvidenceRefs = []string{}
			}
			out := result{envelope: envelope{"1.0", "rd", "analysis", task, attempt, "42", "1", "1"}, Summary: "fixture", Assessment: assessment, Evidence: []string{ev}, Risk: tc.risk, Repositories: []string{repo}, Changes: []string{"change"}, Checks: []string{"check"}, Criteria: []string{"accept"}}
			if tc.name == "expired" {
				out.Evidence = []string{expired}
				for _, f := range factors(&out.Assessment) {
					f.EvidenceRefs = []string{expired}
				}
			}
			if tc.name == "criteria" {
				out.Criteria = nil
			}
			if tc.name == "none" {
				out.Repositories = []string{}
			}
			if tc.name == "cross" || tc.name == "partial" {
				out.Repositories = append(out.Repositories, other)
			}
			a.Result, _ = json.Marshal(out)
			s := Service{
				Select: func(context.Context, pgx.Tx, analysis.Run) ([]string, error) {
					if tc.name == "denied" {
						return nil, nil
					}
					return []string{repo, other}, nil
				},
				Visible: func(context.Context, pgx.Tx, analysis.Run, string) (bool, error) { return tc.name != "hidden", nil },
				Inspect: func(_ context.Context, _ pgx.Tx, _ analysis.Run, _ agent.Task, x string, _ int64) (Scope, error) {
					return Scope{Risk: "R0", BaseCommit: strings.Repeat("a", 40), Paths: []string{"src/pkg/file.go"}, CanModify: x != other || tc.name != "partial", Preauthorized: tc.name != "manual", PermissionChange: tc.name == "permission"}, nil
				},
			}
			rollback := errors.New("fixture rollback")
			err := platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
				if tc.mode != "" {
					// A fresh immutable policy snapshot for each mode.
					rr.PolicyID = id()
					if _, err := tx.Exec(ctx, "update policies set enabled=false where id=$1", policy); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, "insert into policies(id,organization_id,workspace_id,mode,version,max_risk,max_parallel,enabled) values($1,$2,$3,$4,2,2,1,true)", rr.PolicyID, org, ws, tc.mode); err != nil {
						return err
					}
					if _, err := tx.Exec(ctx, "update workflow_runs set policy_id=$1 where id=$2", rr.PolicyID, run); err != nil {
						return err
					}
					rr.PolicyRevision = "2"
					a.Policy = rr.PolicyID

					out.Policy = "2"
					a.Result, _ = json.Marshal(out)
					a.Input = []byte(strings.Replace(string(a.Input), `"policy_revision":"1"`, `"policy_revision":"2"`, 1))

					a.Task = id()

					out.Task = a.Task
					a.Result, _ = json.Marshal(out)
					a.Input = []byte(strings.Replace(string(a.Input), task, a.Task, 1))
					if _, err := tx.Exec(ctx, "insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'rd',$5,$6,'op2','digest',$7,'completed',now())", a.Task, org, ws, work, version, a.Policy, a.Input); err != nil {
						return err
					}
				}
				if tc.name == "mixed" {
					if _, err := tx.Exec(ctx, "insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules) values($1,$2,$3,$4,1,'modify','private/**','deny',0,'{}')", id(), org, ws, repo); err != nil {
						return err
					}
				}
				if tc.name == "floor" {
					if _, err := tx.Exec(ctx, "insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules) values($1,$2,$3,$4,1,'modify','src/a','allow',3,'{}')", id(), org, ws, repo); err != nil {
						return err
					}
				}
				if _, err := tx.Exec(ctx, `insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,lease_token,state,started_at,ended_at,output)
 values($1,$2,$3,$4,1,$5,1,'completed',now(),now(),$6)`, attempt, org, ws, a.Task, def, a.Result); err != nil {
					return err
				}
				if tc.name == "tampered" {
					out.Summary = "changed"
					a.Result, _ = json.Marshal(out)
				}
				d, p, err := s.RecordRD(ctx, tx, rr, a)
				if tc.name == "tampered" && errors.Is(err, pgx.ErrNoRows) {
					return rollback
				}
				if tc.want == "deny" && errors.Is(err, agent.ErrDenied) {
					return rollback
				}
				if err != nil {
					return err
				}
				if d.Decision != tc.want || d.Total != int64(total) {
					t.Fatalf("%+v", d)
				}
				if (tc.name == "permission" || tc.name == "floor") && (d.Risk != "R3" || !d.IndependentReview) {
					t.Fatal(d)
				}
				want := 0
				if tc.want == "approval_required" || tc.want == "repair_candidate" {
					want = len(out.Repositories)
				}
				if (p != nil) != (want > 0) {
					t.Fatal(p)
				}
				if p != nil {
					var digest string
					if err := tx.QueryRow(ctx, "select digest from repair_plans where run_id=$1 and id=$2 and version=1", run, p.PlanID).Scan(&digest); err != nil {
						return err
					}
					got, err := Digest(rr, d.Risk, *p)
					if err != nil || got != digest || got != p.Digest {
						t.Fatal("digest mismatch")
					}
					p.Targets[0].RuleVersion++
					changed, err := Digest(rr, d.Risk, *p)
					if err != nil || changed == digest {
						t.Fatal("rule version not bound")
					}
				}
				var n, links, approvals, count int
				if err = tx.QueryRow(ctx, "select (select count(*) from assessments),(select count(*) from assessment_evidence),(select count(*) from repair_approvals),(select count(*) from repair_targets)").Scan(&n, &links, &approvals, &count); err != nil {
					return err
				}
				expected := 5
				if tc.name == "hidden" || tc.name == "expired" {
					expected = 0
				}
				if tc.name == "missing" {
					expected = 4
				}
				if n != 5 || links != expected || approvals != 0 || count != want {
					t.Fatal(n, links, approvals, count)
				}
				return rollback
			})
			if err != rollback {
				t.Fatal(err)
			}
		})
	}
}

func TestPaths(t *testing.T) {
	for _, tc := range []struct {
		pattern, file string
		ok            bool
	}{
		{"src/**/a*.go", "src/a.go", true},
		{"src/**/a*.go", "src/pkg/a.go", true},
		{"src/*", "src/pkg/a.go", false},
		{"**", "../outside", false},
		{"**", "/absolute", false},
		{"**", "src/**", false},
	} {
		if covered([]string{tc.pattern}, tc.file) != tc.ok {
			t.Error(tc)
		}
	}
}

func TestAutoLimits(t *testing.T) {
	p := analysis.Policy{Mode: "autonomous_repair", AutoScore: 9, MaxRisk: 1}
	for _, tc := range []struct {
		score      int64
		risk, want string
	}{
		{8, "R1", "approval_required"}, {9, "R2", "approval_required"}, {9, "R1", "repair_candidate"},
	} {
		d := analysis.RD{Risk: tc.risk, Total: tc.score, Repositories: []string{"one"}, ProposedChanges: []string{"change"}, VerificationPlan: []string{"verify"}, AcceptanceCriteria: []string{"accept"}}
		decide(&d, p, true)
		if d.Decision != tc.want {
			t.Error(tc)
		}
	}
}

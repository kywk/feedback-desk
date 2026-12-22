package repair

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/workflow"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestT20(t *testing.T) {
	if os.Getenv("T20_FRESH") == "" {
		t.Skip("isolated Flyway database only")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T20_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" {
		t.Fatal("requires local fixture")
	}

	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("requires fresh database")
	}
	for _, scenario := range []string{"pass", "multi", "drift", "limit", "revoked", "unknown", "cancel", "takeover", "scope"} {
		t.Run(scenario, func(t *testing.T) {
			tx, e := p.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback(ctx)
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, e := tx.Exec(ctx, sql, args...); e != nil {
					t.Fatal(e)
				}
			}
			newID := func() string { return uuid.Must(uuid.NewV7()).String() }
			org, ws := newID(), newID()
			exec("insert into organizations(id,slug,name,state) values($1,$2,'demo','active')", org, id())
			exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true)", org, ws)
			exec("select set_config('app.user_id',$1,true)", newID())
			exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
			user, om, wm := newID(), newID(), newID()
			exec("select set_config('app.user_id',$1,true)", user)
			exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", user)
			exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
			seed := func(table, cols, values string, args ...any) {
				t.Helper()
				exec("insert into "+table+"(id,organization_id,workspace_id,"+cols+") values($1,$2,$3,"+values+")", append([]any{args[0], org, ws}, args[1:]...)...)
			}
			seed("workspace_members", "member_id,state", "$4,'active'", wm, om)
			seed("member_roles", "member_id,role", "$4,'reviewer'", newID(), wm)
			seed("member_roles", "member_id,role", "$4,'developer'", newID(), wm)
			binding, tid, version, pol, run, work, task, aid, ev := newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID()
			seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", "'builtin','builtin','manual','{}','{read}',now(),1", binding)
			seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", "$4,'builtin','a','a','a','open','repair','active',1", tid, binding)
			seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", "$4,1,'s1','digest','test','','{}','{}'", version, tid)
			seed("policies", "mode,version,max_risk,max_parallel,enabled,token_budget,cost_limit", "'autonomous_repair',1,2,1,true,200,1", pol)
			seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','paused'", run, tid, version, pol)
			seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch", "$4,'analysis','test','completed',1,now(),1,1,1", work, run)
			seed("agent_tasks", "work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline", "$4,'rd',$5,$6,'op','digest','{}','completed',now()", task, work, version, pol)
			seed("analyses", "run_id,task_id,classification,summary,findings,risk,route", `$4,$5,'bug','demo','{"decision":"approval_required"}',2,'analysis'`, aid, run, task)
			seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility", "$4,'test','fixture','i1','digest','internal'", ev, tid)
			for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
				f := newID()
				seed("assessments", "analysis_id,factor,score,reason", "$4,$5,2,'test'", f, aid, name)
				seed("assessment_evidence", "assessment_id,evidence_id", "$4,$5", newID(), f, ev)
			}
			r := analysis.Run{RunID: run, PolicyID: pol, InputRevision: "i1", PolicyRevision: "1"}
			r.Job.Version = version
			plan := analysis.Plan{PlanID: newID(), PlanRevision: "1", Scope: "scope", Strategy: "strategy", Acceptance: "accept", Verification: "verify"}
			n := 1
			if scenario == "multi" || scenario == "drift" {
				n = 2
			}
			for i := range n {
				repo := newID()
				seed("repositories", "name,mode,locator,base_branch,purpose,stack", "$4,'local','/synthetic','main','test','{}'", repo, fmt.Sprint(i))
				for _, op := range []string{"read", "modify"} {
					seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", "$4,1,$5,'src/**','allow',0,'{}'", newID(), repo, op)
				}
				plan.Targets = append(plan.Targets, analysis.Target{RepositoryID: repo, BaseCommit: strings.Repeat("a", 40), AllowedPaths: []string{"src/a"}, RuleVersion: 1, DeployOrder: int64(i)})
			}
			plan.Digest, e = policy.Digest(r, "R2", plan)
			if e != nil {
				t.Fatal(e)
			}
			seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", "$4,1,$5,2,'scope','strategy','accept','verify'", plan.PlanID, run, plan.Digest)
			for _, x := range plan.Targets {
				target := newID()
				seed("repair_targets", "plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version", "$4,$5,repeat('a',40),'{src/a}',$6,1", target, plan.PlanID, x.RepositoryID, x.DeployOrder)
				seed("repair_approvals", "target_id,ticket_version_id,reviewer_id,decision,plan_digest,policy_id,reason", "$4,$5,$6,'approve',$7,$8,'ok'", newID(), target, version, wm, plan.Digest, pol)
			}
			conn, grant, provider, instruction, def := newID(), newID(), newID(), newID(), newID()
			exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','demo','synthetic','fake',true,'healthy')", conn, org)
			seed("connection_grants", "connection_id,resource_ref,actions", "$4,'fake','{invoke}'", grant, conn)
			seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", "$4,'managed',true,'responses','{}'", provider, grant)
			seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", "'rd',1,'test','{}','{read,modify}','{}'", instruction)
			seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", "$4,'rd','demo',1,'fake','{text,read,modify}','{}',$5", def, provider, instruction)
			seed("role_routes", "role,priority,definition_id,enabled", "'rd',1,$4,true", id(), def)
			fake := &fixture{scenario: scenario}
			for range 3 {
				d, r := id(), id()
				for key, b := range map[string]string{d: "diff", r: "report"} {
					seed("objects", "bucket,object_key,digest,mime,filename,bytes,state", "'test',$4,$5,'text/plain','file',$6,'available'", key, id(), hash([]byte(b)), len(b))
				}
				fake.objects = append(fake.objects, [2]string{d, r})
			}
			if e = tx.Commit(ctx); e != nil {
				t.Fatal(e)
			}
			q := queue.Store{Scope: source.Scope{Pool: p, Org: org, Workspace: ws, User: user}, TTL: time.Minute, MaxAttempts: 3, Limit: 1}
			if scenario == "takeover" {
				fake.takeover = func() error {
					return q.Within(ctx, func(tx pgx.Tx) error {
						if err := queue.StopVersion(ctx, tx, version, "takeover"); err != nil {
							return err
						}
						_, err := tx.Exec(ctx, "update tickets set phase='handoff',control='manual_takeover' where id=$1", tid)
						return err
					})
				}
			}
			s := Store{Queue: q, Agents: agent.Store{DB: p, Auth: fake}, Executor: fake, Runner: fake, Sandbox: fake,
				Approval: workflow.Reviews{Inspect: func(context.Context, pgx.Tx, analysis.Run, analysis.Target) (string, bool, error) {
					return strings.Repeat("a", 40), true, nil
				}},
				Fetch: func(context.Context, Key) (Evidence, error) {
					bases := map[string]string{}
					for _, x := range plan.Targets {
						bases[x.RepositoryID] = x.BaseCommit
					}
					if scenario == "drift" {
						bases[plan.Targets[1].RepositoryID] = "changed"
					}
					return Evidence{"s1", bases, func(_ context.Context, _ pgx.Tx, _ platform.Scope, reviewer string, x Execution) error {
						if reviewer != user || x.ApprovalID == "" || x.BaseBranch != "main" {
							return ErrStopped
						}
						if scenario == "revoked" && fake.revoked.Load() {
							return ErrStopped
						}
						return nil
					}}, nil
				},
				Route: func(context.Context, pgx.Tx, Execution) (RD, error) {
					return RD{Route: agent.Route{Definition: def, Source: "managed", Protocol: "responses"}, InstructionRevision: "1", Summary: "fixture", Currency: "USD", Tokens: 100, Cost: 100, Deadline: time.Now().Add(time.Hour)}, nil
				}}
			k := Key{tid, run, plan.PlanID, plan.Digest}
			err := s.Start(ctx, k)
			if scenario == "drift" {
				if !errors.Is(err, ErrStopped) || !errors.Is(s.Invalidate(ctx, k), stale) {
					t.Fatal(err)
				}
			} else {
				if err != nil {
					t.Fatal("start", err)
				}
				j, err := q.Claim(ctx, "test")
				if err != nil {
					t.Fatal("claim", err)
				}
				fake.lease = j.Token
				err = s.Process(ctx, j)
				if scenario == "pass" || scenario == "multi" {
					if err != nil {
						t.Fatal("process", err)
					}
					review, err := q.Claim(ctx, "test")
					if err != nil || review.Stage != "review" {
						t.Fatal(review, err)
					}
					evidence, _ := s.Fetch(ctx, k)
					if err = q.Within(ctx, func(tx pgx.Tx) error {
						items, err := s.CheckReview(ctx, tx, k, evidence, review)
						if err != nil {
							return err
						}
						if len(items) != n {
							return ErrStopped
						}
						for i, item := range items {
							if item.Target.RepositoryID != plan.Targets[i].RepositoryID || item.TaskID == "" || item.Request.Number != 3 || item.Output.Status != "passed" || item.DiffID == "" || item.ReportID == "" || i > 0 && items[i-1].TaskID == item.TaskID {
								return ErrStopped
							}
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				} else if err == nil {
					t.Fatal("expected stop")
				} else {
					t.Log("stop", err)
				}
			}
			err = q.Within(ctx, func(tx pgx.Tx) error {
				if scenario == "cancel" {
					var ok bool
					if err := tx.QueryRow(ctx, "select true from agent_attempts where state='cancelled' and ended_at is not null").Scan(&ok); err != nil {
						return err
					}
				}
				var phase, control string
				var attempts, tasks, pending int
				err := tx.QueryRow(ctx, `select phase,control,(select count(*) from repair_attempts),(select count(*) from repair_tasks),
 (select count(*) from repair_tasks where state='reconciling') from tickets where id=$1`, tid).Scan(&phase, &control, &attempts, &tasks, &pending)
				if err != nil {
					return err
				}
				wantPhase, wantControl := "handoff", "blocked"
				if scenario == "pass" || scenario == "multi" {
					wantPhase, wantControl = "review", "active"
				}
				if scenario == "takeover" {
					wantControl = "manual_takeover"
				}
				want := map[string]int{"pass": 3, "multi": 6, "limit": 3}[scenario]
				if attempts != want || phase != wantPhase || control != wantControl ||
					scenario == "multi" && tasks != 2 || scenario == "drift" && tasks != 0 || (scenario == "unknown" || scenario == "revoked" || scenario == "takeover" || scenario == "scope") && pending != 1 {
					t.Errorf("phase=%s control=%s attempts=%d tasks=%d reconciling=%d", phase, control, attempts, tasks, pending)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

type fixture struct {
	deadline time.Time
	takeover func() error
	scenario string
	objects  [][2]string
	lease    int64
	revoked  atomic.Bool
}

func (f *fixture) Plan(context.Context, pgx.Tx, platform.Scope, agent.Request, agent.Route, int64) (string, error) {
	return "fixture", nil
}
func (f *fixture) Authorize(ctx context.Context, tx pgx.Tx, _ platform.Scope, t agent.Task, event agent.Event) (agent.Grant, error) {
	if event.Action == "dispatch" {
		// Both targets share the first repair.begin and the PostgreSQL clock.
		var begin, now time.Time
		if err := tx.QueryRow(ctx, `select min(e.created_at), clock_timestamp()
 from workflow_events e join work_items w on w.run_id=e.run_id
 where w.id=$1 and e.stage='repair' and e.reason='repair.begin'`, t.Work).Scan(&begin, &now); err != nil {
			return agent.Grant{}, err
		}
		if now.Before(begin) || !t.Deadline.After(now) || t.Deadline.After(begin.Add(30*time.Minute)) {
			return agent.Grant{}, fmt.Errorf("RD deadline outside repair window: %w", ErrStopped)
		}
		f.deadline = t.Deadline
	}
	var in struct{ Repositories []string }
	if json.Unmarshal(t.Input, &in) != nil || len(in.Repositories) != 1 {
		return agent.Grant{}, ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Approval: true, Recovery: true, Digest: "fixture", References: []string{"patch"}, Capabilities: []string{"text", "read", "modify"}, Repositories: map[string][]string{in.Repositories[0]: {"read", "modify"}}}, nil
}
func (f *fixture) Verify(context.Context, pgx.Tx, agent.Task, agent.Event) error { return nil }
func (f *fixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	if f.scenario == "cancel" {
		return agent.Event{}, ErrStopped
	}
	var m map[string]any
	if err := json.Unmarshal(a.Input, &m); err != nil {
		return agent.Event{}, err
	}
	if m["role"] != "rd" || m["stage"] != "repair" || m["approval_ref"] == nil || f.deadline.IsZero() || !a.Deadline.Equal(f.deadline) {
		return agent.Event{}, ErrStopped
	}
	delete(m, "ticket_ref")
	delete(m, "approval_ref")
	factors := map[string]any{}
	for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
		factors[name] = map[string]any{"score": 2, "reason": "test", "evidence_refs": []string{}}
	}
	m["assessment"], m["risk_level"], m["verification_plan"], m["proposed_changes"], m["diff_refs"] = factors, "R2", []string{"unit"}, []string{"test"}, []string{"patch"}
	b, err := json.Marshal(m)
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "fixture", Context: "demo", Proof: "ok", Result: b}, err
}
func (f *fixture) Lookup(context.Context, agent.Handle) (agent.Event, error) {
	return agent.Event{}, ErrStopped
}
func (f *fixture) Cancel(_ context.Context, h agent.Handle) (agent.Event, error) {
	return agent.Event{Action: "cancelled", Lease: f.lease, Attempt: h.Attempt, External: "fixture", Context: "demo", Proof: "ok", Stop: "stop", Release: "release"}, nil
}
func (f *fixture) Stage(_ context.Context, _ Execution, refs []string) (string, []string, error) {
	if len(refs) != 1 || refs[0] != "patch" {
		return "", nil, ErrStopped
	}
	return hash([]byte("patch")), []string{"unit"}, nil
}
func (f *fixture) Run(_ context.Context, r Request) (Output, error) {
	if f.takeover != nil {
		if err := f.takeover(); err != nil {
			return Output{}, err
		}
	}
	if f.scenario == "revoked" {
		f.revoked.Store(true)
	}
	if r.Number > 3 || r.Network != "none" {
		return Output{}, ErrStopped
	}
	o := Output{Version: "1", AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "passed", ChangedPaths: []string{"src/a"}, DiffDigest: hash([]byte("diff")), ReportDigest: hash([]byte("report")), PassedChecks: r.Checks, Reclaimed: true}
	if r.Number < 3 || f.scenario == "limit" {
		o.Status = "failed"
		o.PassedChecks = []string{}
	}
	if f.scenario == "scope" {
		o.ChangedPaths = []string{"src/other"}
	}
	return o, nil
}
func (f *fixture) Inspect(_ context.Context, x Execution) (Proof, error) {
	r := x.Request
	ids := f.objects[r.Number-1]
	p := Proof{Attempt: r.AttemptID, Base: r.BaseCommit, Patch: r.PatchDigest, DiffID: ids[0], ReportID: ids[1], Diff: []byte("diff"), Report: []byte("report"), Changed: []string{"src/a"}, Passed: r.Checks, Reclaimed: f.scenario != "unknown", OriginalIntact: true, NoSideEffects: true, ChecksIntact: true}
	if r.Number < 3 || f.scenario == "limit" {
		p.TestFailed = true
		p.Passed = []string{}
	}
	if f.scenario == "scope" {
		p.Changed = []string{"src/other"}
	}
	return p, nil
}

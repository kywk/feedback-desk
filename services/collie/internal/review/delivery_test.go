package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/queue"
	"collie/internal/repair"
	"collie/internal/source"
	"collie/internal/workflow"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestT21Delivery(t *testing.T) {
	if os.Getenv("T21_FRESH") == "" {
		t.Skip("isolated Flyway database only")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T21_URL"))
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
	for _, mode := range []string{"disconnect", "blocked", "changes_requested", "finding", "self", "tamper", "missing", "deny"} {
		t.Run(mode, func(t *testing.T) {
			risk := 3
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
			seed("policies", "mode,version,max_risk,max_parallel,enabled,token_budget,cost_limit", "'autonomous_repair',1,3,1,true,200,1", pol)
			seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", "$4,$5,$6,1,'test','paused'", run, tid, version, pol)
			seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch", "$4,'analysis','test','completed',1,now(),1,1,1", work, run)
			seed("agent_tasks", "work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline", "$4,'rd',$5,$6,'op','digest','{}','completed',now()", task, work, version, pol)
			seed("analyses", "run_id,task_id,classification,summary,findings,risk,route", `$4,$5,'bug','demo','{"decision":"approval_required"}',$6,'analysis'`, aid, run, task, risk)
			seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility", "$4,'test','rdFixture','i1','digest','internal'", ev, tid)
			for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
				f := newID()
				seed("assessments", "analysis_id,factor,score,reason", "$4,$5,2,'test'", f, aid, name)
				seed("assessment_evidence", "assessment_id,evidence_id", "$4,$5", newID(), f, ev)
			}
			r := analysis.Run{RunID: run, PolicyID: pol, InputRevision: "i1", PolicyRevision: "1"}
			r.Job.Version = version
			plan := analysis.Plan{PlanID: newID(), PlanRevision: "1", Scope: "scope", Strategy: "strategy", Acceptance: "accept", Verification: "verify"}

			gc := id()
			exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'git','git','synthetic','rdFixture',true,'healthy')", gc, org)
			for i := range 2 {
				grant := id()
				seed("connection_grants", "connection_id,resource_ref,actions", "$4,$5,'{read,push,merge_request}'", grant, gc, fmt.Sprint(i))
				repo := newID()
				seed("repositories", "name,mode,locator,base_branch,purpose,stack,grant_id", "$4,'remote','https://synthetic.invalid/test','main','test','{}',$5", repo, fmt.Sprint(i), grant)
				for _, op := range []string{"read", "modify", "commit", "mr"} {
					pattern := "src/**"
					seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", "$4,1,$5,$6,'allow',0,'{}'", newID(), repo, op, pattern)
				}
				plan.Targets = append(plan.Targets, analysis.Target{RepositoryID: repo, BaseCommit: strings.Repeat("a", 40), AllowedPaths: []string{"src/a"}, RuleVersion: 1, DeployOrder: int64(i)})
			}
			plan.Digest, e = policy.Digest(r, fmt.Sprintf("R%d", risk), plan)
			if e != nil {
				t.Fatal(e)
			}
			seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", "$4,1,$5,$6,'scope','strategy','accept','verify'", plan.PlanID, run, plan.Digest, risk)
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

			rev, ins := id(), id()
			seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", "'reviewer',1,'review','{}','{}','{}'", ins)
			seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", "$4,'reviewer','review',1,'independent','{text}','{}',$5", rev, provider, ins)
			seed("role_routes", "role,priority,definition_id,enabled", "'reviewer',1,$4,true", id(), rev)
			fake := &rdFixture{}
			objects := map[string][]byte{}
			for i := range 2 {
				d, r := id(), id()
				for key, b := range map[string]string{d: fmt.Sprint("diff", i), r: fmt.Sprint("report", i)} {
					objects[key] = []byte(b)
					seed("objects", "bucket,object_key,digest,mime,filename,bytes,state", "'test',$4,$5,'text/plain','file',$6,'available'", key, id(), hash([]byte(b)), len(b))
				}
				fake.objects = append(fake.objects, [2]string{d, r})
			}
			if e = tx.Commit(ctx); e != nil {
				t.Fatal(e)
			}
			q := queue.Store{Scope: source.Scope{Pool: p, Org: org, Workspace: ws, User: user}, TTL: time.Minute, MaxAttempts: 3, Limit: 1}
			s := repair.Store{Queue: q, Agents: agent.Store{DB: p, Auth: fake}, Executor: fake, Runner: fake, Sandbox: fake,
				Approval: workflow.Reviews{Inspect: func(context.Context, pgx.Tx, analysis.Run, analysis.Target) (string, bool, error) {
					return strings.Repeat("a", 40), true, nil
				}},
				Fetch: func(context.Context, repair.Key) (repair.Evidence, error) {
					bases := map[string]string{}
					for _, x := range plan.Targets {
						bases[x.RepositoryID] = x.BaseCommit
					}
					return repair.Evidence{Revision: "s1", Bases: bases, Authorize: func(_ context.Context, _ pgx.Tx, _ platform.Scope, reviewer string, x repair.Execution) error {
						if reviewer != user || x.ApprovalID == "" || x.BaseBranch != "main" {
							return repair.ErrStopped
						}
						return nil
					}}, nil
				},
				Route: func(context.Context, pgx.Tx, repair.Execution) (repair.RD, error) {
					return repair.RD{Route: agent.Route{Definition: def, Source: "managed", Protocol: "responses"}, InstructionRevision: "1", Summary: "rdFixture", Currency: "USD", Tokens: 100, Cost: 100, Deadline: time.Now().Add(time.Hour)}, nil
				}}
			k := repair.Key{Ticket: tid, Run: run, Plan: plan.PlanID, Digest: plan.Digest}
			err := s.Start(ctx, k)
			if err != nil {
				t.Fatal("start", err)
			}
			j, err := q.Claim(ctx, "test")
			if err != nil {
				t.Fatal("claim", err)
			}
			fake.lease = j.Token
			err = s.Process(ctx, j)
			if err != nil {
				t.Fatal("process", err)
			}
			review, err := q.Claim(ctx, "test")
			if err != nil || review.Stage != "review" {
				t.Fatal(review, err)
			}
			f := &reviewFixture{rdFixture: fake, mode: mode}
			fake.lease = review.Token
			s.Executor = f
			s.Agents.Auth = f
			evidence, err := s.Fetch(ctx, k)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "tamper" {
				objects[fake.objects[1][1]] = []byte("changed")
			}
			v := Reviewer{Store: s, Job: review, Key: k, Evidence: evidence, Objects: objects, Authorize: func(_ context.Context, _ pgx.Tx, _ platform.Scope, p repair.Passed, rd agent.Task, ai *agent.Task) (Policy, error) {
				f.verified++
				policy := Policy{Checks: []string{"unit"}, Author: "author", Reviewer: "independent"}
				if p.Target.DeployOrder == 1 {
					if mode == "self" {
						policy.Reviewer = policy.Author
					}
					if mode == "deny" {
						return Policy{}, repair.ErrStopped
					}
				}
				return policy, nil
			}}
			d := repair.Delivery{Store: s, Reviewer: v, Git: gitPort{f}, Authorize: func(ctx context.Context, tx pgx.Tx, items []repair.Passed) (repair.RD, string, error) {
				if len(items) != 2 {
					return repair.RD{}, "", repair.ErrStopped
				}
				rd, _ := s.Route(ctx, tx, items[0].Execution)
				rd.Route.Definition = rev
				rd.Deadline = time.Now().Add(time.Minute)
				return rd, "", nil
			}}
			err = d.ProcessReview(ctx, k, review)
			pass := mode == "disconnect"
			stopped := repair.ErrStopped
			if mode == "missing" {
				stopped = agent.ErrInvalid
			} // R6 rejects incomplete results before Verify.
			if pass {
				if !errors.Is(err, repair.ErrReconciling) || len(f.created) != 1 || f.verified != 2 || f.created[0].RepositoryID != plan.Targets[0].RepositoryID {
					t.Fatal("first", err, f.verified, len(f.created))
				}
				err = d.ProcessReview(ctx, k, review)
				if err != nil || len(f.created) != 2 || f.lookups != 1 || f.verified != 4 || f.created[1].RepositoryID != plan.Targets[1].RepositoryID {
					t.Fatal("resume", err)
				}
			} else if !errors.Is(err, stopped) || len(f.created) != 0 || f.lookups != 0 {
				t.Fatal("stop", err)
			}
			if f.sent != 1 || mode != "missing" && f.verified < 2 {
				t.Fatal(f.sent, f.verified)
			}
			if err = q.Within(ctx, func(tx pgx.Tx) error {
				var phase string
				var decisions, events, members int
				err := tx.QueryRow(ctx, `select phase,(select count(*) from reviews),
 (select count(*) from workflow_events where stage='review' and receipt_id is not null and run_id=$2),
 (select count(distinct e.reason::jsonb->>'repairId') from workflow_events e join agent_attempts a on a.receipt_id=e.receipt_id join reviews r on r.task_id=a.task_id where e.stage='review' and e.run_id=$2)
 from tickets where id=$1`, tid, run).Scan(&phase, &decisions, &events, &members)
				want := 0
				if pass || mode == "blocked" || mode == "changes_requested" || mode == "finding" {
					want = 1
				}
				if phase != map[bool]string{true: "deployment", false: "handoff"}[pass] || decisions != want || events != 2*want || members != events {
					t.Errorf("phase %s decisions %d events %d", phase, decisions, events)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func id() string { return uuid.Must(uuid.NewV7()).String() }

type rdFixture struct {
	deadline time.Time
	objects  [][2]string
	lease    int64
	index    int
}

func (f *rdFixture) Plan(context.Context, pgx.Tx, platform.Scope, agent.Request, agent.Route, int64) (string, error) {
	return "rdFixture", nil
}
func (f *rdFixture) Authorize(ctx context.Context, tx pgx.Tx, _ platform.Scope, t agent.Task, event agent.Event) (agent.Grant, error) {
	if event.Action == "dispatch" {
		// Both targets share the first repair.begin and the PostgreSQL clock.
		var begin, now time.Time
		if err := tx.QueryRow(ctx, `select min(e.created_at), clock_timestamp()
 from workflow_events e join work_items w on w.run_id=e.run_id
 where w.id=$1 and e.stage='repair' and e.reason='repair.begin'`, t.Work).Scan(&begin, &now); err != nil {
			return agent.Grant{}, err
		}
		if !validRDDeadline(begin, now, t.Deadline) {
			return agent.Grant{}, fmt.Errorf("RD deadline outside repair window: %w", repair.ErrStopped)
		}
		f.deadline = t.Deadline
	}
	var in struct{ Repositories []string }
	if json.Unmarshal(t.Input, &in) != nil || len(in.Repositories) != 1 {
		return agent.Grant{}, repair.ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Approval: true, Recovery: true, Digest: "rdFixture", References: []string{"patch"}, Capabilities: []string{"text", "read", "modify"}, Repositories: map[string][]string{in.Repositories[0]: {"read", "modify"}}}, nil
}
func (f *rdFixture) Verify(context.Context, pgx.Tx, agent.Task, agent.Event) error { return nil }
func validRDDeadline(begin, now, deadline time.Time) bool {
	return !now.Before(begin) && deadline.After(now) && !deadline.After(begin.Add(30*time.Minute))
}

func TestRDDeadline(t *testing.T) {
	begin := time.Unix(0, 0)
	now, limit := begin.Add(time.Minute), begin.Add(30*time.Minute)
	if validRDDeadline(begin, now, now) || !validRDDeadline(begin, now, now.Add(time.Microsecond)) ||
		!validRDDeadline(begin, now, limit) || validRDDeadline(begin, now, limit.Add(time.Microsecond)) {
		t.Fatal("RD deadline must be after dispatch and within 30 minutes of repair.begin")
	}
}

func (f *rdFixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	var m map[string]any
	if err := json.Unmarshal(a.Input, &m); err != nil {
		return agent.Event{}, err
	}
	if m["role"] != "rd" || m["stage"] != "repair" || m["approval_ref"] == nil || f.deadline.IsZero() || !a.Deadline.Equal(f.deadline) {
		return agent.Event{}, repair.ErrStopped
	}
	delete(m, "ticket_ref")
	delete(m, "approval_ref")
	factors := map[string]any{}
	for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
		factors[name] = map[string]any{"score": 2, "reason": "test", "evidence_refs": []string{}}
	}
	m["assessment"], m["risk_level"], m["verification_plan"], m["proposed_changes"], m["diff_refs"] = factors, "R2", []string{"unit"}, []string{"test"}, []string{"patch"}
	b, err := json.Marshal(m)
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "rdFixture", Context: "demo", Proof: "ok", Result: b}, err
}
func (f *rdFixture) Lookup(context.Context, agent.Handle) (agent.Event, error) {
	return agent.Event{}, repair.ErrStopped
}
func (f *rdFixture) Cancel(_ context.Context, h agent.Handle) (agent.Event, error) {
	return agent.Event{Action: "cancelled", Lease: f.lease, Attempt: h.Attempt, External: "rdFixture", Context: "demo", Proof: "ok", Stop: "stop", Release: "release"}, nil
}
func (f *rdFixture) Stage(_ context.Context, _ repair.Execution, refs []string) (string, []string, error) {
	if len(refs) != 1 || refs[0] != "patch" {
		return "", nil, repair.ErrStopped
	}
	return hash([]byte("patch")), []string{"unit"}, nil
}
func (f *rdFixture) Run(_ context.Context, r repair.Request) (repair.Output, error) {
	return repair.Output{Version: "1", AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "passed", ChangedPaths: []string{"src/a"}, DiffDigest: hash([]byte(fmt.Sprint("diff", f.index))), ReportDigest: hash([]byte(fmt.Sprint("report", f.index))), PassedChecks: r.Checks, Reclaimed: true}, nil
}
func (f *rdFixture) Inspect(_ context.Context, x repair.Execution) (repair.Proof, error) {
	r := x.Request
	ids := f.objects[f.index]
	p := repair.Proof{Attempt: r.AttemptID, Base: r.BaseCommit, Patch: r.PatchDigest, DiffID: ids[0], ReportID: ids[1], Diff: []byte(fmt.Sprint("diff", f.index)), Report: []byte(fmt.Sprint("report", f.index)), Changed: []string{"src/a"}, Passed: r.Checks, Reclaimed: true, OriginalIntact: true, NoSideEffects: true, ChecksIntact: true}
	f.index++
	return p, nil
}

type reviewFixture struct {
	*rdFixture
	mode                    string
	verified, lookups, sent int
	created                 []repair.Lookup
}

func (f *reviewFixture) Authorize(_ context.Context, _ pgx.Tx, _ platform.Scope, t agent.Task, _ agent.Event) (agent.Grant, error) {
	var in struct {
		Requirement string   `json:"requirement_ref"`
		Diffs       []string `json:"diff_refs"`
		Reports     []string `json:"verification_refs"`
	}
	if json.Unmarshal(t.Input, &in) != nil || in.Requirement != t.Version || len(in.Diffs) != 2 || len(in.Reports) != 2 {
		return agent.Grant{}, repair.ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Recovery: true, Digest: "rdFixture", Capabilities: []string{"text"}, References: append(append(in.Diffs, in.Reports...), in.Requirement)}, nil
}
func (f *reviewFixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	f.sent++
	var m map[string]any
	if err := json.Unmarshal(a.Input, &m); err != nil {
		return agent.Event{}, err
	}
	for _, k := range []string{"requirement_ref", "ticket_ref", "verification_refs"} {
		delete(m, k)
	}
	m["verdict"], m["findings"] = "pass", []string{}
	if f.mode == "blocked" || f.mode == "changes_requested" {
		m["verdict"] = f.mode
	}
	if f.mode == "finding" {
		m["findings"] = []string{"stop"}
	}
	if f.mode == "missing" {
		m["diff_refs"] = m["diff_refs"].([]any)[:1]
	}
	c := "independent"
	b, e := json.Marshal(m)
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "review", Context: c, Proof: "proof", Result: b}, e
}

type gitPort struct{ *reviewFixture }

func (f gitPort) Prepare(_ context.Context, x repair.Execution, o repair.Output) (repair.Lookup, error) {
	return repair.Lookup{RepositoryID: x.Target.RepositoryID, BaseBranch: x.BaseBranch, BaseCommit: o.BaseCommit, Branch: "repair/" + x.RepairID, Commit: strings.Repeat("b", 40)}, nil
}
func (f gitPort) Create(_ context.Context, l repair.Lookup) (repair.Receipt, error) {
	f.created = append(f.created, l)
	if len(f.created) == 1 {
		return repair.Receipt{}, errors.New("disconnect")
	}
	return repair.Receipt{Lookup: l, State: "recorded", MRRef: "mr-2"}, nil
}
func (f gitPort) Lookup(_ context.Context, l repair.Lookup) (repair.Receipt, error) {
	f.lookups++
	if l != f.created[0] {
		return repair.Receipt{}, repair.ErrStopped
	}
	return repair.Receipt{Lookup: l, State: "recorded", MRRef: "mr-1"}, nil
}

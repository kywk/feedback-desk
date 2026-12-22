package repair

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
	"collie/internal/source"
	"collie/internal/workflow"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type lockProbe struct {
	*fixture
	queue queue.Store
}

func (p lockProbe) Authorize(ctx context.Context, tx pgx.Tx, scope platform.Scope, task agent.Task, event agent.Event) (agent.Grant, error) {
	if event.Action == "completed" {
		// Before Apply can lock the lease, a concurrent repair guard must
		// already be fenced at its first row lock, even between heartbeats.
		err := p.queue.Within(ctx, func(other pgx.Tx) error {
			var locked bool
			return other.QueryRow(ctx, "select true from workspaces where id=$1 for update nowait", p.queue.Workspace).Scan(&locked)
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
			return agent.Grant{}, fmt.Errorf("expected workspace lock conflict before Apply authorization, got %v", err)
		}
	}
	return p.fixture.Authorize(ctx, tx, scope, task, event)
}

func TestT21(t *testing.T) {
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
	for _, mode := range []string{"disconnect", "deny", "blocked", "self", "revoke", "R0", "R1", "R3", "R4", "R3waiver", "cancel", "path", "conflict"} {
		t.Run(mode, func(t *testing.T) {
			risk := 2
			if strings.HasPrefix(mode, "R") {
				risk = int(mode[1] - '0')
			}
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
			seed("evidence", "ticket_id,kind,source_ref,revision,digest,visibility", "$4,'test','fixture','i1','digest','internal'", ev, tid)
			for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
				f := newID()
				seed("assessments", "analysis_id,factor,score,reason", "$4,$5,2,'test'", f, aid, name)
				seed("assessment_evidence", "assessment_id,evidence_id", "$4,$5", newID(), f, ev)
			}
			r := analysis.Run{RunID: run, PolicyID: pol, InputRevision: "i1", PolicyRevision: "1"}
			r.Job.Version = version
			plan := analysis.Plan{PlanID: newID(), PlanRevision: "1", Scope: "scope", Strategy: "strategy", Acceptance: "accept", Verification: "verify"}

			gc := id()
			exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'git','git','synthetic','fixture',true,'healthy')", gc, org)
			for i := range 2 {
				grant := id()
				seed("connection_grants", "connection_id,resource_ref,actions", "$4,$5,'{read,push,merge_request}'", grant, gc, fmt.Sprint(i))
				repo := newID()
				seed("repositories", "name,mode,locator,base_branch,purpose,stack,grant_id", "$4,'remote','https://synthetic.invalid/test','main','test','{}',$5", repo, fmt.Sprint(i), grant)
				for _, op := range []string{"read", "modify", "commit", "mr"} {
					pattern := "src/**"
					if mode == "path" && i == 1 && op == "mr" {
						pattern = "other/**"
					}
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
			fake := &fixture{}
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
			s := Store{Queue: q, Agents: agent.Store{DB: p, Auth: fake}, Executor: riskRD{fake, risk}, Runner: fake, Sandbox: fake,
				Approval: workflow.Reviews{Inspect: func(context.Context, pgx.Tx, analysis.Run, analysis.Target) (string, bool, error) {
					return strings.Repeat("a", 40), true, nil
				}},
				Fetch: func(context.Context, Key) (Evidence, error) {
					bases := map[string]string{}
					for _, x := range plan.Targets {
						bases[x.RepositoryID] = x.BaseCommit
					}
					return Evidence{"s1", bases, func(_ context.Context, _ pgx.Tx, _ platform.Scope, reviewer string, x Execution) error {
						if reviewer != user || x.ApprovalID == "" || x.BaseBranch != "main" {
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
			if risk == 0 || risk == 4 {
				if err == nil {
					t.Fatal("prohibited repair")
				}
				return
			}
			if err != nil {
				t.Fatal("start", err)
			}
			j, err := q.Claim(ctx, "test")
			if err != nil {
				t.Fatal("claim", err)
			}
			fake.lease = j.Token
			if mode == "disconnect" {
				s.Agents.Auth = lockProbe{fake, q}
			}
			err = s.Process(ctx, j)
			if err != nil {
				t.Fatal("process", err)
			}
			review, err := q.Claim(ctx, "test")
			if err != nil || review.Stage != "review" {
				t.Fatal(review, err)
			}
			f := &reviewFixture{fixture: fake, mode: mode}
			fake.lease = review.Token
			s.Executor = f
			s.Agents.Auth = f
			d := Delivery{Store: s, Reviewer: reviewPort{f}, Git: gitPort{f}, Authorize: func(ctx context.Context, tx pgx.Tx, items []Passed) (RD, string, error) {
				if len(items) != 2 {
					return RD{}, "", ErrStopped
				}
				rd, _ := s.Route(ctx, tx, items[0].Execution)
				rd.Route.Definition = rev
				rd.Deadline = time.Now().Add(time.Minute)
				if mode == "R1" || mode == "R3waiver" {
					return rd, "policy-1", nil
				}
				return rd, "", nil
			}}
			revoke := func() {
				if e := q.Within(ctx, func(tx pgx.Tx) error {
					_, e := tx.Exec(ctx, `update connection_grants set revoked_at=now() where id=(select grant_id from repositories where id=$1)`, plan.Targets[1].RepositoryID)
					return e
				}); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "deny" {
				revoke()
			}
			err = d.ProcessReview(ctx, k, review)
			success := mode == "disconnect" || mode == "R1" || mode == "R3"
			reviews := 1
			if mode == "R1" {
				reviews = 0
			}
			if success || mode == "revoke" || mode == "conflict" {
				if !errors.Is(err, ErrReconciling) || len(f.created) != 1 || f.verified != 2*reviews || f.created[0].RepositoryID != plan.Targets[0].RepositoryID {
					t.Fatal("lost", err, f.verified, len(f.created))
				}
				if mode == "revoke" {
					revoke()
				}
				err = d.ProcessReview(ctx, k, review)
			}
			if success {
				if err != nil || len(f.created) != 2 || f.lookups != 1 || f.sent != reviews || f.created[1].RepositoryID != plan.Targets[1].RepositoryID {
					t.Fatal("resume", err, len(f.created), f.lookups, f.sent)
				}
			} else if mode == "conflict" {
				if !errors.Is(err, ErrReconciling) || f.lookups != 1 || len(f.created) != 1 {
					t.Fatal("conflicting lookup", err)
				}
				if err = s.Stop(ctx, k, review); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || f.lookups != 0 || mode != "revoke" && len(f.created) != 0 || mode == "revoke" && len(f.created) != 1 {
				t.Fatal("stop", err)
			}
			if err = q.Within(ctx, func(tx pgx.Tx) error {
				if mode == "cancel" {
					var ok bool
					if e := tx.QueryRow(ctx, "select state='cancelled' from agent_tasks where work_id=$1", review.ID).Scan(&ok); e != nil || !ok {
						t.Errorf("review cancellation %v", e)
					}
				}
				var phase string
				var count, recorded int
				if err := tx.QueryRow(ctx, `select phase,(select count(*) from reviews),(select count(*) from repair_tasks h join operation_receipts o on o.id=h.receipt_id join outbox_events b on b.event_key=o.operation_key where b.delivered_at is not null and o.state='recorded' and h.state='completed' and h.mr_ref=o.external_ref) from tickets where id=$1`, tid).Scan(&phase, &count, &recorded); err != nil {
					return err
				}
				if success && (phase != "deployment" || recorded != 2 || count != reviews) || !success && (phase != "handoff" || recorded != 0) || mode == "blocked" && count != 1 {
					t.Errorf("phase %s reviews %d recorded %d", phase, count, recorded)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type reviewFixture struct {
	*fixture
	mode                    string
	verified, lookups, sent int
	created                 []Lookup
}

func (f *reviewFixture) Authorize(_ context.Context, _ pgx.Tx, _ platform.Scope, t agent.Task, _ agent.Event) (agent.Grant, error) {
	var in struct {
		Requirement string   `json:"requirement_ref"`
		Diffs       []string `json:"diff_refs"`
		Reports     []string `json:"verification_refs"`
	}
	if json.Unmarshal(t.Input, &in) != nil || in.Requirement != t.Version || len(in.Diffs) == 0 || len(in.Reports) == 0 {
		return agent.Grant{}, ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Recovery: true, Digest: "fixture", Capabilities: []string{"text"}, References: append(append(in.Diffs, in.Reports...), in.Requirement)}, nil
}
func (f *reviewFixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
	f.sent++
	if f.mode == "cancel" {
		return agent.Event{}, ErrStopped
	}
	var m map[string]any
	if err := json.Unmarshal(a.Input, &m); err != nil {
		return agent.Event{}, err
	}
	for _, k := range []string{"requirement_ref", "ticket_ref", "verification_refs"} {
		delete(m, k)
	}
	m["verdict"], m["findings"] = "pass", []string{}
	if f.mode == "blocked" {
		m["verdict"] = "blocked"
	}
	c := "independent"
	if f.mode == "self" {
		c = "demo"
	}
	b, e := json.Marshal(m)
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "review", Context: c, Proof: "proof", Result: b}, e
}

type reviewPort struct{ *reviewFixture }

func (f reviewPort) Verify(_ context.Context, _ pgx.Tx, _ platform.Scope, x Execution, o Output, v Review) error {
	if v.RepairID != x.RepairID || v.TaskID == x.TaskID || v.AttemptID != o.AttemptID || v.DiffDigest != o.DiffDigest || v.ReportDigest != o.ReportDigest {
		return ErrStopped
	}
	f.verified++
	return nil
}

type gitPort struct{ *reviewFixture }

func (f gitPort) Prepare(_ context.Context, x Execution, o Output) (Lookup, error) {
	return Lookup{RepositoryID: x.Target.RepositoryID, BaseBranch: x.BaseBranch, BaseCommit: o.BaseCommit, Branch: "repair/" + x.RepairID, Commit: strings.Repeat("b", 40)}, nil
}
func (f gitPort) Create(_ context.Context, l Lookup) (Receipt, error) {
	f.created = append(f.created, l)
	if len(f.created) == 1 {
		return Receipt{}, errors.New("disconnect")
	}
	return Receipt{l, "recorded", "mr-2"}, nil
}
func (f gitPort) Lookup(_ context.Context, l Lookup) (Receipt, error) {
	f.lookups++
	if l != f.created[0] {
		return Receipt{}, ErrStopped
	}
	if f.mode == "conflict" {
		l.Commit = strings.Repeat("c", 40)
	}
	return Receipt{l, "recorded", "mr-1"}, nil
}

type riskRD struct {
	*fixture
	risk int
}

func (f riskRD) Send(ctx context.Context, a agent.Assignment) (agent.Event, error) {
	ev, err := f.fixture.Send(ctx, a)
	if err == nil && f.risk == 1 {
		ev.Result = []byte(strings.Replace(string(ev.Result), `"R2"`, `"R1"`, 1))
	}
	return ev, err
}

func TestT21Receipt(t *testing.T) {
	l := Lookup{OperationID: id()}
	for _, v := range []Receipt{{l, "recorded", ""}, {l, "recorded", "https://synthetic.invalid"}, {l, "accepted", "mr-1"}, {l, "failed", "mr-2"}, {Lookup{}, "recorded", "mr-1"}, {l, "unknown", ""}} {
		if validReceipt(l, v) {
			t.Errorf("invalid receipt accepted: %v", v)
		}
	}
}

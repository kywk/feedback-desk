package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/policy"
	"collie/internal/queue"
	"collie/internal/repair"
	"collie/internal/repairobjects"
	sources "collie/internal/source"
	"collie/internal/workflow"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestGitWorker(t *testing.T) {
	if os.Getenv("T21_GIT_FRESH") == "" {
		t.Skip("isolated Flyway database only")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T21_GIT_URL"))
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
	risk := 2
	mode := "drop"
	labs := make([]*lab, 2)
	projects := map[string]Project{}
	snapshots := map[string]Snapshot{}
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
	exec("insert into organizations(id,slug,name,state) values($1,$2,'demo','active')", org, uuid.Must(uuid.NewV7()).String())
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

	for i := range 2 {
		d, lab := fixture(t, mode)
		mode = "ok"
		labs[i] = lab
		snap, err := d.snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		gc, grant, repo := newID(), newID(), newID()
		instance := fmt.Sprint("fixture", i)
		projects[repo] = Project{repair.GitDestination{Instance: instance, Origin: d.b.Origin, ProjectPath: d.b.ProjectPath, ProjectID: 7}, d.token, d.roots}
		snapshots[repo] = snap
		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'git',$3,$4,$3,true,'healthy')", gc, org, instance, d.b.Origin)
		seed("connection_grants", "connection_id,resource_ref,actions", "$4,'group/demo','{read,push,merge_request}'", grant, gc)
		seed("repositories", "name,mode,locator,base_branch,purpose,stack,grant_id", "$4,'remote',$5,'main','test','{}',$6", repo, instance, d.b.Origin+"/group/demo", grant)
		for _, op := range []string{"read", "modify", "commit", "mr"} {
			seed("repository_rules", "repo_id,version,action,path_pattern,effect,risk_floor,match_rules", "$4,1,$5,'src/**','allow',0,'{}'", newID(), repo, op)
		}
		plan.Targets = append(plan.Targets, analysis.Target{RepositoryID: repo, BaseCommit: d.o.BaseCommit, AllowedPaths: []string{"src/filter.go"}, RuleVersion: 1, DeployOrder: int64(i)})
	}
	plan.Digest, e = policy.Digest(r, fmt.Sprintf("R%d", risk), plan)
	if e != nil {
		t.Fatal(e)
	}
	seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", "$4,1,$5,$6,'scope','strategy','accept','verify'", plan.PlanID, run, plan.Digest, risk)
	for _, x := range plan.Targets {
		target := newID()
		seed("repair_targets", "plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version", "$4,$5,$7,'{src/filter.go}',$6,1", target, plan.PlanID, x.RepositoryID, x.DeployOrder, x.BaseCommit)
		seed("repair_approvals", "target_id,ticket_version_id,reviewer_id,decision,plan_digest,policy_id,reason", "$4,$5,$6,'approve',$7,$8,'ok'", newID(), target, version, wm, plan.Digest, pol)
	}
	conn, grant, provider, instruction, def := newID(), newID(), newID(), newID(), newID()
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','demo','synthetic','fake',true,'healthy')", conn, org)
	seed("connection_grants", "connection_id,resource_ref,actions", "$4,'fake','{invoke}'", grant, conn)
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", "$4,'managed',true,'responses','{}'", provider, grant)
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", "'rd',1,'test','{}','{read,modify}','{}'", instruction)
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", "$4,'rd','demo',1,'fake','{text,read,modify}','{}',$5", def, provider, instruction)
	seed("role_routes", "role,priority,definition_id,enabled", "'rd',1,$4,true", uuid.Must(uuid.NewV7()).String(), def)

	rev, ins := uuid.Must(uuid.NewV7()).String(), uuid.Must(uuid.NewV7()).String()
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", "'reviewer',1,'review','{}','{}','{}'", ins)
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", "$4,'reviewer','review',1,'independent','{text}','{}',$5", rev, provider, ins)
	seed("role_routes", "role,priority,definition_id,enabled", "'reviewer',1,$4,true", uuid.Must(uuid.NewV7()).String(), rev)

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || os.Chmod(root, 0700) != nil {
		t.Fatal("root")
	}
	// Restore only this fixture's immutable directories before TempDir cleanup.
	t.Cleanup(func() {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				return os.Chmod(path, 0700)
			}
			return err
		})
		if err != nil {
			t.Error(err)
		}
	})
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	q := queue.Store{Scope: sources.Scope{Pool: p, Org: org, Workspace: ws, User: user}, TTL: time.Minute, MaxAttempts: 3, Limit: 1}

	objects, err := repairobjects.New(q.Scope, root)
	if err != nil {
		t.Fatal(err)
	}
	fake := &workerFixture{root: root, snapshots: snapshots, objects: objects}
	s := repair.Store{Queue: q, Agents: agent.Store{DB: p, Auth: fake}, Executor: fake, Runner: fake, Sandbox: fake,
		Approval: workflow.Reviews{Inspect: func(_ context.Context, _ pgx.Tx, _ analysis.Run, target analysis.Target) (string, bool, error) {
			for _, x := range plan.Targets {
				if x.RepositoryID == target.RepositoryID {
					return x.BaseCommit, true, nil
				}
			}
			return "", false, repair.ErrStopped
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
			return repair.RD{Route: agent.Route{Definition: def, Source: "managed", Protocol: "responses"}, InstructionRevision: "1", Summary: "fixture", Currency: "USD", Tokens: 100, Cost: 100, Deadline: time.Now().Add(time.Hour)}, nil
		}}
	k := repair.Key{Ticket: tid, Run: run, Plan: plan.PlanID, Digest: plan.Digest}
	err = s.Start(ctx, k)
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
	f := &reviewFixture{workerFixture: fake}
	fake.lease = review.Token
	s.Executor = f
	s.Agents.Auth = f

	router, err := NewRouter(objects, projects)
	if err != nil {
		t.Fatal(err)
	}
	port := &observedRouter{Router: router, labs: labs, t: t}
	d := repair.Delivery{Store: s, Reviewer: reviewPort{f}, Git: port, Authorize: func(ctx context.Context, tx pgx.Tx, items []repair.Passed) (repair.RD, string, error) {
		rd, _ := s.Route(ctx, tx, items[0].Execution)
		rd.Route.Definition = rev
		rd.Deadline = time.Now().Add(time.Minute)
		return rd, "", nil
	}}
	err = d.ProcessReview(ctx, k, review)
	if !errors.Is(err, repair.ErrReconciling) {
		t.Fatal("disconnect", err)
	}
	assertCounts := func(i, want int) {
		l := labs[i]
		l.Lock()
		defer l.Unlock()
		if l.posts != want || l.pushes != want {
			t.Fatalf("repo %d posts=%d pushes=%d", i, l.posts, l.pushes)
		}
	}
	assertCounts(0, 1)
	assertCounts(1, 0)
	// Drop every prepared pack and reconstruct the router using only durable evidence.
	d.Git, err = NewRouter(objects, projects)
	if err != nil {
		t.Fatal(err)
	}
	d.Git = &observedRouter{Router: d.Git.(*Router), labs: labs, t: t}
	if err = d.ProcessReview(ctx, k, review); err != nil {
		t.Fatal("resume", err)
	}
	assertCounts(0, 1)
	assertCounts(1, 1)
	if f.sent != 1 || f.verified != 4 {
		t.Fatal("review replay or missing verification", f.sent, f.verified)
	}
	if err = q.Within(ctx, func(tx pgx.Tx) error {
		var count int
		err := tx.QueryRow(ctx, `select count(*) from repair_tasks h join operation_receipts o on o.id=h.receipt_id
 join outbox_events b on b.event_key=o.operation_key where b.attempts=1 and b.delivered_at is not null
 and o.state='recorded' and h.state='completed' and h.mr_ref=o.external_ref and b.payload=o.result->'lookup'`).Scan(&count)
		if err != nil || count != 2 {
			return repair.ErrStopped
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type observedRouter struct {
	t *testing.T
	*Router
	labs []*lab
}

func (r *observedRouter) Bind(s repair.GitSession) (repair.Git, error) {
	port, err := r.Router.Bind(s)
	if err != nil {
		return nil, err
	}
	d := port.(*Delivery)
	gate := d.gate
	d.gate = func(ctx context.Context, b Binding, e repair.Execution, o repair.Output, l repair.Lookup, step Step) error {
		if err := gate(ctx, b, e, o, l, step); err != nil {
			r.t.Errorf("gate %s: %v", step, err)
			return err
		}
		if step == Read {
			changed := l
			changed.RequestDigest = hash([]byte("conflicting intent"))
			if gate(ctx, b, e, o, changed, step) == nil {
				r.t.Fatal("accepted conflicting intent")
			}
			f := r.labs[e.Target.DeployOrder]
			f.Lock()
			f.l = l
			f.Unlock()
		}
		if step == Push && gate(ctx, b, e, o, l, step) == nil {
			r.t.Fatal("replayed push")
		}
		return nil
	}
	return d, nil
}

type reviewFixture struct {
	*workerFixture
	verified, sent int
}

func (f *reviewFixture) Authorize(_ context.Context, _ pgx.Tx, _ platform.Scope, t agent.Task, _ agent.Event) (agent.Grant, error) {
	var in struct {
		Requirement string   `json:"requirement_ref"`
		Diffs       []string `json:"diff_refs"`
		Reports     []string `json:"verification_refs"`
	}
	if json.Unmarshal(t.Input, &in) != nil || in.Requirement != t.Version || len(in.Diffs) == 0 || len(in.Reports) == 0 {
		return agent.Grant{}, repair.ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Recovery: true, Digest: "fixture", Capabilities: []string{"text"}, References: append(append(in.Diffs, in.Reports...), in.Requirement)}, nil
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

	c := "independent"

	b, e := json.Marshal(m)
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "review", Context: c, Proof: "proof", Result: b}, e
}

type reviewPort struct{ *reviewFixture }

func (f reviewPort) Verify(_ context.Context, _ pgx.Tx, _ platform.Scope, x repair.Execution, o repair.Output, v repair.Review) error {
	if v.RepairID != x.RepairID || v.TaskID == x.TaskID || v.AttemptID != o.AttemptID || v.DiffDigest != o.DiffDigest || v.ReportDigest != o.ReportDigest {
		return repair.ErrStopped
	}
	f.verified++
	return nil
}

type workerFixture struct {
	deadline  time.Time
	root      string
	snapshots map[string]Snapshot
	objects   *repairobjects.Store
	lease     int64
	diff      []byte
}

func (f *workerFixture) Plan(context.Context, pgx.Tx, platform.Scope, agent.Request, agent.Route, int64) (string, error) {
	return "fixture", nil
}
func (f *workerFixture) Authorize(ctx context.Context, tx pgx.Tx, _ platform.Scope, t agent.Task, event agent.Event) (agent.Grant, error) {
	if event.Action == "dispatch" {
		// Both targets share the first repair.begin and the PostgreSQL clock.
		var begin, now time.Time
		if err := tx.QueryRow(ctx, `select min(e.created_at), clock_timestamp()
 from workflow_events e join work_items w on w.run_id=e.run_id
 where w.id=$1 and e.stage='repair' and e.reason='repair.begin'`, t.Work).Scan(&begin, &now); err != nil {
			return agent.Grant{}, err
		}
		if now.Before(begin) || !t.Deadline.After(now) || t.Deadline.After(begin.Add(30*time.Minute)) {
			return agent.Grant{}, fmt.Errorf("RD deadline outside repair window: %w", repair.ErrStopped)
		}
		f.deadline = t.Deadline
	}
	var in struct{ Repositories []string }
	if json.Unmarshal(t.Input, &in) != nil || len(in.Repositories) != 1 {
		return agent.Grant{}, repair.ErrStopped
	}
	return agent.Grant{Workspace: true, Source: true, Egress: true, Approval: true, Recovery: true, Digest: "fixture", References: []string{"patch"}, Capabilities: []string{"text", "read", "modify"}, Repositories: map[string][]string{in.Repositories[0]: {"read", "modify"}}}, nil
}
func (f *workerFixture) Verify(context.Context, pgx.Tx, agent.Task, agent.Event) error { return nil }
func (f *workerFixture) Send(_ context.Context, a agent.Assignment) (agent.Event, error) {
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
	return agent.Event{Action: "completed", Lease: f.lease, Attempt: a.Attempt, External: "fixture", Context: "demo", Proof: "ok", Result: b}, err
}
func (f *workerFixture) Lookup(context.Context, agent.Handle) (agent.Event, error) {
	return agent.Event{}, repair.ErrStopped
}
func (f *workerFixture) Cancel(_ context.Context, h agent.Handle) (agent.Event, error) {
	return agent.Event{Action: "cancelled", Lease: f.lease, Attempt: h.Attempt, External: "fixture", Context: "demo", Proof: "ok", Stop: "stop", Release: "release"}, nil
}

func (f *workerFixture) Stage(_ context.Context, x repair.Execution, _ []string) (string, []string, error) {
	snap := f.snapshots[x.Target.RepositoryID]
	dir := filepath.Join(f.root, "input-"+x.TaskID)
	if os.MkdirAll(dir+"/base/src", 0700) != nil || os.WriteFile(dir+"/commit", snap.Commit, 0400) != nil || os.WriteFile(dir+"/base/src/filter.go", snap.Files["src/filter.go"], 0400) != nil {
		return "", nil, repair.ErrStopped
	}
	for _, path := range []string{dir + "/base/src", dir + "/base", dir} {
		if err := os.Chmod(path, 0500); err != nil {
			return "", nil, err
		}
	}
	f.diff = snap.Diff
	return hash([]byte("patch")), []string{"unit"}, nil
}
func (f *workerFixture) Run(_ context.Context, r repair.Request) (repair.Output, error) {
	o := repair.Output{Version: "1", AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "passed", ChangedPaths: []string{"src/filter.go"}, DiffDigest: hash(f.diff), ReportDigest: hash([]byte("report")), PassedChecks: r.Checks, Reclaimed: true}

	return o, nil
}
func (f *workerFixture) Inspect(ctx context.Context, x repair.Execution) (repair.Proof, error) {
	r := x.Request
	diff, err := f.objects.Seal(ctx, x, "diff", f.diff)
	if err != nil {
		return repair.Proof{}, err
	}
	report, err := f.objects.Seal(ctx, x, "report", []byte("report"))
	p := repair.Proof{Attempt: r.AttemptID, Base: r.BaseCommit, Patch: r.PatchDigest, DiffID: diff, ReportID: report, Diff: f.diff, Report: []byte("report"), Changed: []string{"src/filter.go"}, Passed: r.Checks, Reclaimed: true, OriginalIntact: true, NoSideEffects: true, ChecksIntact: true}
	return p, err
}

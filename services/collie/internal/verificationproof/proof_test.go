package verificationproof

import (
	"collie/internal/agent"
	v "collie/internal/verification"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"collie/internal/platform"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type synthetic struct{}

func (synthetic) Authorize(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (agent.Grant, error) {
	return agent.Grant{Recovery: true, Fallback: true, Revoke: true, Workspace: true, Source: true, Egress: true, Digest: "digest", Capabilities: []string{"text"}, References: []string{"r1", "r2", pin}}, nil
}
func (synthetic) Verify(_ context.Context, _ pgx.Tx, _ agent.Task, e agent.Event) error {
	if e.Proof != "verified" {
		return agent.ErrInvalid
	}
	return nil
}

func database(t *testing.T) *pgx.Conn {
	t.Helper()
	if os.Getenv("R9_PROOF_POSTGRES") != "1" {
		t.Skip("R9_PROOF_POSTGRES=1 starts disposable PostgreSQL")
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

func TestProof(t *testing.T) {
	db := database(t)
	ctx := context.Background()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, ticket, version, policy, work, def, task, attempt := id(), id(), id(), id(), id(), id(), id(), id(), id()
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
	binding, connection, grant, provider, instruction := id(), id(), id(), id(), id()
	seed("source_bindings", "kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch", binding+"|'builtin','builtin','manual','{}','{read}',now(),1")
	seed("tickets", "binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision", ticket+"|'"+binding+"','a','a','a','a','open','verification','active',42")
	seed("ticket_versions", "ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot", version+"|'"+ticket+"',42,'42','digest','test','','{}','{}'")
	seed("policies", "version,max_risk,max_parallel,enabled,token_budget", policy+"|1,1,1,true,10")
	seed("instructions", "role,version,body,knowledge_refs,allowed_tools,allowed_commands", instruction+"|'qa',1,'test','{}','{}','{}'")
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'llm','test','synthetic','test',true,'healthy')", connection, org)
	if err != nil {
		t.Fatal(err)
	}
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+connection+"','test','{invoke}'")
	seed("ai_providers", "grant_id,kind,enabled,endpoint_mode,config", provider+"|'"+grant+"','managed',true,'responses','{}'")
	seed("agent_definitions", "provider_id,role,name,version,target,capabilities,params,instruction_id", def+"|'"+provider+"','qa','test',1,'test','{text}','{}','"+instruction+"'")
	seed("role_routes", "role,priority,definition_id,enabled", id()+"|'qa',0,'"+def+"',true")
	run, plan, env, repo, target, repair, receipt := id(), id(), id(), id(), id(), id(), id()
	seed("workflow_runs", "ticket_id,version_id,policy_id,round,trigger_ref,state", run+"|'"+ticket+"','"+version+"','"+policy+"',1,'test','running'")
	seed("repair_plans", "run_id,version,digest,risk,scope,strategy,acceptance,verification", plan+"|'"+run+"',1,'plan',0,'test','test','retry','test'")
	seedRepo := func(repo, target, repair, receipt, commit, order string) {
		seed("repositories", "name,mode,locator,base_branch,purpose,stack", repo+"|'"+repo+"','local' ,'/synthetic','main','test','{}'")
		seed("repair_targets", "plan_id,repo_id,base_commit,allowed_paths,deploy_order,rule_version", target+"|'"+plan+"','"+repo+"','base','{src}',"+order+",1")
		seed("operation_receipts", "actor_ref,operation_key,action,target_ref,request_digest,state", receipt+"|'test','"+receipt+"','repair.mr','"+repair+"','digest','recorded'")
		seed("repair_tasks", "target_id,branch,state,commit_ref,mr_ref,receipt_id", repair+"|'"+target+"','test','completed','"+commit+"','mr','"+receipt+"'")
	}
	commit, other, second := strings.Repeat("b", 40), id(), strings.Repeat("c", 64)
	seedRepo(repo, target, repair, receipt, commit, "1")
	seedRepo(other, id(), id(), id(), second, "2")
	whippet := id()
	_, err = db.Exec(ctx, "insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'whippet','whippet','synthetic','whippet',true,'healthy')", whippet, org)
	if err != nil {
		t.Fatal(err)
	}
	grant = id()
	seed("connection_grants", "connection_id,resource_ref,actions", grant+"|'"+whippet+"','project','{read,run}'")
	seed("environments", "name,deployment_source,whippet_grant_id,project_ref,test_plan_ref", env+"|'test','observer','"+grant+"','project','suite'")
	seed("work_items", "run_id,stage,dedup_key,state,priority,available_at,attempts,lease_owner,lease_until,lease_token,writer_epoch", work+"|'"+run+"','verification','test','leased',1,now(),1,'worker',now()+interval '10 minutes',1,1")
	if _, err = db.Exec(ctx, "set role collie_app"); err != nil {
		t.Fatal(err)
	}
	q := v.Subject{TicketID: ticket, VersionID: version, RunID: run, SourceRevision: "42", PlanID: plan, PlanDigest: "plan", EnvironmentID: env}
	targetRef := v.Target{RepositoryID: repo, RepairID: repair, ReceiptID: receipt, Commit: commit, MRRef: "mr"}
	file := &fstest.MapFile{}
	revoked := false
	s := Store{DB: db, ProofTTL: time.Hour, Sources: map[string]fs.FS{"observer": fstest.MapFS{env + ".json": file}}, Check: func(_ context.Context, _ pgx.Tx, _ platform.Scope, _ v.Subject, a Access) ([]string, error) {
		if revoked || a.Task.Task != "" && a.Task.Proof != "verified" {
			return nil, ErrBlocked
		}
		return []string{"retry"}, nil
	}}
	now := time.Now().UTC().Truncate(time.Microsecond)
	release := Release{Kind: "deployed", EnvironmentID: env, EnvironmentVersion: 1, Source: "observer", ReleaseRef: "release", ObservedAt: now, Components: []Component{{repo, commit, now.Add(-time.Minute)}, {other, second, now.Add(-time.Second)}}}
	current := func(r Release) (v.Deployment, error) {
		file.Data, _ = json.Marshal(r)
		return s.Current(ctx, scope, q, targetRef)
	}
	d, err := current(release)
	if err != nil || d.ProofID == "" {
		t.Fatal("current", err)
	}
	for _, kind := range []string{"ci", "mr"} {
		bad := release
		bad.Kind = kind
		if _, err = current(bad); err == nil {
			t.Fatal(kind)
		}
	}
	bad := release
	bad.Components = release.Components[:1]
	if _, err = current(bad); err == nil {
		t.Fatal("missing repository")
	}
	for _, c := range []Component{release.Components[0], {other, commit, now}, {other, second, now.Add(-2 * time.Minute)}} {
		bad.Components = []Component{release.Components[0], c}
		if _, err = current(bad); err == nil {
			t.Fatal("invalid second repository")
		}
	}
	if again, err := current(release); err != nil || again != d {
		t.Fatal("replay", err)
	}

	var runs []v.Run
	for _, ref := range []string{"r1", "r2"} {
		runs = append(runs, v.Run{Test: v.Test{OperationID: id(), GrantID: grant, ProjectRef: "project", TestPlanRef: "suite", TestRef: "test-" + ref, TestVersion: "1", DeploymentDigest: pin}, RunRef: ref, AttemptRef: id(), State: "passed", ArtifactRefs: []string{"proof-" + ref}})
	}
	store := agent.Store{DB: db, Auth: synthetic{}}
	common := fmt.Sprintf(`"schema_version":"1.0","role":"qa","input_revision":"42","summary":"test","evidence_refs":[],"task_ref":"%s","attempt_ref":"%s","policy_revision":"1","instruction_revision":"1"`, task, attempt)
	req := agent.Request{WriterEpoch: 1, WorkLease: 1, Task: task, Work: work, Version: version, Policy: policy, Key: v.QAKey(q, runs), Authorization: "digest", Phase: "verification", Required: []string{"text"}, Deadline: time.Now().Add(time.Minute), MaxTokens: 10, Currency: "USD"}
	req.Input = []byte(fmt.Sprintf(`{%s,"ticket_ref":"%s","acceptance_criteria":["retry"],"deployment_ref":"%s","run_refs":["r1","r2"]}`, common, ticket, pin))
	req.Input, err = v.QAInput(req.Input)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.Dispatch(ctx, scope, req, agent.Route{Source: "managed", Protocol: "responses", Definition: def}, "")
	if err != nil {
		t.Fatal("dispatch", err)
	}
	e := agent.Event{Action: "started", Attempt: attempt, Lease: a.Lease, External: "remote", Context: "context", Proof: "verified"}
	if _, err = store.Apply(ctx, scope, task, e); err != nil {
		t.Fatal("start", err)
	}
	if _, err = s.Assess(ctx, scope, q, runs); err == nil {
		t.Fatal("pending")
	}
	e.Action = "completed"
	e.Result = []byte(`{` + common + `,"outcome":"passed","coverage":["retry"],"gaps":[],"run_refs":["r2","r1"]}`)
	if _, err = store.Apply(ctx, scope, task, e); err != nil {
		t.Fatal("complete", err)
	}
	out, err := s.Assess(ctx, scope, q, runs)
	if err != nil || out.Result != "passed" || out.ReceiptID != a.ReceiptID || out.ProofID == "" {
		t.Fatal("assess", err)
	}
	att := v.Attestation{Evidence: out.Evidence, ExecutedAt: time.Now().UTC()}
	verify := func(subject v.Subject, round []v.Run, evidence v.Attestation) error {
		return platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
			rec, err := v.VerifyQAProof(ctx, tx, subject, round, evidence)
			if err == nil && (rec.Task.Task != task || rec.Task.ReceiptID != out.ReceiptID) {
				t.Fatal("wrong receipt")
			}
			return err
		})
	}
	if err = verify(q, runs, att); err != nil {
		t.Fatal("proof after output", err)
	}
	wrong := att
	wrong.Coverage = []string{"other"}
	if verify(q, runs, wrong) == nil {
		t.Fatal("coverage drift")
	}
	wrong = att
	wrong.ProofID = d.ProofID
	if verify(q, runs, wrong) == nil {
		t.Fatal("deployment evidence accepted for QA")
	}
	changed := q
	changed.PlanDigest = "other"
	if verify(changed, runs, att) == nil || verify(q, []v.Run{runs[1], runs[0]}, att) == nil {
		t.Fatal("round drift")
	}
	for _, change := range []func(*v.Run){
		func(r *v.Run) { r.AttemptRef = id() },
		func(r *v.Run) { r.ArtifactRefs = []string{"other"} },
		func(r *v.Run) { r.TestVersion = "2" },
	} {
		other := []v.Run{runs[0], runs[1]}
		change(&other[1])
		if verify(q, other, att) == nil {
			t.Fatal("stale run")
		}
	}
	if _, err = s.Assess(ctx, scope, q, runs[:1]); err == nil {
		t.Fatal("partial")
	}
	// A bound task can still have an incomplete R6 result. Exercise the
	// comparison with both copies matching and the original operation key.
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `update agent_attempts set output=output #- '{run_refs,1}' where id=$1`, attempt); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `update operation_receipts set result=result #- '{Result,run_refs,1}' where id=$1`, a.ReceiptID)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Assess(ctx, scope, q, runs); err != ErrBlocked {
		t.Fatal("missing output run", err)
	}
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `update agent_attempts set output=$2 where id=$1`, attempt, e.Result); e != nil {
			return e
		}
		_, ex := tx.Exec(ctx, `update operation_receipts set result=jsonb_set(result,'{Result}',$2) where id=$1`, a.ReceiptID, e.Result)
		return ex
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Assess(ctx, scope, q, runs); err != nil {
		t.Fatal("replay", err)
	}
	revoked = true
	if _, err = current(release); err == nil {
		t.Fatal("revoked deployment")
	}
	if _, err = s.Assess(ctx, scope, q, runs); err == nil {
		t.Fatal("revoked QA")
	}
	revoked = false
	err = platform.WithScope(ctx, db, scope, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update operation_receipts set external_ref='wrong' where id=$1", a.ReceiptID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Assess(ctx, scope, q, runs); err == nil {
		t.Fatal("unbound receipt")
	}
}

var pin = "sha256:" + strings.Repeat("a", 64)

func TestCoverage(t *testing.T) {
	required := []string{"retry", "cancel"}
	if !covers([]string{"cancel", "retry", "extra"}, required) || covers([]string{"retry"}, required) || exact([]string{"retry", "retry"}, required) || exact(nil, nil) {
		t.Fatal("coverage")
	}
}

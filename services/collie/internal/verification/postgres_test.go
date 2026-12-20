package verification

import (
	"collie/internal/agent"
	"collie/internal/platform"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"strings"
	"testing"
	"time"
)

type fake struct {
	db                             *pgxpool.Pool
	at                             time.Time
	proof, policy, grant           string
	ds                             []Deployment
	starts                         int
	denied, running, cancelPending bool
	qaCalls, cancels               int
	answer                         Assessment
}

func (f *fake) CheckShare(context.Context, pgx.Tx, platform.Scope, Subject) error {
	if f.denied {
		return ErrDenied
	}
	return nil
}
func (f *fake) Current(_ context.Context, _ platform.Scope, _ Subject, t Target) (Deployment, error) {
	for _, d := range f.ds {
		if d.Target == t {
			return d, nil
		}
	}
	return Deployment{}, ErrBlocked
}
func (f *fake) Start(ctx context.Context, s platform.Scope, u Subject, x Test) (Run, error) {
	f.starts++
	if f.starts == 1 {
		return Run{}, errors.New("lost")
	}
	return f.Lookup(ctx, s, u, x)
}
func (f *fake) Lookup(_ context.Context, _ platform.Scope, _ Subject, x Test) (Run, error) {
	state := "running"
	if f.cancels > 0 && !f.cancelPending {
		state = "cancelled"
	}
	return Run{State: state, Test: x, RunRef: "run-" + x.TestRef, AttemptRef: "attempt-1"}, nil
}
func (f *fake) Read(_ context.Context, _ platform.Scope, _ Subject, x Run) (Run, error) {
	if f.running {
		x.State = "running"
		return x, nil
	}
	x.State = "passed"
	x.ArtifactRefs = []string{"artifact-" + x.TestRef}
	return x, nil
}
func (f *fake) Cancel(_ context.Context, _ platform.Scope, _ Subject, x Run) (Run, error) {
	f.cancels++
	if f.cancelPending {
		x.State = "cancelling"
		return x, nil
	}
	x.State = "cancelled"
	return x, nil
}
func (f *fake) Assess(ctx context.Context, s platform.Scope, u Subject, runs []Run) (Assessment, error) {
	q := Assessment{Evidence: Evidence{f.proof, "passed", []string{"list", "detail"}}, TaskID: id(), ReceiptID: id(), Gaps: []string{}}
	for _, r := range runs {
		q.RunRefs = append(q.RunRefs, r.RunRef)
	}
	err := platform.WithScope(ctx, f.db, s, func(tx pgx.Tx) error {
		work, attempt, def := id(), id(), id()
		task := agent.Task{Request: agent.Request{Task: q.TaskID, Work: work, Input: json.RawMessage("{}"), Key: QAKey(runs), Version: u.VersionID, Policy: f.policy}, Attempt: attempt, ReceiptID: q.ReceiptID, State: "completed", Proof: "confirmed"}
		task.Result, _ = json.Marshal(map[string]any{"schema_version": "1.0", "role": "qa", "summary": "synthetic", "outcome": q.Result, "coverage": q.Coverage, "run_refs": q.RunRefs, "gaps": q.Gaps, "evidence_refs": []string{f.proof}, "task_ref": q.TaskID, "attempt_ref": attempt, "input_revision": "i1", "policy_revision": "1", "instruction_revision": "1"})
		for _, stmt := range []struct {
			sql  string
			args []any
		}{
			{`insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) select $1,organization_id,workspace_id,provider_id,'qa','qa',1,'fixture','{text}','{}',instruction_id from agent_definitions limit 1`, []any{def}},
			{`insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch) values($1,$2,$3,$4,'verification','test-qa','completed',1,now(),1,1,1)`, []any{work, s.OrganizationID, s.WorkspaceID, u.RunID}},
			{`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline) values($1,$2,$3,$4,'qa',$5,$6,$7,'auth','{}','completed',now())`, []any{q.TaskID, s.OrganizationID, s.WorkspaceID, work, u.VersionID, f.policy, task.Key}},
			{`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,checked_at) values($1,$2,$3,'agent',$4,'agent.dispatch',$5,'digest','recorded',$6,now())`, []any{q.ReceiptID, s.OrganizationID, s.WorkspaceID, attempt, q.TaskID, task}},
			{`insert into agent_attempts(id,organization_id,workspace_id,task_id,number,definition_id,lease_token,state,started_at,ended_at,tokens,cost,currency,output,receipt_id) values($1,$2,$3,$4,1,$5,1,'completed',now(),now(),1,1,'USD',$6,$7)`, []any{attempt, s.OrganizationID, s.WorkspaceID, q.TaskID, def, task.Result, q.ReceiptID}},
		} {
			if _, err := tx.Exec(ctx, stmt.sql, stmt.args...); err != nil {
				return err
			}
		}
		return nil
	})
	f.qaCalls++
	f.answer = q
	if err == nil {
		return Assessment{}, errors.New("QA lost")
	}
	return q, err
}

func TestV19(t *testing.T) {
	if os.Getenv("T23_SCOPE") == "" {
		t.Skip("use test-postgres.sh")
	}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(os.Getenv("T21_URL"))
	must(err)
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" || os.Getenv("T21_FRESH") == "" {
		t.Fatal("fresh local PG only")
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	must(err)
	defer db.Close()
	var s platform.Scope
	parts := strings.Split(os.Getenv("T23_SCOPE"), "|")
	must(s.OrganizationID.Scan(parts[0]))
	must(s.WorkspaceID.Scan(parts[1]))
	must(s.UserID.Scan(parts[2]))
	f := &fake{db: db, at: time.Now().UTC().Truncate(time.Microsecond)}
	access := Access{ETag: `"r1"`, Binding: "binding", Conditions: []string{"list", "detail"}}
	e := Engine{DB: db, Sharing: f, Whippet: f, QA: f, Sources: map[string]DeploymentSource{"test": f},
		Authorize: func(context.Context, pgx.Tx, platform.Scope, Subject, []Target) (Access, error) { return access, nil },
		Validate: func(context.Context, pgx.Tx, platform.Scope, Subject, []Deployment, []Run, Attestation) error {
			return nil
		}}
	e.RecoverQA = func(context.Context, platform.Scope, Subject, string) (Assessment, error) { return f.answer, nil }
	e.Reclaim = func(context.Context, pgx.Tx, platform.Scope, Subject, string) error { return nil }
	c := Command{Mode: "inspect", EnvironmentID: id(), IfMatch: access.ETag, IdempotencyKey: id()}
	var u Subject
	within := func(fn func(pgx.Tx) error) error { return platform.WithScope(ctx, db, s, fn) }
	must(within(func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select t.id::text,p.id::text,e.id::text from tickets t join evidence e on e.ticket_id=t.id cross join repair_plans p where t.phase='deployment' and e.kind='test'`).Scan(&c.TicketID, &c.PlanID, &f.proof)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into environments(id,organization_id,workspace_id,name,deployment_source) values($1,$2,$3,'stage','test')`, c.EnvironmentID, s.OrganizationID, s.WorkspaceID)
		if err != nil {
			return err
		}
		a, err := e.load(ctx, tx, s, c)
		if err != nil {
			return err
		}
		u = a.Subject
		f.policy = a.Policy
		for i, x := range a.Targets {
			f.ds = append(f.ds, Deployment{x, x.Commit, fmt.Sprint("release-", i), f.proof, f.at})
		}
		return nil
	}))
	if len(f.ds) != 2 {
		t.Fatal("targets")
	}
	reject := func(c Command) {
		t.Helper()
		if _, err := e.Verify(ctx, s, c); err == nil {
			t.Fatal("unexpected success", c.Mode)
		}
	}
	c.IfMatch = ""
	reject(c)
	c.IfMatch = "stale"
	reject(c)
	c.IfMatch = access.ETag
	full := f.ds
	f.ds = full[:1]
	reject(c)
	f.ds = full
	f.ds[1].CommitRef = strings.Repeat("a", 40)
	reject(c)
	f.ds[1].CommitRef = f.ds[1].Commit
	rec, err := e.Verify(ctx, s, c)
	must(err)
	replay, err := e.Verify(ctx, s, c)
	must(err)
	if replay != rec {
		t.Fatal("replay")
	}
	var v Clearance
	gate := func() error {
		return within(func(tx pgx.Tx) error { var err error; v, err = e.Check(ctx, tx, s, u, f.ds); return err })
	}
	if gate() == nil {
		t.Fatal("CI alone")
	}
	must(within(func(tx pgx.Tx) error { _, x, err := e.Status(ctx, tx, s, u, f.ds); v = x; return err }))
	c.Mode = "manual"
	c.Manual = &Manual{Evidence{f.proof, "passed", access.Conditions}, v.DeploymentDigest, time.Now().UTC()}
	reject(c)
	c.IdempotencyKey = id()
	c.Manual.ExecutedAt = f.at.Add(-time.Second)
	reject(c)
	c.Manual.ExecutedAt = time.Now().UTC()
	c.Manual.Coverage = []string{"list"}
	reject(c)
	c.Manual.Coverage = access.Conditions
	c.Manual.DeploymentDigest = "drift"
	reject(c)
	c.Manual.DeploymentDigest = v.DeploymentDigest
	_, err = e.Verify(ctx, s, c)
	must(err)
	must(gate())
	if len(v.VerificationIDs) != 2 || v.EvidenceDigest == "" {
		t.Fatal("manual")
	}
	t.Log("manual", u.VersionID, f.proof, v.DeploymentDigest)
	access.Binding = "new"
	if gate() == nil {
		t.Fatal("binding drift")
	}
	access.Binding = "binding"
	f.denied = true
	if gate() == nil {
		t.Fatal("denial")
	}
	f.denied = false
	c.IdempotencyKey = id()
	c.Manual.Result = "inconclusive"
	_, err = e.Verify(ctx, s, c)
	must(err)
	if gate() == nil {
		t.Fatal("stale manual")
	}
	f.grant = id()
	must(within(func(tx pgx.Tx) error {
		conn := id()
		if _, err := tx.Exec(ctx, `insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'whippet','synthetic','fake','test',true,'healthy')`, conn, s.OrganizationID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'project','{read,run}')`, f.grant, s.OrganizationID, s.WorkspaceID, conn); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update environments set whippet_grant_id=$1,project_ref='project',test_plan_ref='suite' where id=$2`, f.grant, c.EnvironmentID)
		return err
	}))
	access.Published = []Test{{TestRef: "list", TestVersion: "1"}, {TestRef: "detail", TestVersion: "1"}}
	c.IdempotencyKey = id()
	reject(c)
	c.Mode = "whippet"
	c.Manual = nil
	rec, err = e.Verify(ctx, s, c)
	must(err)
	if rec.State != "reconciling" || gate() == nil {
		t.Fatal("unknown")
	}
	rec, err = e.Resume(ctx, s, u, rec.OperationID)
	must(err)
	if rec.State != "reconciling" || f.qaCalls != 1 || gate() == nil {
		t.Fatal("QA reconciliation")
	}
	rec, err = e.Resume(ctx, s, u, rec.OperationID)
	must(err)
	if rec.State != "recorded" || f.starts != 2 || f.qaCalls != 1 {
		t.Fatal("lookup", rec.State, f.starts)
	}
	must(gate())
	if len(v.VerificationIDs) != 4 {
		t.Fatal("matrix")
	}
	t.Log("Whippet run-list run-detail QA passed", v.EvidenceDigest)
	must(within(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update operation_receipts set state='failed' where id=$1", f.answer.ReceiptID)
		return err
	}))
	if gate() == nil {
		t.Fatal("QA revoked")
	}
	must(within(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update operation_receipts set state='recorded' where id=$1", f.answer.ReceiptID)
		return err
	}))
	must(gate())
	f.ds[0].CommitRef = strings.Repeat("c", 40)
	if gate() == nil {
		t.Fatal("rollback")
	}
	f.ds[0].CommitRef = f.ds[0].Commit
	f.running = true
	c.IdempotencyKey = id()
	rec, err = e.Verify(ctx, s, c)
	must(err)
	if rec.State != "reconciling" || gate() == nil {
		t.Fatal("running")
	}
	f.cancelPending = true
	stopped, err := e.Stop(ctx, s, u, rec.OperationID)
	must(err)
	if stopped.State != "reconciling" {
		t.Fatal("premature cancellation")
	}
	c.IdempotencyKey = id()
	reject(c)
	f.cancelPending = false
	stopped, err = e.Stop(ctx, s, u, rec.OperationID)
	must(err)
	if stopped.State != "recorded" || f.cancels != 1 || gate() == nil {
		t.Fatal("cancelled")
	}
	must(within(func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update operation_receipts set external_ref='wrong' where id=$1", f.ds[1].ReceiptID)
		return err
	}))
	reject(c)
}

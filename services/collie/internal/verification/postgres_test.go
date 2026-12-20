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
	"maps"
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
	qaErr                          error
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

type syntheticQA struct{ refs []string }

func (a syntheticQA) Authorize(context.Context, pgx.Tx, platform.Scope, agent.Task, agent.Event) (agent.Grant, error) {
	return agent.Grant{Workspace: true, Source: true, Egress: true, Recovery: true, Digest: "auth", Capabilities: []string{"text"}, References: a.refs}, nil
}
func (syntheticQA) Verify(_ context.Context, _ pgx.Tx, _ agent.Task, e agent.Event) error {
	if e.Proof != "confirmed" {
		return agent.ErrDenied
	}
	return nil
}

func (f *fake) Assess(ctx context.Context, s platform.Scope, u Subject, runs []Run) (answer Assessment, failure error) {
	defer func() { f.qaErr = failure }()
	q := Assessment{Evidence: Evidence{"", "passed", []string{"list", "detail"}}, TaskID: id(), Gaps: []string{}}
	for _, r := range runs {
		q.RunRefs = append(q.RunRefs, r.RunRef)
	}
	work, attempt, def, instruction := id(), id(), id(), id()
	err := platform.WithScope(ctx, f.db, s, func(tx pgx.Tx) error {
		for _, stmt := range []struct {
			sql  string
			args []any
		}{
			{`insert into instructions(id,organization_id,workspace_id,role,version,body,knowledge_refs,allowed_tools,allowed_commands) values($1,$2,$3,'qa',1,'synthetic','{}','{}','{}')`, []any{instruction, s.OrganizationID, s.WorkspaceID}},
			{`insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) select $1,organization_id,workspace_id,provider_id,'qa','qa',1,'fixture','{text}','{}',$2 from agent_definitions limit 1`, []any{def, instruction}},
			{`insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled) values($1,$2,$3,'qa',1,$4,true)`, []any{id(), s.OrganizationID, s.WorkspaceID, def}},
			{`insert into work_items(id,organization_id,workspace_id,run_id,stage,dedup_key,state,priority,available_at,attempts,lease_token,writer_epoch,lease_owner,lease_until) values($1,$2,$3,$4,'verification','test-qa','leased',1,now(),1,1,1,'qa',now()+interval '5 minutes')`, []any{work, s.OrganizationID, s.WorkspaceID, u.RunID}},
		} {
			if _, err := tx.Exec(ctx, stmt.sql, stmt.args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Assessment{}, err
	}
	common := map[string]any{"schema_version": "1.0", "role": "qa", "task_ref": q.TaskID, "attempt_ref": attempt, "input_revision": "1", "policy_revision": "1", "instruction_revision": "1", "summary": "synthetic", "evidence_refs": []string{}, "run_refs": q.RunRefs}
	input := maps.Clone(common)
	input["ticket_ref"], input["deployment_ref"], input["acceptance_criteria"] = u.TicketID, runs[0].DeploymentDigest, q.Coverage
	raw, err := json.Marshal(input)
	if err != nil {
		return Assessment{}, err
	}
	store := agent.Store{DB: f.db, Auth: syntheticQA{append(q.RunRefs, runs[0].DeploymentDigest)}}
	task, err := store.Dispatch(ctx, s, agent.Request{Task: q.TaskID, Work: work, Input: raw, Key: QAKey(u, runs), Version: u.VersionID, Policy: f.policy, Phase: "verification", Authorization: "auth", Required: []string{"text"}, WriterEpoch: 1, WorkLease: 1, Deadline: time.Now().Add(time.Minute), Currency: "USD"}, agent.Route{Definition: def, Source: "managed", Protocol: "responses"}, "")
	if err != nil {
		return Assessment{}, err
	}
	q.ReceiptID = task.ReceiptID
	event := agent.Event{Action: "started", Attempt: attempt, Lease: task.Lease, External: "synthetic", Context: "context", Proof: "confirmed"}
	if _, err = store.Apply(ctx, s, q.TaskID, event); err != nil {
		return Assessment{}, err
	}
	common["outcome"], common["coverage"], common["gaps"] = q.Result, q.Coverage, q.Gaps
	event.Action = "completed"
	event.Result, err = json.Marshal(common)
	if err != nil {
		return Assessment{}, err
	}
	if _, err = store.Apply(ctx, s, q.TaskID, event); err != nil {
		return Assessment{}, err
	}
	q.ProofID = id()
	err = platform.WithScope(ctx, f.db, s, func(tx pgx.Tx) error {
		rec, err := CompletedQA(ctx, tx, u, runs)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at)
 values($1,$2,$3,$4,'qa',$5,$6,$7,'internal',now()+interval '1 hour')`, q.ProofID, s.OrganizationID, s.WorkspaceID, u.TicketID, q.ReceiptID, u.VersionID, rec.Pin)
		return err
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
		t.Fatal("QA reconciliation", f.qaErr)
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
	// Roll back each synthetic fault. Even a still well-formed receipt with
	// another provider proof must not match the already recorded evidence.
	for name, stmt := range map[string]string{
		"proof substitution": `update operation_receipts set result=jsonb_set(result,'{Proof}','"other"') where id=$1`,
		"authorization":      `update operation_receipts set result=jsonb_set(result,'{Authorization}','"other"') where id=$1`,
		"usage":              `update agent_attempts set tokens=tokens+1 where receipt_id=$1`,
		"lease":              `update operation_receipts set result=jsonb_set(result,'{WorkLease}','2') where id=$1`,
		"grant":              `update connection_grants set actions='{read}' where id=$1`,
	} {
		t.Run(name, func(t *testing.T) {
			rollback := errors.New("rollback fixture")
			err := within(func(tx pgx.Tx) error {
				key := f.answer.ReceiptID
				if name == "grant" {
					key = f.grant
				}
				tag, err := tx.Exec(ctx, stmt, key)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					t.Fatal("missing fixture")
				}
				if _, err = e.Check(ctx, tx, s, u, f.ds); !errors.Is(err, ErrBlocked) {
					t.Fatal("expected blocked", err)
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
	must(gate())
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

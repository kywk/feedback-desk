package resolutionauto

import (
	"context"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	w "collie/internal/integration/whippet"
	"collie/internal/platform"
	"collie/internal/queue"
	v "collie/internal/verification"
	qa "collie/internal/verificationagent"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Exercise the real QA worker, R6 Plan, Dispatch and Recover with synthetic rows.
type qaDB struct {
	*fakeTx
	user, service, kind    string
	task                   agent.Task
	dispatches, recoveries int
}

type qaPool struct{ db *qaDB }

func (p qaPool) Begin(context.Context) (pgx.Tx, error) { return p.db, nil }
func (db *qaDB) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	switch {
	case strings.Contains(sql, "set_config"):
		db.user = args[2].(string)
	case strings.Contains(sql, "insert into operation_receipts"):
		db.task = args[6].(agent.Task)
		db.dispatches++
	case strings.Contains(sql, "pg_advisory"), strings.Contains(sql, "insert into agent_"):
	default:
		panic(sql)
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}
func (db *qaDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return row(func(d ...any) error {
		switch {
		case strings.Contains(sql, "select r.result from agent_tasks"):
			*d[0].(*agent.Task) = db.task
		case strings.Contains(sql, "select true where not exists"), strings.Contains(sql, "select true from agent_tasks"), strings.Contains(sql, "select true from agent_instances"):
			*d[0].(*bool) = true
		case strings.Contains(sql, "from agent_tasks") && !strings.Contains(sql, "select p.version,v.revision,x.row_version"):
			if db.task.Task == "" {
				return pgx.ErrNoRows
			}
			*d[0].(*string) = db.task.Task
		case strings.Contains(sql, "select p.id::text,p.version"):
			for _, out := range d {
				*out.(*string) = "1"
			}
		case strings.Contains(sql, "select m.role,u.kind"):
			*d[0].(*string) = "developer"
			*d[1].(*string) = "human"
			if db.user == db.service {
				*d[1].(*string) = db.kind
			}
		case strings.Contains(sql, "select x.row_version,f.id"):
			*d[0].(*int64) = 1
			*d[6].(*string) = "builtin"
		case strings.Contains(sql, "from agent_rule_sets"):
			return pgx.ErrNoRows
		case strings.Contains(sql, "select p.version,v.revision,x.row_version"):
			for _, v := range d {
				*v.(*int64) = 1
			}
		case strings.Contains(sql, "select true from instructions i,ai_providers a"):
			*d[0].(*bool) = args[0] == "1" && args[1] == "1" && args[3] == "USD"
			if !*d[0].(*bool) {
				return pgx.ErrNoRows
			}
		case strings.Contains(sql, "select a.kind,a.id"):
			*d[0].(*string) = "external"
			*d[4].(*[]string) = []string{"text"}
			*d[5].(*string) = "1"
			*d[13].(*string) = "bridge"
		case strings.Contains(sql, "select credential_hash"):
			*d[0].(*string) = "credential"
		case strings.Contains(sql, "select lease_token from work_items"):
			*d[0].(*int64) = 1
		default:
			return db.fakeTx.QueryRow(ctx, sql, args...).Scan(d...)
		}
		return nil
	})
}

func TestExternalQAIdentity(t *testing.T) {
	ctx := t.Context()
	id := pgtype.UUID{Valid: true, Bytes: [16]byte{6: 0x70, 8: 0x80}}
	s := platform.Scope{OrganizationID: id, WorkspaceID: id, UserID: id}
	id.Bytes[15] = 1
	service := s
	service.UserID = id
	u := v.Subject{TicketID: "ticket", RunID: "flow", VersionID: "version", SourceRevision: "rev"}
	pin := "sha256:" + strings.Repeat("a", 64)
	runs := []v.Run{{Test: v.Test{OperationID: "op", GrantID: "grant", ProjectRef: "project", TestPlanRef: "plan", TestRef: "test", TestVersion: "v1", DeploymentDigest: pin}, RunRef: "run", AttemptRef: "attempt", ArtifactRefs: []string{"artifact"}, State: "passed"}}
	key := v.QAKey(u, runs)
	db := &qaDB{fakeTx: &fakeTx{now: time.Now(), r: round{Subject: u, Actor: s.UserID.String(), State: "verifying", QAIntent: key, Runs: runs, DeploymentDigest: pin}}, service: id.String(), kind: "service"}
	auth, err := authority.New(func(_ context.Context, _ pgx.Tx, sc platform.Scope, task agent.Task, e agent.Event) (authority.Decision, error) {
		if task.Key == key && sc == service && e.Action == "recover" {
			db.recoveries++
			return authority.Decision{Caller: true, Recovery: true}, nil
		}
		if task.Key == key && sc == s && e.Action == "dispatch" {
			return authority.Decision{Caller: true, Source: true, Credential: true, Egress: true, Revision: "1", References: []string{pin, "run"}}, nil
		}
		return authority.Decision{}, agent.ErrDenied
	}, func(context.Context, pgx.Tx, agent.Task, string) (authority.Receipt, error) {
		return authority.Receipt{}, agent.ErrDenied
	})
	if err != nil {
		t.Fatal(err)
	}
	a := Adapter{opts: Options{DB: qaPool{db}, RecoveryUser: db.service, Endpoint: "https://test.invalid"}}
	a.opts.Check = func(_ context.Context, _ pgx.Tx, sc platform.Scope, _ v.Subject, _ Request) (Observation, error) {
		if sc != s || db.user != s.UserID.String() {
			t.Fatal("engineer required")
		}
		return Observation{Subject: u, Scope: s, ObservedAt: db.now, ExpiresAt: db.now.Add(time.Minute), Session: w.Session{Endpoint: a.opts.Endpoint, Published: true, Workspace: "ws", Environment: "env"}, GrantID: "grant", ProjectRef: "project", TestPlanRef: "plan", DeploymentDigest: pin, Tests: []v.Test{{TestRef: "test", TestVersion: "v1"}}, Runs: runs}, nil
	}
	a.opts.Worker = func(context.Context, platform.Scope, v.Subject, []v.Run) (qa.Worker, error) {
		return qa.Worker{Job: queue.Job{ID: "job", Ticket: u.TicketID, Stage: "verification", Version: u.VersionID, Revision: u.SourceRevision, Token: 1, Epoch: 1}, Authority: auth, Route: agent.Route{Source: "external", Protocol: "bridge", Definition: "def", Instance: "instance"}, Currency: "USD", MaxTokens: 1, Deadline: db.now.Add(time.Minute), Proofs: proof.Store{ProofTTL: time.Minute, Check: func(context.Context, pgx.Tx, platform.Scope, v.Subject, proof.Access) ([]string, error) {
			return []string{"criterion"}, nil
		}}}, nil
	}
	if _, err = a.Assess(ctx, s, u, runs); err != qa.ErrPending || db.dispatches != 1 {
		t.Fatal("dispatch", err)
	}
	if _, err = a.RecoverQA(ctx, service, u, key); err != v.ErrStale {
		t.Fatal("actor substitution", err)
	}
	if _, err = a.RecoverQA(ctx, s, u, key); err != qa.ErrPending || db.recoveries != 1 {
		t.Fatal("recover", err)
	}
	db.kind = "human"
	if _, err = a.RecoverQA(ctx, s, u, key); err != agent.ErrDenied || db.dispatches != 1 {
		t.Fatal("human recovery or redispatch", err)
	}
}

type projectionRows struct {
	pgx.Rows
	done bool
}

func (r *projectionRows) Next() bool {
	if r.done {
		return false
	}
	r.done = true
	return true
}
func (*projectionRows) Close()     {}
func (*projectionRows) Err() error { return nil }
func (*projectionRows) Scan(out ...any) error {
	*out[0].(*string) = "rule"
	*out[1].(*string) = "def"
	*out[2].(*int64) = 0
	*out[3].(*int64) = 1
	return nil
}
func (db *qaDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	if !strings.Contains(sql, "from role_routes") || args[0] != "qa" {
		panic(sql)
	}
	return &projectionRows{}, nil
}

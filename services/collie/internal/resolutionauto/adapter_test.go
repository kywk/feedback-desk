package resolutionauto

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"collie/internal/agent/authority"
	w "collie/internal/integration/whippet"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/resolution"
	v "collie/internal/verification"
	qa "collie/internal/verificationagent"
	proof "collie/internal/verificationproof"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type pool struct{ tx *fakeTx }

func (p pool) Begin(context.Context) (pgx.Tx, error) { return p.tx, nil }

type fakeTx struct {
	pgx.Tx
	r               round
	now             time.Time
	attempts, token int
}

func (f *fakeTx) Commit(context.Context) error   { return nil }
func (f *fakeTx) Rollback(context.Context) error { return nil }
func (f *fakeTx) Exec(_ context.Context, q string, _ ...any) (pgconn.CommandTag, error) {
	if strings.Contains(q, "update outbox_events") {
		f.token++
	} else if !strings.Contains(q, "set_config") {
		panic(q)
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type row func(...any) error

func (r row) Scan(d ...any) error { return r(d...) }
func (f *fakeTx) QueryRow(_ context.Context, q string, _ ...any) pgx.Row {
	return row(func(d ...any) error {
		switch {
		case strings.Contains(q, "from workspaces"):
			*d[0].(*bool) = true
		case strings.Contains(q, "from agent_tasks"):
			return pgx.ErrNoRows
		case strings.Contains(q, "workflow_events"):
			*d[0].(*round) = f.r
		case strings.Contains(q, "clock_timestamp"):
			*d[0].(*time.Time) = f.now
		case strings.Contains(q, "outbox_events"):
			*d[0].(*int) = f.attempts
			*d[1].(*int) = f.token
		default:
			panic(q)
		}
		return nil
	})
}

func TestLifecycle(t *testing.T) {
	ctx := context.Background()
	uid := pgtype.UUID{Valid: true, Bytes: [16]byte{6: 0x70, 8: 0x80}}
	s := platform.Scope{OrganizationID: uid, WorkspaceID: uid, UserID: uid}
	u := v.Subject{TicketID: "ticket", VersionID: "version", RunID: "flow", SourceRevision: "rev", PlanID: "plan", PlanDigest: "pin", EnvironmentID: "env"}
	pin := "sha256:" + strings.Repeat("a", 64)
	test := v.Test{OperationID: "op", GrantID: "grant", ProjectRef: "project", TestPlanRef: "suite", TestRef: "test", TestVersion: "v1", DeploymentDigest: pin}
	run := v.Run{Test: test, RunRef: "run", AttemptRef: "one", State: "passed", ArtifactRefs: []string{"artifact"}}
	tx := &fakeTx{now: time.Now(), attempts: 1, r: round{Subject: u, Actor: uid.String(), State: "verifying", Runs: []v.Run{{Test: test}}, DeploymentDigest: pin}}
	o := Observation{Subject: u, Scope: s, ObservedAt: tx.now, ExpiresAt: tx.now.Add(time.Hour), DeploymentDigest: pin,
		Session: w.Session{Endpoint: "https://example.invalid", Workspace: "space", Environment: "env", Published: true, Token: "synthetic"},
		GrantID: "grant", ProjectRef: "project", TestPlanRef: "suite", Tests: []v.Test{{TestRef: "test", TestVersion: "v1"}}, Runs: []v.Run{run}}
	posts := 0
	state := "queued"
	tr := transport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" {
			posts++
		}
		body := `{"operationId":"op","workspaceId":"space","environmentId":"env","projectRef":"project","testPlanRef":"suite","testRef":"test","testVersion":"v1","deploymentDigest":"` + pin + `","runId":"run","attemptId":"one","state":"` + state + `"}`
		if r.URL.Path == "/api/runs" {
			body = "[" + body + "]"
		}
		if strings.HasSuffix(r.URL.Path, "/artifacts") {
			body = `[{"runId":"run","attemptId":"one","ref":"artifact","authorized":true}]`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	checks := 0
	var c resolution.Config
	a, err := Bind(&c, Options{DB: pool{tx}, HTTP: &http.Client{Transport: tr}, Endpoint: o.Session.Endpoint,
		Check: func(context.Context, pgx.Tx, platform.Scope, v.Subject, Request) (Observation, error) { return o, nil },
		Worker: func(context.Context, platform.Scope, v.Subject, []v.Run) (qa.Worker, error) {
			return qa.Worker{Job: queue.Job{ID: "job", Stage: "verification", Ticket: u.TicketID, Version: u.VersionID, Revision: u.SourceRevision}, Authority: &authority.Authority{},
				Proofs: proof.Store{ProofTTL: time.Minute, Check: func(context.Context, pgx.Tx, platform.Scope, v.Subject, proof.Access) ([]string, error) {
					checks++
					return nil, v.ErrDenied
				}}}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Published(ctx, tx, s, u); err != nil {
		t.Fatal(err)
	}
	o.Scope.UserID.Valid = false
	if _, err = c.Whippet.Start(ctx, s, u, test); err == nil || posts != 0 || tx.token != 0 {
		t.Fatal("cross-scope dispatch")
	}
	o.Scope = s
	x, err := c.Whippet.Start(ctx, s, u, test)
	if err != nil || x.State != "pending" {
		t.Fatal(x, err)
	}
	if _, err = c.Whippet.Start(ctx, s, u, test); err == nil {
		t.Fatal("duplicate start")
	}
	x, err = c.Whippet.Lookup(ctx, s, u, test)
	if err != nil || posts != 1 {
		t.Fatal(err, posts)
	}
	tx.r.Runs[0] = x
	state = "passed"
	got, err := c.Whippet.Read(ctx, s, u, x)
	if err != nil || !equalRun(got, run) {
		t.Fatal(got, err)
	}
	validate := func() error { return c.ValidateRuns(ctx, tx, s, u, []v.Run{got}, v.Attestation{}) }
	if err = validate(); err != nil {
		t.Fatal(err)
	}
	tx.r.Runs = []v.Run{run}
	tx.r.QAIntent = v.QAKey(u, tx.r.Runs)
	if _, err = c.RecoverQA(ctx, s, u, tx.r.QAIntent); err != qa.ErrPending || checks != 0 {
		t.Fatal("recovery without task", err)
	}
	if _, err = c.QA.Assess(ctx, s, u, tx.r.Runs); err != v.ErrDenied || checks != 1 {
		t.Fatal("first dispatch must reach authorization", err)
	}
	if _, err = c.RecoverQA(ctx, s, u, "unknown"); err != v.ErrStale {
		t.Fatal("unknown key", err)
	}
	if err = c.ValidateRuns(ctx, tx, s, u, tx.r.Runs, v.Attestation{Actor: tx.r.Actor}); err == nil {
		t.Fatal("missing proof")
	}
	o.Runs[0].ArtifactRefs = []string{"unauthorized"}
	if validate() == nil {
		t.Fatal("artifact drift")
	}
	o.Runs[0] = run
	o.Runs[0].AttemptRef = "other"
	if validate() == nil {
		t.Fatal("attempt drift")
	}
	o.Runs[0] = run
	o.ObservedAt = tx.now.Add(-61 * time.Second)
	if validate() == nil {
		t.Fatal("stale")
	}
	o.ObservedAt = tx.now
	o.Session.Published = false
	if _, err = c.Published(ctx, tx, s, u); err == nil {
		t.Fatal("unpublished")
	}
	tx.r.QAIntent = ""
	tx.r.Runs = []v.Run{x}
	tx.r.State = "cancelling"
	tx.attempts = 2
	state = "canceled"
	stopped, err := c.Whippet.Cancel(ctx, s, u, x)
	if err != nil || stopped.State != "cancelled" {
		t.Fatal(stopped, err)
	}
	if _, err = c.Whippet.Cancel(ctx, s, u, x); err == nil {
		t.Fatal("duplicate cancel")
	}
	if _, err = a.ConfirmCancel(ctx, s, u, x); err != nil || posts != 2 {
		t.Fatal(err, posts)
	}
}

func TestAttempt(t *testing.T) {
	r := v.Run{RunRef: "run", AttemptRef: "first"}
	for state, want := range map[string]string{"plan": "inconclusive", "canceling": "cancelling", "canceled": "cancelled"} {
		x := r
		x.State = state
		got, err := sameAttempt(r, x, nil)
		if err != nil || got.State != want {
			t.Fatal(state, got, err)
		}
	}
	x := r
	x.AttemptRef = "later"
	x.State = "canceled"
	if _, err := sameAttempt(r, x, nil); err != w.ErrUnconfirmed {
		t.Fatal("wrong attempt", err)
	}
}

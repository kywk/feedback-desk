package workflow_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"collie/internal/adapters"
	"collie/internal/auth"
	"collie/internal/cases"
	"collie/internal/intake"
	"collie/internal/queue"
	"collie/internal/workflow"
)

type source struct {
	adapters.Adapter
	c          adapters.Connection
	ticket     adapters.Ticket
	actor      string
	page       adapters.Page[adapters.Event]
	cursor     string
	sent       int
	beforeRead func()
}

func (s *source) Connection() adapters.Connection { return s.c }
func (s *source) GetCapabilities(context.Context) (adapters.Capabilities, error) {
	return adapters.Capabilities{ReadTicket: true, ReadComments: true, PublicComment: true, Events: true, Polling: true, ConditionalWrite: true}, nil
}
func (s *source) GetTicket(context.Context, string) (adapters.Ticket, error) {
	if s.beforeRead != nil {
		s.beforeRead()
	}
	return s.ticket, nil
}
func (s *source) ResolveActor(context.Context, adapters.Event) (adapters.Actor, error) {
	return adapters.Actor{Scope: s.c.Scope, AccountID: s.actor, Visibility: adapters.Public}, nil
}
func (s *source) ReconcileChanges(_ context.Context, cursor string) (adapters.Page[adapters.Event], error) {
	s.cursor = cursor
	return s.page, nil
}
func (s *source) PostComment(context.Context, adapters.Target, adapters.Visibility, string) (adapters.Receipt, error) {
	s.sent++
	return adapters.Receipt{}, context.DeadlineExceeded
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Use a disposable, migrated DB with a fixture owner able to SET ROLE collie_app.
func TestPostgresFlow(t *testing.T) {
	dsn := os.Getenv("COLLIE_C2_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a disposable C2 database")
	}
	u, err := url.Parse(dsn)
	must(t, err)
	admin, err := sql.Open("pgx", dsn)
	must(t, err)
	defer admin.Close()
	q := u.Query()
	q.Set("role", "collie_app")
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	must(t, err)
	defer db.Close()
	ctx := t.Context()
	org := rand.Text()
	seed := func(stmt string) { t.Helper(); _, err := admin.ExecContext(ctx, stmt, org); must(t, err) }
	seed("INSERT INTO organizations VALUES($1,'demo')")
	seed("INSERT INTO projects VALUES($1,'p','demo')")
	seed("INSERT INTO project_members VALUES($1,'p','site','reader',true,false,false)")
	seed("INSERT INTO source_connections VALUES($1,'p','a','site',true,1),($1,'p','b','other',true,1)")
	c := adapters.Connection{Scope: adapters.Scope{OrganizationID: org, ProjectID: "p", SourceInstance: "site"}, ID: "a", ServiceAccountID: "bot"}
	s := &source{c: c, actor: "author", ticket: adapters.Ticket{Scope: c.Scope, ExternalID: "42", Revision: "r1", AuthorID: "author", Status: "open", Active: true, Visibility: adapters.Public}}
	f := workflow.Flow{DB: db, Source: s, Rules: intake.Rules{Connection: c, EnabledAt: time.Unix(1, 0), Mode: intake.Automatic}}
	event := adapters.Event{SchemaVersion: "1.0", EventID: "one", Type: "ticket.created", ExternalID: "42", SourceRevision: "r1", OccurredAt: "2026-01-01T00:00:00Z"}
	count := func(table string, want int) {
		t.Helper()
		var n int
		must(t, db.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE organization_id=$1", org).Scan(&n))
		if n != want {
			t.Fatalf("%s count %d want %d", table, n, want)
		}
	}
	id, err := f.Ingest(ctx, event)
	must(t, err)
	again, err := f.Ingest(ctx, event)
	must(t, err)
	if again != id || id == "" {
		t.Fatal("unstable receipt")
	}
	changed := event
	changed.ExternalID = "43"
	if _, err = f.Ingest(ctx, changed); !errors.Is(err, workflow.ErrConflict) {
		t.Fatal(err)
	}
	count("event_conflicts", 1)
	count("tickets", 1)
	s.page = adapters.Page[adapters.Event]{Items: []adapters.Event{event}, NextCursor: "after"}
	_, err = f.Poll(ctx)
	must(t, err)
	count("ticket_events", 2)
	count("work_items", 1)
	bad := event
	bad.OccurredAt = "2026-01-02T00:00:00Z"
	s.page.Items = []adapters.Event{bad}
	s.page.NextCursor = "bad"
	if _, err = f.Poll(ctx); !errors.Is(err, workflow.ErrConflict) {
		t.Fatal(err)
	}
	echo := event
	echo.Type = "comment.created"
	echo.CommentID = "msg"
	s.actor = "bot"
	s.page.Items = []adapters.Event{echo}
	s.page.NextCursor = "echo"
	_, err = f.Poll(ctx)
	must(t, err)
	if s.cursor != "after" {
		t.Fatal("advanced on conflict")
	}
	count("ticket_events", 3)
	count("work_items", 1)

	var wg sync.WaitGroup
	var leases [2]queue.Lease
	var errs [2]error
	start := make(chan struct{})
	for i, worker := range []string{"first", "second"} {
		wg.Go(func() { <-start; leases[i], errs[i] = f.Claim(ctx, worker, time.Minute) })
	}
	close(start)
	wg.Wait()
	if errs[0] != nil {
		errs[0], errs[1] = errs[1], errs[0]
		leases[0] = leases[1]
	}
	must(t, errs[0])
	if !errors.Is(errs[1], sql.ErrNoRows) {
		t.Fatalf("second claim %v", errs[1])
	}
	old := leases[0]
	seed("UPDATE work_items SET lease_until=now() WHERE organization_id=$1")
	l, err := queue.Claim(ctx, db, c, old.Owner, time.Minute)
	must(t, err)
	if l.Token <= old.Token || !errors.Is(queue.Finish(ctx, db, old), queue.ErrFenced) {
		t.Fatal("stale lease")
	}
	a := adapters.WriteAccess{Connection: c, PublicComment: true, InternalComment: true}
	op := workflow.Operation{Key: "reply", Comment: "demo", Visibility: adapters.Public}
	if _, err = f.Write(ctx, old, a, op, nil); !errors.Is(err, queue.ErrFenced) {
		t.Fatal(err)
	}
	s.ticket.Active = false
	if _, err = f.Write(ctx, l, a, op, nil); !errors.Is(err, adapters.ErrDenied) {
		t.Fatal(err)
	}
	s.ticket.Active = true
	if s.sent != 0 {
		t.Fatal("sent before authorization")
	}
	if _, err = f.Write(ctx, l, a, op, nil); !errors.Is(err, workflow.ErrUnconfirmed) {
		t.Fatal(err)
	}
	if !errors.Is(queue.Finish(ctx, db, l), queue.ErrFenced) {
		t.Fatal("finished unresolved operation")
	}
	lookup := func(_ context.Context, target adapters.Target, hash string) (adapters.Receipt, error) {
		if target.OperationKey != "reply" || hash == "" {
			t.Fatal("wrong lookup")
		}
		return adapters.Receipt{ExternalID: "external"}, nil
	}
	recovered, err := f.Reconcile(ctx, l, op.Key, lookup)
	must(t, err)
	if recovered.ExternalID != "external" {
		t.Fatal("lookup-only recovery failed")
	}
	for range 2 {
		r, err := f.Write(ctx, l, a, op, lookup)
		must(t, err)
		if r.ExternalID != "external" || s.sent != 1 {
			t.Fatal("duplicate or missing result")
		}
	}
	op.Comment = "other"
	if _, err = f.Write(ctx, l, a, op, lookup); !errors.Is(err, workflow.ErrConflict) {
		t.Fatal(err)
	}
	must(t, queue.Finish(ctx, db, l))

	s.c.ID = "b"
	s.c.SourceInstance = "other"
	s.ticket.Scope = s.c.Scope
	f.Rules.Connection = s.c
	s.actor = "author"
	_, err = f.Ingest(ctx, event)
	must(t, err)
	count("tickets", 2)
	l, err = queue.Claim(ctx, db, s.c, "worker", time.Minute)
	must(t, err)
	a.Connection = s.c
	op.Key = "second"
	private := workflow.Operation{Key: "private", Visibility: adapters.Internal, Comment: "demo"}
	if _, err = f.Write(ctx, l, a, private, nil); !errors.Is(err, adapters.ErrDenied) || s.sent != 1 {
		t.Fatal("internal disclosure")
	}
	a.Transitions = []string{"resolve"}
	if _, err = f.Write(ctx, l, a, workflow.Operation{Key: "transition", Transition: "resolve"}, nil); !errors.Is(err, adapters.ErrDenied) {
		t.Fatal("illegal transition")
	}
	s.beforeRead = func() { seed("UPDATE source_connections SET writer_epoch=2 WHERE organization_id=$1 AND id='b'") }
	if _, err = f.Write(ctx, l, a, op, nil); !errors.Is(err, queue.ErrFenced) || s.sent != 1 {
		t.Fatalf("writer fence %v", err)
	}
	seed("INSERT INTO cases VALUES($1,'p','case')")
	seed("INSERT INTO case_links(organization_id,project_id,id,case_id,ticket_id,proposed_by) SELECT $1,'p',connection_id,'case',id,'proposer' FROM tickets WHERE organization_id=$1")
	actor := auth.VerifiedIdentity{OrganizationID: org, SourceInstance: "site", AccountID: "reader"}
	visible := func(want int) {
		t.Helper()
		links, err := cases.Visible(ctx, db, actor, org, "p", "case", func(_ context.Context, _ auth.VerifiedIdentity, t cases.Ticket) bool {
			return t.SourceInstance == "site"
		})
		must(t, err)
		if len(links) != want {
			t.Fatalf("visible links %d", len(links))
		}
	}
	visible(0)
	seed("UPDATE case_links SET confirmed_by='reviewer',valid_from=now() WHERE organization_id=$1")
	visible(1)
	seed("UPDATE case_links SET valid_until=now() WHERE organization_id=$1")
	visible(0)
	if _, err = cases.Visible(ctx, db, actor, "other", "p", "case", nil); !errors.Is(err, auth.ErrDenied) {
		t.Fatal(err)
	}
}

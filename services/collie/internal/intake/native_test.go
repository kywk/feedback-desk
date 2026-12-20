package intake

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type testNative struct {
	native.Adapter
	fail, seen        string
	afterPoll         func()
	page              source.Page
	authorized, match bool
}

func (*testNative) Kind() string { return "gitlab" }
func (a *testNative) Changes(_ context.Context, _ source.Reference, cursor string) (source.Page, error) {
	a.seen = cursor
	return a.page, nil
}
func (a *testNative) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	return source.Snapshot{TicketID: r.ExternalID, Version: "v1", Summary: "test", Description: "body", ReporterRef: "demo", Control: "active", SourceState: "open", Status: "open", Labels: []string{"ready"}}, nil
}
func (a *testNative) MatchesQuery(_ context.Context, b source.Binding, r source.Snapshot, q string) (bool, error) {
	if r.TicketID == a.fail || q != "test" || b.Actor != "verified" || r.TicketID != b.ExternalID || r.Version != "v1" {
		return false, source.Hidden
	}
	return a.match, nil
}
func (a *testNative) Poll(_ context.Context, _ source.Reference, cursor string) ([]decision, string, error) {
	a.seen = cursor
	if a.afterPoll != nil {
		a.afterPoll()
	}
	var events []decision
	for _, c := range a.page.Changes {
		events = append(events, decision{c, a.authorized})
	}
	return events, a.page.NextCursor, nil
}

func TestNativeProof(t *testing.T) {
	ctx := context.Background()
	a := &testNative{match: true}
	s := Sync{Reader: a}
	b := source.Binding{Reference: source.Reference{Kind: "gitlab", Actor: "verified", ExternalID: "7"}, Trigger: "command", Filters: map[string]any{"query": "test"}}
	r, _ := a.Read(ctx, b.Reference)
	if ok, e := s.matches(ctx, b, r); !ok || e != nil {
		t.Fatal(ok, e)
	}
	b.Filters["labels"] = []any{"missing"}
	if ok, _ := s.matches(ctx, b, r); ok {
		t.Fatal("query bypassed filter")
	}
	delete(b.Filters, "labels")
	s.Reader = struct{ native.Adapter }{a}
	if _, e := s.matches(ctx, b, r); !errors.Is(e, source.Hidden) {
		t.Fatal("unverified query")
	}
	a.page = source.Page{Changes: []source.Change{{Kind: "analysis.requested"}}, NextCursor: "next"}
	a.authorized = true
	p, auth, e := WithPoll(a).PollAuthorized(ctx, b.Reference, "prior")
	if e != nil || len(auth) != 1 || !auth[0] || p.Changes[0].Kind != "analysis.requested" || p.NextCursor != "next" || a.seen != "prior" {
		t.Fatal("lost decision")
	}
}

func TestFreshNativeSync(t *testing.T) {
	if len(os.Getenv("R5_FRESH")) != 64 {
		t.Skip("requires isolated database")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("R5_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" {
		t.Fatal("fixture required")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	must(e)
	defer p.Close()
	var empty bool
	must(p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty))
	if !empty {
		t.Fatal("fresh database required")
	}
	org, ws, u, om, wm, conn, g, b, project, ext := id(), id(), id(), id(), id(), id(), id(), id(), id(), id()
	scope := source.Scope{Pool: p, Org: org, Workspace: ws, User: u}
	run := func(query string, args ...any) {
		t.Helper()
		must(scope.Within(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, query, args...); return e }))
	}
	run("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	run("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	run("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", u)
	run("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
	run("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
	run("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, ws, wm)
	run("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'site','verified',now())", id(), org, ws, wm)
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'gitlab','demo','https://test.invalid','site',true,'healthy')", conn, org)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read,sync,comment,webhook}')", g, org, ws, conn, project)
	run("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'gitlab','hybrid','label','{\"filters\":{\"query\":\"test\"},\"trigger\":{\"value\":\"ready\"}}','{read,sync,comment,webhook}',now()-interval '1 hour',1)", b, org, ws, g)
	run("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", id(), org, ws)
	a := &testNative{match: true, authorized: true, fail: "10"}
	s := Sync{Scope: scope, Binding: b, Reader: WithPoll(a)}
	c := source.Change{EventID: "first", TicketID: "7", SourceRevision: "v1", Kind: "ticket.updated", OccurredAt: time.Now().UTC()}
	d := c
	d.EventID = "second"
	failed := d
	failed.EventID = "third"
	failed.TicketID = "10"
	a.page = source.Page{Changes: []source.Change{c, d, failed}, NextCursor: "cursor1"}
	if e = s.Due(ctx); !errors.Is(e, source.Hidden) {
		t.Fatal(e)
	}
	first, e := s.Lookup(ctx, Poll, c)
	must(e)
	if first.Job == "" {
		t.Fatal("no job")
	}
	a.fail = ""
	must(s.Due(ctx))
	if a.seen != "" {
		t.Fatal("advanced partial page")
	}
	replay, e := s.Receive(ctx, Push, c, true)
	must(e)
	second, e := s.Lookup(ctx, Poll, d)
	must(e)
	if replay != first || second.Job != first.Job {
		t.Fatal("duplicate")
	}
	d.EventID = "echo"
	d.TicketID = "8"
	a.authorized = false
	a.page = source.Page{Changes: []source.Change{d}, NextCursor: "cursor2"}
	must(s.Pull(ctx, ""))
	if a.seen != "cursor1" {
		t.Fatal("lost cursor")
	}
	echo, e := s.Lookup(ctx, Poll, d)
	must(e)
	if echo.Ticket == "" || echo.Job != "" {
		t.Fatal("echo")
	}
	a.match = false
	a.authorized = true
	d.EventID = "filtered"
	d.TicketID = "11"
	a.page = source.Page{Changes: []source.Change{d}, NextCursor: "cursor3"}
	must(s.Pull(ctx, ""))
	ignored, e := s.Lookup(ctx, Poll, d)
	must(e)
	if ignored.Receipt == "" || ignored.Ticket != "" || ignored.Job != "" {
		t.Fatal("query mismatch admitted")
	}
	a.match = true
	a.afterPoll = func() { run("update source_bindings set writer_epoch=writer_epoch+1 where id=$1", b) }
	d.EventID = "stale"
	a.page = source.Page{Changes: []source.Change{d}, NextCursor: "cursor4"}
	if e = s.Pull(ctx, ""); !errors.Is(e, Conflict) {
		t.Fatal("stale authority", e)
	}
	a.afterPoll = nil
	if _, e = s.Lookup(ctx, Poll, d); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("stale receipt", e)
	}
	must(s.Due(ctx))
	if a.seen != "" {
		t.Fatal("cursor reused after epoch change")
	}
	op := ext
	run(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result) values($1,$2,$3,$4,'import','importSource',$5,'test','accepted','{"range":{"from":"2025-01-01T00:00:00Z","until":"2025-01-02T00:00:00Z"}}')`, op, org, ws, u, b)
	c.EventID = "history"
	c.TicketID = "9"
	c.OccurredAt = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	d = c
	d.EventID = "excluded"
	d.OccurredAt = c.OccurredAt.Add(24 * time.Hour)
	a.authorized = true
	a.page = source.Page{Changes: []source.Change{c, d}, NextCursor: "import1"}
	must(s.Pull(ctx, op))
	if a.seen != "" {
		t.Fatal("shared cursor")
	}
	history, e := s.Lookup(ctx, Poll, c)
	must(e)
	if history.Ticket == "" || history.Job != "" {
		t.Fatal("import")
	}
	if _, e = s.Lookup(ctx, Poll, d); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal(e)
	}
	if e = s.Pull(ctx, op); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("import still pending", e)
	}
}

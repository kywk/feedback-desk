package intake_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"collie/internal/adapters"
	"collie/internal/auth"
	"collie/internal/cases"
	"collie/internal/intake"
	"collie/internal/queue"
	"collie/internal/workflow"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func verify(t *testing.T, db *sql.DB, query, want string) {
	t.Helper()
	var got string
	check(t, db.QueryRowContext(t.Context(), query).Scan(&got))
	if got != want {
		t.Fatalf("%s: got %q, want %q", query, got, want)
	}
	t.Log(got)
}

func openDB(t *testing.T) *sql.DB {
	url := os.Getenv("COLLIE_QA_URL")
	if url == "" {
		t.Skip("run bash test/intake/run.sh")
	}
	db, err := sql.Open("pgx", url)
	check(t, err)
	t.Cleanup(func() { db.Close() })
	verify(t, db, `SELECT current_user WHERE session_user=current_user AND
 current_setting('server_version_num')::int >= 170000 AND
 NOT has_schema_privilege('public','CREATE') AND
 NOT has_table_privilege('source_connections','UPDATE') AND
 NOT has_table_privilege('operation_receipts','DELETE')`, "collie_app")
	return db
}

type site struct {
	adapters.Adapter
	binding adapters.Connection
	ticket  adapters.Ticket
	page    adapters.Page[adapters.Event]
	cursor  string
	post    func(adapters.Target)
}

func connect(db *sql.DB, id string) (workflow.Flow, *site) {
	c := adapters.Connection{Scope: adapters.Scope{OrganizationID: "qa", ProjectID: "p", SourceInstance: id}, ID: id, ServiceAccountID: "bot"}
	s := &site{binding: c, ticket: adapters.Ticket{Scope: c.Scope, ExternalID: "42", Revision: "r1", AuthorID: "user", Status: "open", Active: true, Visibility: adapters.Public, AllowedTransitions: []string{"close"}}}
	return workflow.Flow{DB: db, Source: s, Rules: intake.Rules{Connection: c, Mode: intake.Automatic, EnabledAt: time.Unix(1, 0)}}, s
}
func (s *site) Connection() adapters.Connection { return s.binding }
func (s *site) GetCapabilities(context.Context) (adapters.Capabilities, error) {
	return adapters.Capabilities{ReadTicket: true, ReadComments: true, Events: true, Polling: true, PublicComment: true, ConditionalWrite: true}, nil
}
func (s *site) GetTicket(_ context.Context, id string) (adapters.Ticket, error) {
	if id != s.ticket.ExternalID {
		return adapters.Ticket{}, sql.ErrNoRows
	}
	return s.ticket, nil
}
func (s *site) ResolveActor(_ context.Context, e adapters.Event) (adapters.Actor, error) {
	id := "user"
	if e.CommentID == "reply-1" {
		id = "bot"
	}
	return adapters.Actor{Scope: s.binding.Scope, AccountID: id, Visibility: adapters.Public}, nil
}
func (s *site) ReconcileChanges(_ context.Context, cursor string) (adapters.Page[adapters.Event], error) {
	s.cursor = cursor
	return s.page, nil
}
func (s *site) PostComment(_ context.Context, target adapters.Target, v adapters.Visibility, body string) (adapters.Receipt, error) {
	if s.post == nil || v != adapters.Public || body != "ok" {
		panic("unexpected source write")
	}
	s.post(target)
	return adapters.Receipt{}, context.DeadlineExceeded
}

var reply = workflow.Operation{Key: "reply", Visibility: adapters.Public, Comment: "ok"}

type delivery struct {
	Lease  queue.Lease
	Target adapters.Target
}

// 子程序在模擬來源收下留言後等候回覆。父程序只在收到完整目標後中斷它。
func TestClaimProcess(t *testing.T) {
	if os.Getenv("COLLIE_QA_CHILD") != "1" {
		t.Skip("child only")
	}
	f, s := connect(openDB(t), "a")
	l, err := f.Claim(t.Context(), "original", 3*time.Second)
	check(t, err)
	s.post = func(target adapters.Target) {
		check(t, json.NewEncoder(os.Stdout).Encode(delivery{l, target}))
		time.Sleep(20 * time.Second) // 超過父程序的 15 秒期限，避免無計時器的等待。
	}
	_, err = f.Write(t.Context(), l, adapters.WriteAccess{Connection: s.binding, PublicComment: true}, reply, nil)
	t.Fatalf("write returned before interruption: %v", err)
}

func interrupt(t *testing.T) delivery {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestClaimProcess$")
	cmd.Env = append(os.Environ(), "COLLIE_QA_CHILD=1")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	check(t, err)
	check(t, cmd.Start())
	var d delivery
	decodeErr := json.NewDecoder(out).Decode(&d)
	killErr := cmd.Process.Kill()
	err = cmd.Wait()
	check(t, decodeErr)
	check(t, killErr)
	if err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("child: %v", err)
	}
	return d
}

func recoverLease(t *testing.T, f workflow.Flow, old queue.Lease) queue.Lease {
	ctx := t.Context()
	_, err := f.Claim(ctx, "early", time.Minute)
	expect(t, err, sql.ErrNoRows)
	// 以資料庫時間等自然到期，不改寫租約。
	_, err = f.DB.ExecContext(ctx, `SELECT pg_sleep(greatest(0,extract(epoch FROM lease_until-clock_timestamp()))) FROM work_items WHERE id=$1`, old.ID)
	check(t, err)
	type result struct {
		l   queue.Lease
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, id := range []string{"first", "second"} {
		go func() { <-start; l, err := f.Claim(ctx, id, time.Minute); results <- result{l, err} }()
	}
	close(start)
	win, lose := <-results, <-results
	if win.err != nil {
		win, lose = lose, win
	}
	check(t, win.err)
	expect(t, lose.err, sql.ErrNoRows)
	if win.l.ID != old.ID || win.l.Token != old.Token+1 {
		t.Fatal("wrong replacement lease")
	}
	expect(t, queue.Finish(ctx, f.DB, old), queue.ErrFenced)
	return win.l
}

func TestRecovery(t *testing.T) {
	db := openDB(t)
	ctx := t.Context()
	a, s := connect(db, "a")
	b, other := connect(db, "b")
	event := adapters.Event{SchemaVersion: "1.0", EventID: "create", Type: "ticket.created", ExternalID: "42", SourceRevision: "r1", OccurredAt: "2026-01-01T00:00:00Z"}
	// 首頁空白。漏接推播後，來源無法確認可見性，不得越過漏件。
	s.page.NextCursor = "start"
	_, err := a.Poll(ctx)
	check(t, err)
	s.page = adapters.Page[adapters.Event]{Items: []adapters.Event{event}, NextCursor: "after"}
	s.ticket.Visibility = ""
	_, err = a.Poll(ctx)
	expect(t, err, intake.ErrDenied)
	const cursor = "SELECT cursor_value||':'||version FROM source_cursors"
	verify(t, db, cursor, "start:1")
	verify(t, db, "SELECT count(*) FROM ticket_events", "0")
	s.ticket.Visibility = adapters.Public
	ids, err := a.Poll(ctx)
	check(t, err)
	if s.cursor != "start" || len(ids) != 1 || ids[0] == "" {
		t.Fatal("missed event not recovered")
	}
	verify(t, db, cursor, "after:2")
	again, err := a.Poll(ctx)
	check(t, err)
	if s.cursor != "after" || len(again) != 1 || again[0] != ids[0] {
		t.Fatal("unstable poll receipt")
	}
	verify(t, db, cursor, "after:3")
	push, err := a.Ingest(ctx, event)
	check(t, err)
	replay, err := a.Ingest(ctx, event)
	check(t, err)
	if push == "" || replay != push {
		t.Fatal("unstable push receipt")
	}
	conflict := event
	conflict.SourceRevision = "r2"
	_, err = a.Ingest(ctx, conflict)
	expect(t, err, workflow.ErrConflict)
	verify(t, db, "SELECT count(*) FROM event_conflicts", "1")
	verify(t, db, "SELECT count(*) FROM work_items", "1")

	d := interrupt(t)
	if d.Target != (adapters.Target{Scope: s.binding.Scope, ExternalID: "42", ExpectedRevision: "r1", OperationKey: reply.Key}) {
		t.Fatal("wrong source target")
	}
	const state = `SELECT concat_ws(':',w.state,w.lease_token,r.state,r.external_result_id)
 FROM work_items w JOIN operation_receipts r ON w.id=r.work_id WHERE operation_key='reply'`
	verify(t, db, state, "leased:1:reconciling")
	l := recoverLease(t, a, d.Lease)
	access := adapters.WriteAccess{Connection: s.binding, PublicComment: true}
	_, err = a.Write(ctx, d.Lease, access, reply, nil)
	expect(t, err, queue.ErrFenced)
	_, err = a.Write(ctx, l, access, reply, nil)
	expect(t, err, workflow.ErrUnconfirmed)
	verify(t, db, state, "leased:2:manual")
	expect(t, queue.Finish(ctx, db, l), queue.ErrFenced)
	var digest string
	check(t, db.QueryRowContext(ctx, "SELECT request_digest FROM operation_receipts WHERE operation_key='reply'").Scan(&digest))
	r, err := a.Reconcile(ctx, l, reply.Key, func(_ context.Context, target adapters.Target, hash string) (adapters.Receipt, error) {
		if target != d.Target || hash == "" || hash != digest {
			t.Fatal("wrong receipt lookup")
		}
		return adapters.Receipt{ExternalID: "reply-1"}, nil
	})
	check(t, err)
	cached, err := a.Write(ctx, l, access, reply, nil)
	check(t, err)
	if cached.ExternalID != "reply-1" || cached != r {
		t.Fatal("wrong cached receipt")
	}
	check(t, queue.Finish(ctx, db, l))
	verify(t, db, state, "done:2:succeeded:reply-1")

	echo := event
	echo.Type, echo.EventID, echo.CommentID, echo.SourceRevision = "comment.created", "echo", "reply-1", "r2"
	s.ticket.Revision = "r2"
	_, err = a.Ingest(ctx, echo)
	check(t, err)
	verify(t, db, "SELECT count(*) FROM work_items", "1")
	second, err := b.Ingest(ctx, event)
	check(t, err)
	if second == push || second == "" {
		t.Fatal("receipt shared across sites")
	}
	verify(t, db, `SELECT string_agg(connection_id||'/'||external_id,',' ORDER BY connection_id)
 FROM tickets HAVING count(DISTINCT id)=2`, "a/42,b/42")
	verify(t, db, "SELECT count(DISTINCT receipt_id) FROM ticket_events", "4")
	t.Run("E16", func(t *testing.T) { checkCases(t, db) })
	t.Run("E18", func(t *testing.T) { checkDenied(t, b, other) })
}

func checkCases(t *testing.T, db *sql.DB) {
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `INSERT INTO cases VALUES ('qa','p','pair');
 INSERT INTO case_links(organization_id,project_id,id,case_id,ticket_id,proposed_by)
 SELECT organization_id,project_id,connection_id,'pair',id,'qa' FROM tickets`)
	check(t, err)
	actor := auth.VerifiedIdentity{OrganizationID: "qa", SourceInstance: "a", AccountID: "reader"}
	read := func(_ context.Context, u auth.VerifiedIdentity, x cases.Ticket) bool {
		return x.SourceInstance == u.SourceInstance
	}
	links, err := cases.Visible(ctx, db, actor, "qa", "p", "pair", read)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("proposal visible")
	}
	_, err = db.ExecContext(ctx, "UPDATE case_links SET confirmed_by='reviewer',valid_from=now() WHERE case_id='pair'")
	check(t, err)
	links, err = cases.Visible(ctx, db, actor, "qa", "p", "pair", read)
	check(t, err)
	if len(links) != 1 || links[0].ConnectionID != "a" {
		t.Fatal("cross-site disclosure")
	}
	for _, scope := range [][2]string{{"other", "p"}, {"qa", "q"}} {
		_, err = cases.Visible(ctx, db, actor, scope[0], scope[1], "pair", read)
		expect(t, err, auth.ErrDenied)
	}
}

func checkDenied(t *testing.T, f workflow.Flow, s *site) {
	ctx := t.Context()
	l, err := f.Claim(ctx, "limited", time.Minute)
	check(t, err)
	access := adapters.WriteAccess{Connection: s.binding, InternalComment: true, PublicComment: true, Transitions: []string{"close"}}
	for _, scope := range [][2]string{{"other", "p"}, {"qa", "q"}} {
		wrong := access
		wrong.Connection.OrganizationID, wrong.Connection.ProjectID = scope[0], scope[1]
		_, err = f.Write(ctx, l, wrong, workflow.Operation{Key: "wrong", Visibility: adapters.Public, Comment: "ok"}, nil)
		expect(t, err, adapters.ErrDenied)
	}
	verify(t, f.DB, "SELECT count(*) FROM operation_receipts WHERE operation_key='wrong'", "0")
	for _, op := range []workflow.Operation{
		{Key: "internal", Visibility: adapters.Internal, Comment: "private"},
		{Key: "close", Transition: "close"},
	} {
		_, err = f.Write(ctx, l, access, op, nil)
		expect(t, err, adapters.ErrDenied)
	}
	s.ticket.Active = false
	_, err = f.Write(ctx, l, access, workflow.Operation{Key: "closed", Visibility: adapters.Public, Comment: "ok"}, nil)
	expect(t, err, adapters.ErrDenied)
	verify(t, f.DB, "SELECT count(*) FROM operation_receipts WHERE state='succeeded'", "1")
	var states string
	check(t, f.DB.QueryRowContext(ctx, `SELECT coalesce(string_agg(operation_key||':'||state,',' ORDER BY operation_key),'')
 FROM operation_receipts WHERE operation_key<>'reply'`).Scan(&states))
	t.Log("denied receipts", states)
	if err := queue.Finish(ctx, f.DB, l); err != nil {
		expect(t, err, queue.ErrFenced)
		t.Log("C2-04: denied operations prevent Finish", err)
	}
}

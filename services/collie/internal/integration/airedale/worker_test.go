package airedale

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/intake"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFreshWorker(t *testing.T) {
	if len(os.Getenv("T10_FRESH")) != 64 {
		t.Skip("requires isolated database")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T10_URL"))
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
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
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
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','demo','https://test.invalid','site',true,'healthy')", conn, org)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read,sync,comment,webhook}')", g, org, ws, conn, project)
	run("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'airedale','hybrid','automatic','{}','{read,sync,comment,webhook}',now()-interval '1 hour',1)", b, org, ws, g)
	run("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", id(), org, ws)
	a := Reader{Origin: "https://test.invalid", TokenDir: t.TempDir()}
	dir := filepath.Join(a.TokenDir, conn)
	must(os.Mkdir(dir, 0700))
	must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("%x", sha256.Sum256([]byte("verified")))), []byte("test"), 0600))
	version, status, key, remote := "v1", "open", "", id()
	tag := `"original"`
	posts := 0
	changes := `{"changes":[],"nextCursor":"opaque"}`
	a.transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("delegation")
		}
		code := 200
		body := fmt.Sprintf(`{"ticketId":%q,"version":%q,"sourceState":%q,"summary":"demo","description":"body","reporterRef":"verified","control":"active"}`, ext, version, status)
		if strings.HasSuffix(r.URL.Path, "/changes") {
			body = changes
		}
		if r.Method == "POST" {
			posts++
			raw, e := io.ReadAll(r.Body)
			must(e)
			if string(raw) != `{"body":"hello","visibility":"public"}` || r.Header.Get("If-Match") != `"original"` || !strings.HasSuffix(r.URL.Path, "/messages") {
				t.Fatal("message")
			}
			if posts == 1 {
				key = r.Header.Get("Idempotency-Key")
				return nil, io.ErrUnexpectedEOF
			}
			if key == "" || key != r.Header.Get("Idempotency-Key") {
				t.Fatal("changed operation")
			}
			code = 202
			body = fmt.Sprintf(`{"operationId":%q,"resourceId":%q,"state":"recorded"}`, remote, ext)
		}
		return &http.Response{Header: http.Header{"Etag": {tag}}, StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	sync := intake.Sync{Scope: scope, Binding: b, Reader: a}
	must(sync.Due(ctx))
	c := source.Change{EventID: "first", TicketID: ext, SourceRevision: version, Kind: "ticket.created", OccurredAt: time.Now()}
	first, e := sync.Receive(ctx, intake.Push, c, true)
	must(e)
	duplicate, e := sync.Receive(ctx, intake.Push, c, true)
	must(e)
	if first != duplicate || first.Job == "" {
		t.Fatal("event replay")
	}
	ack, e := sync.Lookup(ctx, intake.Push, c)
	must(e)
	if ack != first {
		t.Fatal("lookup")
	}
	c.Kind = "ticket.updated"
	if _, e = sync.Receive(ctx, intake.Push, c, true); !errors.Is(e, intake.Conflict) {
		t.Fatal("conflict", e)
	}
	c.EventID = "poll"
	other, e := sync.Receive(ctx, intake.Poll, c, true)
	must(e)
	if other.Job != first.Job {
		t.Fatal("cross channel")
	}
	q := queue.Store{Scope: scope, Reader: a, TTL: 10 * time.Second, Limit: 1, MaxAttempts: 2}
	schedule := func(stage string, priority int, delay time.Duration) {
		must(scope.Within(ctx, func(tx pgx.Tx) error {
			_, e := queue.Schedule(ctx, tx, first.Version, stage, priority, delay)
			return e
		}))
	}
	schedule("later", 100, time.Hour)
	schedule("urgent", 10, 0)
	type result struct {
		j queue.Job
		e error
	}
	ready := make(chan struct{})
	done := make(chan result, 2)
	for _, owner := range []string{"a", "b"} {
		go func() { <-ready; j, e := q.Claim(ctx, owner); done <- result{j, e} }()
	}
	close(ready)
	x, y := <-done, <-done
	if x.e != nil {
		x, y = y, x
	}
	must(x.e)
	if x.j.Stage != "urgent" || !errors.Is(y.e, pgx.ErrNoRows) {
		t.Fatal("race", x.j.Stage, y.e)
	}
	must(q.Heartbeat(ctx, x.j))
	forged := x.j
	forged.Owner = "not-owner"
	if q.Complete(ctx, forged, nil) == nil {
		t.Fatal("wrong owner")
	}
	if q.Complete(ctx, x.j, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "update tickets set control='manual_takeover'")
		return err
	}) == nil {
		t.Fatal("guard rollback")
	}
	must(q.Fail(ctx, x.j, false))
	j, e := q.Claim(ctx, "b")
	must(e)
	if j.ID != first.Job {
		t.Fatal("backoff")
	}
	write := func(j queue.Job) error {
		return scope.Within(ctx, func(tx pgx.Tx) error {
			return (ticket.Writer{TicketID: j.Ticket, InputID: j.Version, JobID: j.ID, Owner: j.Owner, Token: j.Token, Epoch: j.Epoch}).CheckWrite(ctx, tx)
		})
	}
	must(write(j))
	for _, field := range []struct{ deny, restore string }{
		{"update external_accounts set verified_at=null", "update external_accounts set verified_at=now()"},
		{"update policies set enabled=false", "update policies set enabled=true"},
	} {
		run(field.deny)
		if !errors.Is(write(j), pgx.ErrNoRows) || q.Validate(ctx, j) == nil {
			t.Fatal(field.deny)
		}
		run(field.restore)
	}
	run("update connection_grants set revoked_at=now()")
	if !errors.Is(write(j), pgx.ErrNoRows) || q.Validate(ctx, j) == nil {
		t.Fatal("revoked writer")
	}
	run("update connection_grants set revoked_at=null")
	must(q.Complete(ctx, j, nil))
	run("update work_items set available_at=now() where id=$1", x.j.ID)
	j, e = q.Claim(ctx, "b")
	must(e)
	if q.Complete(ctx, x.j, nil) == nil {
		t.Fatal("stale token")
	}
	must(q.Fail(ctx, j, false))
	assert := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		must(scope.Within(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, sql, args...).Scan(&ok) }))
		if !ok {
			t.Fatal(sql)
		}
	}
	assert("select state='quarantined' from work_items where id=$1", j.ID)
	schedule("expiry", 1, 0)
	q.TTL = 150 * time.Millisecond
	j, e = q.Claim(ctx, "a")
	must(e)
	time.Sleep(180 * time.Millisecond)
	if q.Complete(ctx, j, nil) == nil {
		t.Fatal("expiry")
	}
	if _, e = q.Claim(ctx, "b"); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("expiry claim", e)
	}
	assert("select state='reconciling' from work_items where id=$1", j.ID)
	recovered, e := q.Recovery(ctx)
	must(e)
	if recovered.ID != j.ID {
		t.Fatal("recovery")
	}
	must(q.Resolve(ctx, recovered, true))
	q.TTL = 10 * time.Second
	// Real T09 HTTP producer, memory-only source transport.
	sum := sha256.Sum256([]byte("admin"))
	run("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '5 minutes')", id(), u, base64.RawURLEncoding.EncodeToString(sum[:]))
	mux := http.NewServeMux()
	ticket.Register(mux, p, ticket.Config{Reader: a, Origin: "https://local.invalid", UploadDir: t.TempDir()})
	request := func(method, path, body, key, etag string, want int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/workspaces/"+ws+"/tickets/"+first.Ticket+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("If-Match", etag)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		var response map[string]any
		must(json.Unmarshal(w.Body.Bytes(), &response))
		return response
	}
	jobs := request("GET", "/jobs?eventId=first", "", "", "", 200)["items"].([]any)
	found := false
	for _, item := range jobs {
		row := item.(map[string]any)
		if row["jobId"] == first.Job && row["operationId"] == first.Receipt {
			found = true
		}
	}
	if !found {
		t.Fatal("missing source job")
	}
	send := func(key string) any {
		version := request("GET", "", "", "", "", 200)["version"].(string)
		return request("POST", "/messages", `{"body":"hello","visibility":"public"}`, key, fmt.Sprintf("%q", version), 202)["operationId"]
	}
	send("send")
	if e = q.Deliver(ctx, a); !errors.Is(e, source.Unknown) {
		t.Fatal("lost response", e)
	}
	assert("select state='reconciling' from operation_receipts where id=$1", key)
	run("update outbox_events set available_at=now()")
	tag = `"after-write"`
	restart := queue.Store{Scope: scope, TTL: 10 * time.Second, MaxAttempts: 2}
	must(restart.Deliver(ctx, a))
	assert("select count(*)=1 from operation_receipts r join outbox_events o on r.id::text=o.event_key where r.state='recorded' and r.external_ref=$1 and o.delivered_at is not null and attempts=2", remote)
	changed := send("changed")
	tag = `"same-revision-new-tag"`
	if !errors.Is(q.Deliver(ctx, a), queue.ErrFenced) || posts != 2 {
		t.Fatal("stale precondition")
	}
	assert("select state='failed' from operation_receipts where id=$1", changed)
	takeover := send("takeover")
	run("update tickets set control='manual_takeover'")
	if !errors.Is(q.Deliver(ctx, a), queue.ErrFenced) || posts != 2 {
		t.Fatal("takeover delivery")
	}
	assert("select state='failed' from operation_receipts where id=$1", takeover)
	run("update tickets set control='active'")
	revoked := send("revoked")
	run("update connection_grants set revoked_at=now()")
	if !errors.Is(q.Deliver(ctx, a), source.Hidden) || posts != 2 {
		t.Fatal("revoked delivery")
	}
	assert("select state='failed' from operation_receipts where id=$1", revoked)
	run("update connection_grants set revoked_at=null")
	stale := send("stale")
	schedule("fence", 1, 0)
	j, e = q.Claim(ctx, "a")
	must(e)
	must(write(j))
	run("update tickets set control='manual_takeover'")
	if q.Complete(ctx, j, nil) == nil {
		t.Fatal("takeover")
	}
	run("update tickets set control='active'")
	run("update connection_grants set revoked_at=now()")
	if q.Complete(ctx, j, nil) == nil {
		t.Fatal("revocation")
	}
	run("update connection_grants set revoked_at=null")
	version = "v2"
	c.EventID = "supplement"
	c.SourceRevision = version
	next, e := sync.Receive(ctx, intake.Push, c, true)
	must(e)
	assert("select state='failed' from operation_receipts where id=$1", stale)
	if !errors.Is(q.Deliver(ctx, a), pgx.ErrNoRows) || posts != 2 {
		t.Fatal("stale delivery")
	}
	if next.Version == first.Version || q.Complete(ctx, j, nil) == nil || !errors.Is(write(j), pgx.ErrNoRows) {
		t.Fatal("revision")
	}
	j, e = q.Claim(ctx, "a")
	must(e)
	must(write(j))
	status = "closed"
	version = "v3"
	c.EventID = "close"
	c.SourceRevision = version
	c.Kind = "ticket.closed"
	_, e = sync.Receive(ctx, intake.Push, c, true)
	must(e)
	if q.Complete(ctx, j, nil) == nil || !errors.Is(write(j), pgx.ErrNoRows) {
		t.Fatal("closed")
	}
	assert("select status='closed' and current_revision=3 from tickets where id=$1", first.Ticket)

	// A pre-enable event ignored by live ingestion can later be imported.
	history := id()
	version, status = "v1", "open"
	ext = history
	changes = fmt.Sprintf(`{"changes":[{"eventId":"past","ticketId":%q,"kind":"ticket.created","sourceRevision":"v1","occurredAt":"2025-01-01T00:00:00Z"}],"nextCursor":"after"}`, history)
	must(sync.Pull(ctx, ""))
	assert("select state='ignored' from ticket_events where event_id='past'")
	op := id()
	run(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result) values($1,$2,$3,$4,'import','importSource',$5,'test','accepted','{"range":{"from":"2025-01-01T00:00:00Z","until":"2025-01-02T00:00:00Z"}}')`, op, org, ws, u, b)
	must(sync.Pull(ctx, op))
	changes = `{"changes":[],"nextCursor":"end"}`
	must(sync.Pull(ctx, op))
	assert("select state='recorded' from operation_receipts where id=$1", op)
	assert("select state='processed' and not exists(select from work_items j where j.dedup_key='ticket:'||e.version_id||':'||j.stage) from ticket_events e where event_id='past'")
	run("update policies set enabled=false")
	ext = id()
	c = source.Change{EventID: "manual", TicketID: ext, SourceRevision: version, Kind: "ticket.created", OccurredAt: time.Now()}
	manual, e := sync.Receive(ctx, intake.Push, c, true)
	must(e)
	if manual.Ticket == "" || manual.Job != "" {
		t.Fatal("manual intake without policy")
	}
}

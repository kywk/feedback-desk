package native

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"collie/internal/analysisworker"
	"collie/internal/queue"
	"collie/internal/source"
	route "collie/internal/source/native"
	"collie/internal/source/worker"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNativeAnalysis(t *testing.T) {
	if os.Getenv("R7_NATIVE_FRESH") == "" {
		t.Skip("test-fresh.sh")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pool, e := pgxpool.New(ctx, "host=127.0.0.1 dbname=collie user=collie_app sslmode=disable")
	must(e)
	defer pool.Close()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, u, om, wm := "01940000-0000-7000-8000-000000000001", id(), id(), id(), id()
	s := source.Scope{Pool: pool, Org: org, Workspace: ws, User: u}
	dir := t.TempDir()
	must(os.Chmod(dir, 0700))
	c := worker.Config{Route: route.Route{Binding: id(), Provider: "gitlab", Endpoint: "https://test.invalid", Project: "7", Deployment: "gitlab_self_managed"}, Grant: id(), Connection: id(), Instance: "site", SecretRef: "01940000-0000-7000-8000-000000000002", Epoch: 1, ServiceActor: "9", Delegates: map[string]worker.Delegate{"9": {User: u, CredentialFile: dir + "/api"}}, Mode: "poll"}
	must(os.WriteFile(dir+"/api", []byte("fixture"), 0600))
	run := func(q string, args ...any) {
		t.Helper()
		must(s.Within(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, q, args...); return e }))
	}
	run("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	run("insert into users(id,kind,display_name,platform_admin) values($1,'service','demo',false)", u)
	run("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
	run("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
	run("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", id(), org, ws, wm)
	run("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'site','9',now())", id(), org, ws, wm)
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,'gitlab','demo','https://test.invalid','site',true,'unknown',$3)", c.Connection, org, c.SecretRef)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'7','{read,sync,comment,webhook}')", c.Grant, org, ws, c.Connection)
	run(`insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'gitlab','poll','manual','{"native":{"deployment":"gitlab_self_managed"}}','{read,sync}',now(),1)`, c.Binding, org, ws, c.Grant)
	data, e := json.Marshal([]worker.Config{c})
	must(e)
	must(os.WriteFile(dir+"/config", data, 0600))
	const rev = "2026-01-01T00:00:00Z"
	calls := 0
	reader, e := build(s, dir+"/config", nil, transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Host != "test.invalid" || r.Header.Get("PRIVATE-TOKEN") != "fixture" {
			t.Fatal("unexpected request")
		}
		var body string
		switch r.URL.Path {
		case "/api/v4/user":
			body = `{"id":9,"state":"active"}`
		case "/api/v4/issues/101", "/api/v4/projects/7/issues/1":
			body = `{"id":101,"iid":1,"project_id":7,"title":"demo","state":"opened","author":{"id":8},"confidential":false,"updated_at":"2026-01-01T00:00:00Z"}`
		case "/api/v4/projects/7/issues/1/notes":
			body = "[]"
		default:
			t.Fatal("unexpected path")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	must(e)
	ref := source.Reference{Kind: c.Provider, Endpoint: c.Endpoint, Connection: c.Connection, Project: c.Project, Actor: "9", ExternalID: "101"}
	must(s.Within(ctx, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select id from workspaces for update"); e != nil {
			return e
		}
		other := s
		other.User = id()
		if _, e := other.ReadInTx(ctx, tx, reader, ref); e != source.Hidden || calls != 0 {
			t.Fatal("delegate mismatch")
		}
		snap, e := s.ReadInTx(ctx, tx, reader, ref)
		if e == nil && snap.Version != rev {
			t.Fatal("revision")
		}
		return e
	}))
	run("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", id(), org, ws)
	builtin := id()
	run(`insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,'builtin','builtin','manual','{}','{read,comment}',now(),1)`, builtin, org, ws)
	for i, b := range []string{builtin, c.Binding} {
		ticket, v := id(), id()
		run(`insert into tickets(id,organization_id,workspace_id,binding_id,instance_key,external_id,display_key,reporter_ref,status,phase,control,current_revision) values($1,$2,$3,$4,$5,'101',$6,'8','open','intake','active',1)`, ticket, org, ws, b, []string{"builtin", "site"}[i], []string{"DEMO-1", "DEMO-2"}[i])
		run(`insert into ticket_versions(id,organization_id,workspace_id,ticket_id,revision,source_revision,input_digest,title,description,labels,snapshot) values($1,$2,$3,$4,1,$5,'demo','demo','demo','{}','{}')`, v, org, ws, ticket, rev)
		must(s.Within(ctx, func(tx pgx.Tx) error { _, e := queue.ScheduleAnalysis(ctx, tx, v, "manual"); return e }))
	}
	data, e = json.Marshal(map[string]any{"Binding": c.Binding, "Provider": id(), "Definition": id(), "Instruction": id(), "Version": 1, "Target": "demo", "Protocol": "responses", "Currency": "USD", "Endpoint": "https://model.invalid", "Guide": "demo", "Journal": dir, "Key": "fixture", "InputPrice": 1, "OutputPrice": 1, "MaxOutput": 20, "FramingTokens": 1, "SummarySHA256": []string{strings.Repeat("0", 64)}})
	must(e)
	must(os.WriteFile(dir+"/analysis", data, 0600))
	w, e := analysisworker.New(ctx, queue.Store{Scope: s, Reader: reader.Analysis(), Limit: 1, TTL: 30 * time.Second, MaxAttempts: 5}, nil, dir+"/analysis")
	must(e)
	short, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()
	if e = w.Run(short); !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	must(s.Within(ctx, func(tx pgx.Tx) error {
		var ok bool
		e := tx.QueryRow(ctx, `select count(*) filter(where binding_id=$1 and phase='intake' and attempts=0)=1 and count(*) filter(where binding_id=$2 and phase='triage' and attempts=1 and j.state='completed')=1 from work_items j join workflow_runs r on r.id=j.run_id join tickets t on t.id=r.ticket_id where j.stage='analyze'`, builtin, c.Binding).Scan(&ok)
		if e == nil && !ok {
			t.Fatal("wrong claim")
		}
		return e
	}))
	run("update connection_grants set revoked_at=now() where id=$1", c.Grant)
	before := calls
	if _, e = reader.Read(ctx, ref); e != source.Hidden || calls != before {
		t.Fatal("revoked grant")
	}
}

type fallback struct{}

func (fallback) Read(context.Context, source.Reference) (source.Snapshot, error) {
	return source.Snapshot{TicketID: "airedale"}, nil
}

func TestServiceRoutes(t *testing.T) {
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	s := source.Scope{Pool: new(pgxpool.Pool), Org: id(), Workspace: id(), User: id()}
	c := worker.Config{Route: route.Route{Binding: id(), Provider: "jira", Endpoint: "https://test.invalid", Project: "TEST", Deployment: "jira_cloud"}, Grant: id(), Connection: id(), Instance: "site", SecretRef: id(), Epoch: 1, ServiceActor: "service", ProbeIssue: "101", Delegates: map[string]worker.Delegate{"service": {User: s.User, CredentialFile: "service"}, "staff": {User: id(), CredentialFile: "staff"}}, Mode: "poll"}
	raw, _ := json.Marshal([]worker.Config{c})
	path := t.TempDir() + "/config"
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	r, e := New(s, path, fallback{})
	if e != nil {
		t.Fatal(e)
	}
	a := r.Analysis()
	b := source.Binding{Reference: source.Reference{Kind: c.Provider, Connection: c.Connection, Project: c.Project, Endpoint: c.Endpoint, Actor: c.ServiceActor}, Epoch: c.Epoch}
	if !a.Supports(c.Binding, b) || a.Supports(id(), b) {
		t.Fatal("binding")
	}
	b.Epoch++
	if a.Supports(c.Binding, b) {
		t.Fatal("stale epoch")
	}
	b.Actor = "staff"
	if r.routes[b.Reference].reader == nil {
		t.Fatal("missing delegate")
	}
	if _, e = a.Read(t.Context(), b.Reference); e != source.Hidden {
		t.Fatal("delegate fallback")
	}
	if _, ok := any(a).(source.Writer); ok {
		t.Fatal("unexpected native sender")
	}
	if snap, e := a.Read(t.Context(), source.Reference{Kind: "airedale"}); e != nil || snap.TicketID != "airedale" {
		t.Fatal("lost Airedale")
	}
}

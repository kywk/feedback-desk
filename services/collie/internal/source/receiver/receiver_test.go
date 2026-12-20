package receiver

import (
	"collie/internal/intake"
	"collie/internal/source"
	"collie/internal/source/native"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type adapter struct {
	native.Adapter
	binding string
	h       native.Hint
}

func (a adapter) Kind() string { return "gitlab" }
func (a adapter) Verify(context.Context, native.Route, http.Header, []byte) (string, native.Hint, error) {
	return "event", a.h, nil
}
func (a adapter) Resolve(_ context.Context, b source.Binding, event string, h native.Hint) ([]byte, bool, error) {
	return []byte(fmt.Sprintf(`{"connection_id":%q,"event_id":%q,"schema_version":"1.0","external_id":"101","type":"ticket.updated","source_revision":"v1","occurred_at":%q}`, a.binding, event, h.OccurredAt.Format(time.RFC3339Nano))), false, nil
}
func (a adapter) Read(context.Context, source.Reference) (source.Snapshot, error) {
	return source.Snapshot{TicketID: "101", Summary: "title", Description: "body", SourceState: "open", Version: "v1", Control: "active", ReporterRef: "demo", Status: "open"}, nil
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBatch(t *testing.T) {
	raw := `{"items":[{"deliveryId":"01940000-0000-7000-8000-000000000001","provider":"gitlab","eventId":"event","leaseToken":"1","leaseUntil":"2026-01-01T00:00:00Z","payload":{"externalId":"101","kind":"issue","changeRef":"1","occurredAt":"2026-01-01T00:00:00Z"}}]}`
	if _, e := batch([]byte(raw), "gitlab"); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(raw, "gitlab", "jira", 1), strings.Replace(raw, "items", "Items", 1), strings.Replace(raw, `"kind"`, `"authorized":true,"kind"`, 1), strings.Replace(raw, `"kind"`, `"kind":"issue","kind"`, 1), strings.Replace(raw, "issue", "comment", 1)} {
		if _, e := batch([]byte(bad), "gitlab"); e == nil {
			t.Fatal("accepted invalid batch")
		}
	}
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid"}}, Body: http.NoBody}, nil
	})}
	if Pull(t.Context(), intake.Sync{Binding: uuid.NewString()}, adapter{}, client, "https://test.invalid") == nil || calls != 1 {
		t.Fatal("redirect")
	}
}
func TestFreshReceiver(t *testing.T) {
	if len(os.Getenv("T13_FRESH")) != 64 {
		t.Skip("test-relay.sh")
	}
	ctx := t.Context()
	p, e := pgxpool.New(ctx, "host=127.0.0.1 dbname=collie user=collie_app sslmode=disable port="+os.Getenv("T13_PORT"))
	if e != nil {
		t.Fatal(e)
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	defer p.Close()
	var empty bool
	must(p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty))
	if !empty {
		t.Fatal("fresh database required")
	}
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	org, ws, u, om, wm, conn, g, b, project := id(), id(), id(), id(), id(), id(), id(), id(), id()
	b = "01940000-0000-7000-8000-000000000002"
	project = "7"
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
	run("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'gitlab','hybrid','automatic','{}','{read,sync,comment,webhook}',now()-interval '1 hour',1)", b, org, ws, g)
	s := intake.Sync{Scope: scope, Binding: b}
	a := adapter{binding: b, h: native.Hint{ExternalID: "101", Kind: "issue", OccurredAt: time.Now().UTC(), ChangeRef: "change"}}
	route := native.Route{Binding: b, Provider: "gitlab", Endpoint: "https://test.invalid", Project: project, VerifySecretRef: "ref"}
	handler := Direct(s, a, route)
	direct := func(body string, status int) string {
		req := httptest.NewRequest("POST", "https://test.invalid/webhooks/gitlab/"+b, strings.NewReader(body))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		var result map[string]string
		must(json.Unmarshal(w.Body.Bytes(), &result))
		return result["operationId"]
	}
	direct(`{"id":1,"id":2}`, 400)
	receipt := direct("{}", 202)
	deliveryID := id()
	var key string
	attempts := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		path := "/api/v1/connections/" + b + "/deliveries"
		if r.Method == "GET" && r.URL.Path == path {
			data, _ := json.Marshal(map[string]any{"items": []any{map[string]any{"deliveryId": deliveryID, "eventId": "event", "leaseToken": "1", "leaseUntil": time.Now().Add(time.Minute), "provider": "gitlab", "payload": a.h}}})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		}
		attempts++
		var ack map[string]string
		must(json.NewDecoder(r.Body).Decode(&ack))
		k := r.Header.Get("Idempotency-Key")
		if r.URL.Path != path+"/"+deliveryID+"/ack" || ack["receiptId"] != receipt || ack["leaseToken"] != "1" || k == "" || key != "" && key != k {
			t.Fatal("ack mismatch")
		}
		key = k
		if attempts == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		return &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"operationId":%q,"resourceId":%q,"state":"accepted"}`, id(), deliveryID)))}, nil
	})}
	must(Pull(ctx, s, a, client, "https://test.invalid"))
	if attempts != 2 {
		t.Fatal("lost response")
	}
	liveRelay(t, s, a)
	run("update source_bindings set enabled_at=null where id=$1", b)
	direct("{}", 404)
	if Pull(ctx, s, a, client, "https://test.invalid") == nil || attempts != 2 {
		t.Fatal("revoked")
	}
}

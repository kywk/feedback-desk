package worker

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/source/native"
	"collie/internal/source/receiver"
	"dbcheck"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func id() string { return uuid.Must(uuid.NewV7()).String() }
func fixture(user string) Config {
	return Config{Route: native.Route{Binding: id(), Provider: "gitlab", Endpoint: "https://test.invalid", Project: "7", Deployment: "gitlab_self_managed", VerifySecretRef: "01940000-0000-7000-8000-000000000003"}, Grant: id(), Connection: id(), Instance: "site", SecretRef: "01940000-0000-7000-8000-000000000002", Epoch: 1, ServiceActor: "9", Delegates: map[string]Delegate{"9": {User: user, CredentialFile: "api"}}, Mode: "hybrid", Ingress: "direct", VerifyFile: "verify"}
}

func TestRoutes(t *testing.T) {
	s := source.Scope{User: id()}
	var configs []Config
	for _, d := range []string{"gitlab_self_managed", "gitlab_com", "jira_cloud", "jira_data_center"} {
		c := fixture(s.User)
		c.Deployment = d
		c.VerifySecretRef = id()
		if d == "gitlab_com" {
			c.Endpoint = "https://gitlab.com"
		}
		if strings.HasPrefix(d, "jira") {
			c.Provider = "jira"
			c.ProbeIssue = "101"
		}
		configs = append(configs, c)
	}
	w, e := build(s, configs, nil)
	if e != nil || len(w.bindings) != 4 {
		t.Fatal(e)
	}
	for _, b := range w.bindings {
		r := b.ref("101")
		out := w.writers[b.Provider]
		got, e := out.route(r)
		if e != nil || got != b || got.poller.Kind() != r.Kind {
			t.Fatal("wrong writer")
		}
		r.Actor = "other"
		if _, e = out.route(r); e == nil {
			t.Fatal("actor")
		}
		rec := httptest.NewRecorder()
		w.ServeHTTP(rec, httptest.NewRequest("POST", "http://test.invalid/webhooks/"+b.Provider+"/"+b.Binding, nil))
		if rec.Code != 400 {
			t.Fatal(rec.Code)
		}
	}
	if _, e = build(s, append(configs, configs[0]), nil); e == nil {
		t.Fatal("duplicate")
	}
	c := fixture(s.User)
	c.Ingress = "receiver"
	c.PullFile = "pull"
	c.VerifyFile = ""
	c.ReceiverOrigin = "https://relay.invalid"
	w, e = build(s, []Config{c}, nil)
	if e != nil || w.Direct() {
		t.Fatal("receiver listener")
	}
	c.ReceiverOrigin += "/other"
	if c.valid(s.User) {
		t.Fatal("non-origin")
	}
}

func TestApproval(t *testing.T) {
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte("demo")))
	if !approved("jira", "op", "demo", "demo", digest) || approved("jira", "op", "changed", "changed", digest) || approved("gitlab", "op", "demo", "[AI] demo\n\n<!-- collie:wrong -->", digest) {
		t.Fatal("content mismatch")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFreshWorker(t *testing.T) {
	if len(os.Getenv("R5_FRESH")) != 64 {
		t.Skip("test-fresh.sh")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	pool, e := pgxpool.New(ctx, "host=127.0.0.1 dbname=collie user=collie_app sslmode=disable port="+os.Getenv("R5_PORT"))
	must(e)
	defer pool.Close()
	must(dbcheck.Verify(ctx, pool, "collie", "../../../db/manifest.json"))
	var empty bool
	must(pool.QueryRow(ctx, "select not exists(select from users)").Scan(&empty))
	if !empty {
		t.Fatal("fresh database required")
	}
	s := source.Scope{Pool: pool, Org: "01940000-0000-7000-8000-000000000001", Workspace: id(), User: id()}
	c := fixture(s.User)
	dir := t.TempDir()
	c.VerifyFile = dir + "/verify"
	c.EvidenceFile = dir + "/evidence"
	c.Delegates["9"] = Delegate{s.User, dir + "/api"}
	must(os.WriteFile(c.VerifyFile, []byte("hook"), 0600))
	must(os.WriteFile(dir+"/api", []byte("fixture"), 0600))
	run := func(q string, args ...any) {
		t.Helper()
		must(s.Within(ctx, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, q, args...); return e }))
	}
	org, ws, u, om, wm := s.Org, s.Workspace, s.User, id(), id()
	run("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	run("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", u)
	run("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
	run("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
	run("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", id(), org, ws, wm)
	run("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'site','9',now())", id(), org, ws, wm)
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,'gitlab','demo','https://test.invalid','site',true,'unknown',$3)", c.Connection, org, c.SecretRef)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'7','{read,sync,comment,webhook}')", c.Grant, org, ws, c.Connection)
	run(`insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch,webhook_secret_id) values($1,$2,$3,$4,'gitlab','hybrid','manual','{"native":{"deployment":"gitlab_self_managed","ingress":"direct","verifySecretRef":"01940000-0000-7000-8000-000000000003"},"permissions":{"level":"comment"},"capabilities":{"level":"comment"},"filters":{"query":"demo"}}','{read,sync,comment,webhook}',now()-interval '1 hour',1,$5)`, c.Binding, org, ws, c.Grant, c.VerifySecretRef)
	at := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	issue := fmt.Sprintf(`{"id":101,"iid":1,"project_id":7,"title":"demo","state":"opened","author":{"id":8},"confidential":false,"labels":["demo"],"updated_at":%q,"created_at":%q}`, at, at)
	posts := 0
	tr := transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "test.invalid" || r.Header.Get("PRIVATE-TOKEN") != "fixture" {
			t.Fatal("destination")
		}
		var body string
		switch r.URL.Path {
		case "/api/v4/user":
			body = `{"id":9,"state":"active"}`
		case "/api/v4/projects/7":
			body = `{"id":7,"issues_access_level":"enabled","archived":false,"permissions":{"project_access":{"access_level":30}}}`
		case "/api/v4/projects/7/issues":
			body = "[" + issue + "]"
		case "/api/v4/issues/101", "/api/v4/projects/7/issues/1":
			body = issue
		case "/api/v4/projects/7/issues/1/notes":
			body = "[]"
			if r.Method == "POST" {
				posts++
				var payload map[string]string
				must(json.NewDecoder(r.Body).Decode(&payload))
				raw, _ := json.Marshal(payload["body"])
				body = fmt.Sprintf(`{"id":103,"noteable_id":101,"noteable_type":"Issue","internal":false,"system":false,"author":{"id":9},"body":%s}`, raw)
			}
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	data, e := json.Marshal([]Config{c})
	must(e)
	must(os.WriteFile(dir+"/config", data, 0600))
	w, e := New(s, dir+"/config")
	must(e)
	if !w.Direct() {
		t.Fatal("missing listener")
	}
	w, e = build(s, []Config{c}, tr)
	must(e)
	b := w.bindings[0]
	must(b.health(ctx))
	hook := func(token string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "https://test.invalid/webhooks/gitlab/"+c.Binding, strings.NewReader(fmt.Sprintf(`{"object_kind":"issue","project":{"id":7},"object_attributes":{"id":101,"iid":1,"action":"open","updated_at":%q}}`, at)))
		req.Header.Set("X-Gitlab-Token", token)
		req.Header.Set("X-Gitlab-Event", "Issue Hook")
		w.ServeHTTP(rec, req)
		return rec.Code
	}
	if hook("bad") != 401 {
		t.Fatal("forgery")
	}
	if status := hook("hook"); status != 202 {
		t.Fatal(status)
	}
	must(b.intake().Due(ctx))
	op, comment := id(), id()
	run(`insert into ticket_comments(id,organization_id,workspace_id,ticket_id,comment_ref,author_ref,visibility,revision,body) select $1,organization_id,workspace_id,id,$2,$3,'public','v1','demo' from tickets`, comment, op, u)
	run(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result) select $1,organization_id,workspace_id,$2,'fixture','postMessage',id::text,'fixture','accepted',jsonb_build_object('ticketId',id) from tickets`, op, u)
	run(`insert into outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token) select $1,organization_id,workspace_id,$2,'ticket.comment',jsonb_build_object('operationId',$2::text,'ticketId',id,'connectionId',binding_id,'commentId',$3::text,'actorRef',$4::text,'inputRevision','i'||current_revision,'sourceRevision',$5::text,'writerEpoch',1),now(),0,0 from tickets`, id(), op, comment, u, at)
	must(os.WriteFile(c.EvidenceFile, fmt.Appendf(nil, `{"Approved":{%q:"%x"}}`, op, sha256.Sum256([]byte("demo"))), 0600))
	q := queue.Store{Scope: s, TTL: time.Minute, MaxAttempts: 5}
	must(q.Deliver(ctx, w.writers["gitlab"]))
	if posts != 1 {
		t.Fatal(posts)
	}
	must(s.Within(ctx, func(tx pgx.Tx) error {
		var ok bool
		e := tx.QueryRow(ctx, `select (select count(*) from ticket_versions)=1 and (select count(*) from ticket_events)=1 and exists(select from operation_receipts where id=$1 and state='recorded' and external_ref='103') and exists(select from connections where health='healthy')`, op).Scan(&ok)
		if !ok {
			t.Error("missing receipt, health or deduplication")
		}
		return e
	}))
	run("update source_bindings set writer_epoch=2,filters=jsonb_set(filters,'{native,ingress}','\"receiver\"')")
	if hook("hook") == 202 {
		t.Fatal("stale epoch")
	}
	c.Ingress = "receiver"
	c.Epoch = 2
	c.VerifyFile = ""
	c.PullFile = dir + "/pull"
	c.ReceiverOrigin = "https://relay.invalid"
	must(os.WriteFile(c.PullFile, []byte("pull"), 0600))
	w, e = build(s, []Config{c}, tr)
	must(e)
	b = w.bindings[0]
	calls := 0
	delivery := id()
	client := &http.Client{Transport: relay{b, transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer pull" {
			t.Fatal("token")
		}
		if r.Method == "GET" {
			body := fmt.Sprintf(`{"items":[{"deliveryId":%q,"provider":"gitlab","eventId":"dmz-1","leaseToken":"lease","leaseUntil":%q,"payload":{"externalId":"101","kind":"issue","changeRef":"ticket.created","occurredAt":%q}}]}`, delivery, time.Now().UTC().Add(time.Minute).Format(time.RFC3339), at)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		var ack map[string]string
		must(json.NewDecoder(r.Body).Decode(&ack))
		if !validID(ack["receiptId"]) || ack["leaseToken"] != "lease" || !strings.HasSuffix(r.URL.Path, "/"+delivery+"/ack") {
			t.Fatal("ack")
		}
		body := fmt.Sprintf(`{"operationId":%q,"resourceId":%q,"state":"recorded"}`, id(), delivery)
		return &http.Response{StatusCode: 202, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	must(receiver.Pull(ctx, b.intake(), b.poller, client, c.ReceiverOrigin))
	run("update connection_grants set revoked_at=now()")
	req := httptest.NewRequest("GET", c.ReceiverOrigin+"/api/v1/connections/"+c.Binding+"/deliveries", nil)
	if _, e = client.Transport.RoundTrip(req); e == nil || calls != 2 {
		t.Fatal("revocation")
	}
	smoke(t, s, dir, c.Binding)
	for _, provider := range []string{"jira", "gitlab"} {
		t.Run(provider, func(t *testing.T) { freshWrites(t, s, wm, provider) })
	}
}

// Launch only after revocation, with no delivery pending and no live credentials.
func smoke(t *testing.T, s source.Scope, dir, binding string) {
	t.Helper()
	binary, cert, key := dir+"/native", dir+"/cert", dir+"/key"
	for _, cmd := range []*exec.Cmd{
		exec.Command("go", "build", "-o", binary, "../../../cmd/collie-native"),
		exec.Command("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=localhost", "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", key, "-out", cert),
	} {
		if e := cmd.Run(); e != nil {
			t.Fatal(e)
		}
	}
	pem, e := os.ReadFile(cert)
	roots := x509.NewCertPool()
	if e != nil || !roots.AppendCertsFromPEM(pem) {
		t.Fatal("certificate")
	}
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command(binary)
	cmd.Dir = "../../.."
	cmd.Env = []string{"DATABASE_URL=host=127.0.0.1 dbname=collie user=collie_app sslmode=disable port=" + os.Getenv("R5_PORT"), "PGPASSWORD=" + os.Getenv("PGPASSWORD"), "COLLIE_ORG_ID=" + s.Org, "COLLIE_WORKSPACE_ID=" + s.Workspace, "COLLIE_WORKER_USER=" + s.User, "COLLIE_NATIVE_CONFIG=" + dir + "/config", "COLLIE_NATIVE_ADDR=" + addr, "TLS_CERT=" + cert, "TLS_KEY=" + key}
	cmd.Stderr = os.Stderr
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	client := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}, Timeout: time.Second}
	defer client.CloseIdleConnections()
	for range 80 {
		resp, e := client.Post("https://"+addr+"/webhooks/gitlab/"+binding, "application/json", strings.NewReader("{}"))
		if e != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatal(resp.StatusCode)
		}
		if e = cmd.Process.Signal(os.Interrupt); e != nil {
			t.Fatal(e)
		}
		if e = cmd.Wait(); e != nil {
			t.Fatal(e)
		}
		return
	}
	t.Fatal("native listener unavailable")
}

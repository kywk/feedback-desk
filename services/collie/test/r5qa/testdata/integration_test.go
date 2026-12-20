package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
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
	"collie/internal/ticket"
	"dbcheck"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Real worker policy, adapters, intake, queue and PostgreSQL. Only source
// HTTP responses and independently provisioned editor/approval evidence are fixtures.
type qaSource struct {
	*site
	cfg                                                  Config
	verifyRef, verifyFile, pullFile, pullToken, opsToken string
	evidence                                             Evidence
}
type qaTransport func(*http.Request) (*http.Response, error)

func (f qaTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type qaHarness struct {
	source.Scope
	human, humanMember, workerMember, humanSession, workerSession string
	vault                                                         *pgxpool.Pool
	sites                                                         []*qaSource
	transports                                                    map[string]http.RoundTripper
}

// SQL diagnostics contain only the error classification and static statement
// name, never query arguments or connection strings.
type qaTrace struct{ t *testing.T }
type queryName struct{}

func (tr qaTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	first := strings.SplitN(d.SQL, "\n", 2)[0]
	if len(first) > 110 {
		first = first[:110]
	}
	return context.WithValue(ctx, queryName{}, first)
}
func (tr qaTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.Err == nil || errors.Is(d.Err, pgx.ErrNoRows) {
		return
	}
	var pg *pgconn.PgError
	if errors.As(d.Err, &pg) {
		tr.t.Logf("PG %s %s (%v)", pg.Code, pg.Message, ctx.Value(queryName{}))
		return
	}
	if ctx.Err() != nil {
		tr.t.Logf("PG context %v (%v)", ctx.Err(), ctx.Value(queryName{}))
	}
}

func qaPool(t *testing.T, env, user, database string) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv(env))
	must(t, err)
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != user || cfg.ConnConfig.Database != database || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("fresh loopback database required")
	}
	cfg.ConnConfig.Tracer = qaTrace{t}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	must(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func qaSQL(t *testing.T, s source.Scope, sql string, args ...any) {
	t.Helper()
	must(t, s.Within(t.Context(), func(tx pgx.Tx) error { _, e := tx.Exec(t.Context(), sql, args...); return e }))
}

func qaRow(t *testing.T, s source.Scope, sql string, args []any, dest ...any) {
	t.Helper()
	must(t, s.Within(t.Context(), func(tx pgx.Tx) error { return tx.QueryRow(t.Context(), sql, args...).Scan(dest...) }))
}

func privateJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	must(t, err)
	must(t, os.WriteFile(path, data, 0600))
}

func newHarness(t *testing.T) *qaHarness {
	t.Helper()
	p := qaPool(t, "R5QA_DSN", "collie_app", "collie")
	must(t, dbcheck.Verify(t.Context(), p, "collie", "../../../db/manifest.json"))
	var empty bool
	must(t, p.QueryRow(t.Context(), "select not exists(select from users) and not exists(select from organizations)").Scan(&empty))
	if !empty {
		t.Fatal("fresh Collie fixture required")
	}
	h := &qaHarness{Scope: source.Scope{Pool: p, Org: newID(), Workspace: newID(), User: newID()}, human: newID(), humanMember: newID(), workerMember: newID(), humanSession: newID(), workerSession: newID(), vault: qaPool(t, "R5QA_VAULT_DSN", "collie_vault", "collie"), transports: map[string]http.RoundTripper{}}
	run := func(query string, args ...any) { t.Helper(); qaSQL(t, h.Scope, query, args...) }
	run("insert into organizations(id,slug,name,state) values($1,'r5qa','QA','active')", h.Org)
	run("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'qa','QA','active','QA',1,false)", h.Workspace, h.Org)
	for _, u := range []struct{ user, member, session string }{{h.User, h.workerMember, h.workerSession}, {h.human, h.humanMember, h.humanSession}} {
		scope := h.Scope
		scope.User = u.user
		om := newID()
		qaSQL(t, scope, "insert into users(id,kind,display_name,platform_admin) values($1,'human','QA',false)", u.user)
		sha := sha256.Sum256([]byte(u.session))
		qaSQL(t, scope, "insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", newID(), u.user, base64.RawURLEncoding.EncodeToString(sha[:]))
		qaSQL(t, scope, "insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, h.Org, u.user)
		qaSQL(t, scope, "insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", u.member, h.Org, h.Workspace, om)
		qaSQL(t, scope, "insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", newID(), h.Org, h.Workspace, u.member)
	}
	// Enough configuration to permit a manual scheduling request. No AI is run.
	ai, grant, provider, instruction, def := newID(), newID(), newID(), newID(), newID()
	run("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", newID(), h.Org, h.Workspace)
	run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'managed','qa','https://127.0.0.1:1','qa-ai',true,'healthy')", ai, h.Org)
	run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'qa','{invoke}')", grant, h.Org, h.Workspace, ai)
	run("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'managed',true,'{}')", provider, h.Org, h.Workspace, grant)
	run("insert into instructions values($1,now(),$2,$3,'pm',1,'QA','{}','{}','{}')", instruction, h.Org, h.Workspace)
	run("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'pm','QA',1,'QA','{}','{}',$5)", def, h.Org, h.Workspace, provider, instruction)
	run("insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled) values($1,$2,$3,'pm',1,$4,true)", newID(), h.Org, h.Workspace, def)
	for _, deployment := range []string{"jira_cloud", "jira_data_center", "gitlab_com", "gitlab_self_managed"} {
		s := newSite(t, deployment)
		kind := strings.Split(deployment, "_")[0]
		dir := t.TempDir()
		d := &qaSource{site: s, verifyRef: newID(), verifyFile: dir + "/verify", pullFile: dir + "/pull", pullToken: newID(), opsToken: newID(), evidence: Evidence{Editors: map[string]string{}, Approved: map[string]string{}}}
		c := Config{Route: native.Route{Binding: newID(), Provider: kind, Endpoint: s.endpoint, Project: projectID, Deployment: deployment, VerifySecretRef: d.verifyRef},
			Grant: newID(), Connection: newID(), Instance: deployment, SecretRef: newID(), Epoch: 1, ServiceActor: serviceID, Mode: "hybrid", Ingress: "direct", VerifyFile: d.verifyFile, EvidenceFile: dir + "/evidence.json", Delegates: map[string]Delegate{
				actorID: {User: h.human, CredentialFile: dir + "/human"}, serviceID: {User: h.User, CredentialFile: dir + "/worker"},
			}}
		if s.jira() {
			c.ProbeIssue = "101"
			c.DoneStatuses = []string{"2"}
		}
		d.cfg = c
		for _, pair := range []struct{ path, data string }{{d.verifyFile, s.hookSecret}, {d.pullFile, d.pullToken}, {dir + "/human", s.token}, {dir + "/worker", s.serviceToken}} {
			value := pair.data
			if s.jira() && (strings.HasSuffix(pair.path, "/human") || strings.HasSuffix(pair.path, "/worker")) {
				value = "Bearer " + value
			}
			must(t, os.WriteFile(pair.path, []byte(value), 0600))
		}
		privateJSON(t, c.EvidenceFile, d.evidence)
		vs := h.Scope
		vs.Pool = h.vault
		for _, ref := range []string{c.SecretRef, d.verifyRef} {
			qaSQL(t, vs, "insert into secrets(id,organization_id,provider,key_version,secret_ref) values($1,$2,'fixture','1','qa')", ref, h.Org)
		}
		run("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health,secret_id) values($1,$2,$3,$4,$5,$4,true,'unknown',$6)", c.Connection, h.Org, kind, deployment, c.Endpoint, c.SecretRef)
		run("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read,sync,webhook,comment,update}')", c.Grant, h.Org, h.Workspace, c.Connection, projectID)
		for actor, member := range map[string]string{serviceID: h.workerMember, actorID: h.humanMember} {
			run("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,$5,$6,now())", newID(), h.Org, h.Workspace, member, c.Instance, actor)
		}
		run("insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch,webhook_secret_id) values($1,$2,$3,$4,$5,'hybrid','automatic','{}','{read,sync,webhook,comment}',now()-interval '10 minutes',1,$6)", c.Binding, h.Org, h.Workspace, c.Grant, kind, d.verifyRef)
		h.sites = append(h.sites, d)
		h.transports[c.Endpoint] = s.client.Transport
		h.configure(t, d, "hybrid", "direct", "automatic", "", nil, "comment", "")
	}
	return h
}

func (h *qaHarness) configure(t *testing.T, d *qaSource, mode, ingress, trigger, value string, filters object, level, origin string) {
	t.Helper()
	c := &d.cfg
	c.Epoch++
	c.Mode, c.Ingress = mode, ingress
	c.VerifySecretRef, c.VerifyFile, c.ReceiverOrigin, c.PullFile = d.verifyRef, "", "", ""
	if mode == "poll" {
		c.VerifySecretRef = ""
	}
	if ingress == "direct" {
		c.VerifyFile = d.verifyFile
	}
	if ingress == "receiver" {
		c.ReceiverOrigin, c.PullFile = origin, d.pullFile
	}
	nativeSettings := object{"deployment": c.Deployment}
	if ingress != "" {
		nativeSettings["ingress"] = ingress
		nativeSettings["verifySecretRef"] = c.VerifySecretRef
	}
	if filters == nil {
		filters = object{}
	}
	triggerSettings := object{"kind": trigger}
	if value != "" {
		triggerSettings["value"] = value
	}
	permission := object{"level": level}
	if level == "update" || level == "transition" {
		permission["fields"] = []string{"summary", "title"}
	}
	if level == "transition" {
		permission["transitions"] = []string{"7", "close"}
	}
	viewMode := mode
	if mode == "poll" {
		viewMode = "api"
	}
	settings := object{"native": nativeSettings, "mode": viewMode, "trigger": triggerSettings, "permissions": permission, "capabilities": permission, "filters": filters, "enabled": true, "intervalSeconds": 60}
	actions := []string{"read"}
	if mode != "webhook" {
		actions = append(actions, "sync")
	}
	if mode != "poll" {
		actions = append(actions, "webhook")
	}
	if level != "read" {
		actions = append(actions, "comment")
	}
	if level == "update" || level == "transition" {
		actions = append(actions, "update")
	}
	qaSQL(t, h.Scope, `update source_bindings set writer_epoch=$2,sync_mode=$3,trigger_mode=$4,filters=$5,allowed_actions=$6,webhook_secret_id=nullif($7,'')::uuid,interval_seconds=60,enabled_at=now()-interval '10 minutes' where id=$1`, c.Binding, c.Epoch, mode, trigger, settings, actions, c.VerifySecretRef)
}

func (h *qaHarness) worker(t *testing.T) *Worker {
	t.Helper()
	configs := []Config{}
	for _, d := range h.sites {
		configs = append(configs, d.cfg)
	}
	w, err := build(h.Scope, configs, qaTransport(func(r *http.Request) (*http.Response, error) {
		tr := h.transports[r.URL.Scheme+"://"+r.URL.Host]
		if tr == nil {
			return nil, fmt.Errorf("unapproved QA destination")
		}
		return tr.RoundTrip(r)
	}))
	must(t, err)
	return w
}

func qaBinding(t *testing.T, w *Worker, d *qaSource) *binding {
	t.Helper()
	for _, b := range w.bindings {
		if b.Binding == d.cfg.Binding {
			return b
		}
	}
	t.Fatal("binding missing")
	return nil
}

func (d *qaSource) editor(t *testing.T, i *testIssue, kind, comment, actor string, at time.Time) {
	t.Helper()
	key := strings.Join([]string{d.cfg.Binding, stringID(i.id), comment, kind, stamp(at)}, "/")
	d.evidence.Editors[key] = actor
	privateJSON(t, d.cfg.EvidenceFile, d.evidence)
}

type counts struct {
	ticket, status string
	versions, jobs int
}

func (h *qaHarness) counts(t *testing.T, d *qaSource, id int) counts {
	t.Helper()
	var result counts
	err := h.Within(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `select t.id::text,t.status,t.current_revision,
 (select count(*) from work_items j join workflow_runs r on r.id=j.run_id where r.ticket_id=t.id and j.stage='analyze') from tickets t where t.binding_id=$1 and t.external_id=$2`, d.cfg.Binding, stringID(id)).Scan(&result.ticket, &result.status, &result.versions, &result.jobs)
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		must(t, err)
	}
	return result
}
func (h *qaHarness) expect(t *testing.T, d *qaSource, id, versions, jobs int, status string) counts {
	t.Helper()
	x := h.counts(t, d, id)
	if x.versions != versions || x.jobs != jobs || (versions > 0 && x.status != status) {
		t.Errorf("issue %d: versions=%d jobs=%d status=%s, expected %d/%d/%s", id, x.versions, x.jobs, x.status, versions, jobs, status)
	}
	return x
}
func (h *qaHarness) cursor(t *testing.T, d *qaSource, stream string) string {
	t.Helper()
	var value string
	qaRow(t, h.Scope, "select coalesce((select cursor from source_cursors where binding_id=$1 and stream=$2),'')", []any{d.cfg.Binding, stream + ":" + fmt.Sprint(d.cfg.Epoch)}, &value)
	return value
}
func (h *qaHarness) due(t *testing.T, d *qaSource) {
	t.Helper()
	qaSQL(t, h.Scope, "update source_cursors set last_success_at=now()-interval '2 minutes' where binding_id=$1 and stream=$2", d.cfg.Binding, "changes:"+fmt.Sprint(d.cfg.Epoch))
}
func requestJSON(t *testing.T, client *http.Client, method, url string, body []byte, headers http.Header) (int, object, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, bytes.NewReader(body))
	must(t, err)
	req.Header = headers.Clone()
	if req.Header == nil {
		req.Header = http.Header{}
	}
	resp, err := client.Do(req)
	must(t, err)
	defer resp.Body.Close()
	var out object
	if err = json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("response status %d not JSON", resp.StatusCode)
	}
	return resp.StatusCode, out, resp.Header
}
func hookAction(d *qaSource) string {
	if d.jira() {
		return "created"
	}
	return "open"
}
func (d *qaSource) query() string {
	if d.jira() {
		return jiraQuery
	}
	return query
}
func (h *qaHarness) directPoll(t *testing.T, d *qaSource) {
	h.configure(t, d, "hybrid", "direct", "label", "ready", object{"query": d.query(), "labels": []string{"ready"}}, "comment", "")
	i := issueAt(101, recent())
	d.inventory(i)
	w := h.worker(t)
	b := qaBinding(t, w, d)
	must(t, b.health(t.Context()))
	server := httptest.NewTLSServer(w)
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	path := server.URL + "/webhooks/" + d.cfg.Provider + "/" + d.cfg.Binding
	raw, headers := d.hook(i, hookAction(d), newID(), nil)
	bad := headers.Clone()
	bad.Set("X-Hub-Signature", "bad")
	bad.Set("X-Gitlab-Token", "bad")
	if status, _, _ := requestJSON(t, client, "POST", path, raw, bad); status != 401 {
		t.Errorf("forged hook HTTP %d", status)
	}
	status, first, _ := requestJSON(t, client, "POST", path, raw, headers)
	status2, second, _ := requestJSON(t, client, "POST", path, raw, headers)
	if status != 202 || status2 != 202 || first["operationId"] == nil || second["operationId"] != first["operationId"] {
		t.Errorf("direct/replay HTTP %d/%d same receipt=%t", status, status2, first["operationId"] == second["operationId"])
	}
	must(t, b.intake().Due(t.Context()))
	result := h.expect(t, d, i.id, 1, 1, "open")
	var events, receipts int
	qaRow(t, h.Scope, `select count(*),count(r.id) from ticket_events e left join operation_receipts r on r.id=e.id where e.ticket_id=$1`, []any{result.ticket}, &events, &receipts)
	if events < 1 || events != receipts {
		t.Errorf("event/receipt count %d/%d", events, receipts)
	}
	n, _, _ := d.site.counts()
	must(t, b.intake().Due(t.Context()))
	after, _, _ := d.site.counts()
	if n != after {
		t.Error("poll interval bypassed")
	}
	must(t, b.intake().Pull(t.Context(), ""))
	h.expect(t, d, i.id, 1, 1, "open")
	if status == 202 {
		t.Logf("direct + API overlap: %d receipt(s), one version/job; forged 401", events)
	}
	wrong := b.intake()
	wrong.Workspace = newID()
	if e := wrong.Pull(t.Context(), ""); e == nil {
		t.Error("cross-workspace sync allowed")
	}
	// Revoke the verified editor, not the worker. The GitLab auto/label gate
	// must honor the same live workspace authorization as Jira.
	qaSQL(t, h.Scope, "update external_accounts set verified_at=null where instance_key=$1 and external_user_id=$2", d.cfg.Instance, actorID)
	unauthorized := issueAt(102, recent())
	d.inventory(unauthorized)
	must(t, b.intake().Pull(t.Context(), ""))
	h.expect(t, d, unauthorized.id, 1, 0, "open")
	qaSQL(t, h.Scope, "update external_accounts set verified_at=now() where instance_key=$1 and external_user_id=$2", d.cfg.Instance, actorID)
}

func (h *qaHarness) offline(t *testing.T, d *qaSource) {
	h.configure(t, d, "poll", "", "automatic", "", nil, "comment", "")
	i := issueAt(103, recent())
	d.inventory(i)
	b := qaBinding(t, h.worker(t), d)
	must(t, b.intake().Due(t.Context()))
	h.expect(t, d, i.id, 1, 1, "open")
	old := h.cursor(t, d, "changes")
	lost := issueAt(104, recent())
	d.inventory(i, lost)
	d.offline = true
	h.due(t, d)
	if e := b.intake().Due(t.Context()); e == nil {
		t.Error("offline poll accepted")
	}
	if h.cursor(t, d, "changes") != old {
		t.Error("offline cursor advanced")
	}
	h.expect(t, d, lost.id, 0, 0, "")
	d.offline = false
	must(t, b.intake().Due(t.Context()))
	h.expect(t, d, lost.id, 1, 1, "open")
	if h.cursor(t, d, "changes") == old {
		t.Error("recovery did not commit cursor")
	}
	for _, closed := range []bool{true, false} {
		at := recent()
		if !at.After(lost.updated) {
			at = lost.updated.Add(time.Millisecond)
		}
		lost.change(at, closed)
		kind, state, jobs, versions := "ticket.closed", "closed", 1, 2
		if !closed {
			kind, state, jobs, versions = "ticket.updated", "open", 2, 3
		}
		d.editor(t, lost, kind, "", actorID, at)
		must(t, b.intake().Pull(t.Context(), ""))
		h.expect(t, d, lost.id, versions, jobs, state)
	}
	t.Log("offline watermark held; API recovered missed issue and close/reopen")
	// A poll-only binding must deny direct ingress even with the old valid secret.
	if h.worker(t).direct["/webhooks/"+d.cfg.Provider+"/"+d.cfg.Binding] != nil {
		t.Error("poll-only direct route exposed")
	}
}

func (h *qaHarness) triggerCases(t *testing.T, d *qaSource) {
	type triggerCase struct {
		name, trigger, value      string
		comment                   string
		author                    string
		filter                    object
		miss, stale, confidential bool
		versions, jobs            int
	}
	cases := []triggerCase{
		{name: "automatic", trigger: "automatic", versions: 1, jobs: 1},
		{name: "label-miss", trigger: "label", value: "other", versions: 1},
		{name: "command", trigger: "command", value: "/analyze", comment: "/analyze", versions: 1, jobs: 1},
		{name: "command-near", trigger: "command", value: "/analyze", comment: "/analyze extra", versions: 1},
		{name: "unknown-editor", trigger: "automatic", author: "12", versions: 1},
		{name: "manual", trigger: "manual", versions: 1},
		{name: "query-miss", trigger: "automatic", filter: object{"query": d.query()}, miss: true},
		{name: "query-stale", trigger: "automatic", filter: object{"query": d.query()}, stale: true},
		{name: "filter-intersection", trigger: "automatic", filter: object{"query": d.query(), "labels": []string{"other"}}},
	}
	if !d.jira() {
		cases = append(cases, triggerCase{name: "confidential", trigger: "automatic", confidential: true})
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.configure(t, d, "poll", "", tc.trigger, tc.value, tc.filter, "comment", "")
			i := issueAt(110+index, recent().Add(-time.Second))
			i.matches = !tc.miss
			i.confidential = tc.confidential
			if tc.author != "" {
				i.author = tc.author
			}
			if tc.comment != "" {
				var body any = tc.comment
				if d.deployment == "jira_cloud" {
					body = adf(tc.comment)
				}
				i.note(i.created.Add(time.Second), body, false)
				i.notes[0].id = 8000 + i.id // independent of recorded outbound note IDs
				d.editor(t, i, "ticket.updated", "", actorID, i.updated)
			}
			d.inventory(i)
			d.staleProof = tc.stale
			w := h.worker(t)
			b := qaBinding(t, w, d)
			err := b.intake().Due(t.Context())
			if tc.stale || tc.confidential {
				if err == nil || h.cursor(t, d, "changes") != "" {
					t.Error("unproven or confidential source advanced")
				}
			} else {
				must(t, err)
			}
			h.expect(t, d, i.id, tc.versions, tc.jobs, "open")

		})
	}
	// A restricted source comment containing an exact command must not trigger.
	h.configure(t, d, "hybrid", "direct", "command", "/analyze", nil, "comment", "")
	i := issueAt(130, recent().Add(-time.Second))
	var body any = "/analyze"
	if d.deployment == "jira_cloud" {
		body = adf("/analyze")
	}
	i.note(i.created.Add(time.Second), body, true)
	d.inventory(i)
	srv := httptest.NewTLSServer(h.worker(t))
	defer srv.Close()
	verb := "created"
	if !d.jira() {
		verb = "create"
	}
	raw, head := d.hook(i, verb, newID(), &i.notes[0])
	status, _, _ := requestJSON(t, srv.Client(), "POST", srv.URL+"/webhooks/"+d.cfg.Provider+"/"+d.cfg.Binding, raw, head)
	if status == 202 {
		t.Error("restricted note accepted")
	}
	h.expect(t, d, i.id, 0, 0, "")
}

// ticket.Register is exercised with the same live fixture snapshot for the
// synchronous transaction boundary. The asynchronous writer still uses the
// actual worker, which rechecks PG, source TLS and independent approval.
type snapshotReader struct {
	ref  source.Reference
	snap source.Snapshot
}

func (r snapshotReader) Read(_ context.Context, ref source.Reference) (source.Snapshot, error) {
	if ref != r.ref {
		return source.Snapshot{}, source.Hidden
	}
	return r.snap, nil
}
func (h *qaHarness) api(t *testing.T, reader source.Reader, session string, timeout time.Duration, method, path string, body object, tag, key string) (int, object, http.Header) {
	t.Helper()
	mux := http.NewServeMux()
	ticket.Register(mux, h.Pool, ticket.Config{Reader: reader, Origin: "https://qa.invalid", UploadDir: t.TempDir()})
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, method, "https://qa.invalid/api/v1/workspaces/"+h.Workspace+path, bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+session)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, req)
	var out object
	must(t, json.Unmarshal(r.Body.Bytes(), &out))
	return r.Code, out, r.Header()
}
func (h *qaHarness) manual(t *testing.T, d *qaSource) {
	t.Helper()
	h.configure(t, d, "poll", "", "manual", "", nil, "comment", "")
	i, j := issueAt(180, recent()), issueAt(181, recent())
	d.inventory(i, j)
	w := h.worker(t)
	b := qaBinding(t, w, d)
	must(t, b.intake().Due(t.Context()))
	reader := w.writers[d.cfg.Provider]
	// Independent scheduler control: provide a freshly verified immutable
	// snapshot before opening the API's write transaction.
	first := h.expect(t, d, i.id, 1, 0, "open")
	if first.ticket == "" {
		t.Fatal("missing manual ticket")
	}
	ref := b.ref(stringID(i.id))
	ref.Actor = actorID
	snap, err := reader.Read(t.Context(), ref)
	must(t, err)
	path := "/tickets/" + first.ticket
	fixed := snapshotReader{ref, snap}
	status, _, etag := h.api(t, fixed, h.humanSession, 3*time.Second, "GET", path, nil, "", "")
	if status != 200 {
		t.Fatalf("manual fixture read HTTP %d", status)
	}
	status, _, _ = h.api(t, fixed, h.humanSession, 3*time.Second, "POST", path+"/actions", object{"action": "analyze"}, etag.Get("ETag"), newID())
	if status != 202 {
		t.Errorf("independent manual scheduler HTTP %d", status)
	}
	h.expect(t, d, i.id, 1, 1, "open")
	// Independent, different ticket: compose the actual live worker reader.
	h.manualLive(t, d, reader, j.id)
}

func (h *qaHarness) manualLive(t *testing.T, d *qaSource, reader source.Reader, id int) {
	t.Helper()
	target := h.expect(t, d, id, 1, 0, "open")
	if target.ticket == "" {
		t.Fatal("missing manual ticket")
	}
	path := "/tickets/" + target.ticket
	status, _, etag := h.api(t, reader, h.humanSession, 3*time.Second, "GET", path, nil, "", "")
	if status != 200 {
		t.Fatalf("live manual ticket GET HTTP %d", status)
	}
	before := time.Now()
	status, _, _ = h.api(t, reader, h.humanSession, time.Second, "POST", path+"/actions", object{"action": "analyze"}, etag.Get("ETag"), newID())
	t.Logf("live manual action HTTP %d elapsed %s", status, time.Since(before).Round(time.Millisecond))
	if status != 202 {
		t.Errorf("manual action with live worker Reader HTTP %d", status)
	}
	// Query only after the live request, which must release its locks on cancel.
	h.expect(t, d, id, 1, 1, "open")
}

func (h *qaHarness) historical(t *testing.T, d *qaSource) {
	h.configure(t, d, "poll", "", "automatic", "", nil, "comment", "")
	from := recent().Add(-24 * time.Hour)
	until := from.Add(time.Hour)
	i, j := issueAt(140, from), issueAt(141, until)
	d.inventory(i, j)
	b := qaBinding(t, h.worker(t), d)
	must(t, b.intake().Due(t.Context()))
	h.expect(t, d, i.id, 0, 0, "")
	h.expect(t, d, j.id, 0, 0, "")
	// Actual source-import API, with a half-open interval and separate cursor.
	cursor := h.cursor(t, d, "changes")
	path := "/sources/" + d.cfg.Binding
	status, _, tag := h.api(t, nil, h.workerSession, 3*time.Second, "GET", path, nil, "", "")
	if status != 200 {
		t.Fatalf("source read %d", status)
	}
	status, receipt, _ := h.api(t, nil, h.workerSession, 3*time.Second, "POST", path+"/imports", object{"from": stamp(from), "until": stamp(until)}, tag.Get("ETag"), newID())
	if status != 200 || receipt["operationId"] == nil {
		t.Fatalf("import API HTTP %d", status)
	}
	op := receipt["operationId"].(string)
	must(t, b.intake().Due(t.Context()))
	h.expect(t, d, i.id, 1, 0, "open")
	h.expect(t, d, j.id, 0, 0, "")
	var state string
	qaRow(t, h.Scope, "select state from operation_receipts where id=$1", []any{op}, &state)
	if state != "recorded" || h.cursor(t, d, "changes") != cursor || h.cursor(t, d, "import:"+op) == "" {
		t.Error("import receipt or cursor incorrect")
	}
}

func (h *qaHarness) egress(t *testing.T, d *qaSource, echoOnly bool) {
	h.configure(t, d, "hybrid", "direct", "automatic", "", nil, "comment", "")
	i := issueAt(150, recent())
	d.inventory(i)
	if d.jira() {
		d.cfg.ProbeIssue = stringID(i.id)
	}
	w := h.worker(t)
	b := qaBinding(t, w, d)
	must(t, b.intake().Due(t.Context()))
	target := h.expect(t, d, i.id, 1, 1, "open")
	if target.ticket == "" {
		t.Fatal("missing source ticket")
	}
	ref := b.ref(stringID(i.id))
	ref.Actor = actorID
	reader := w.writers[d.cfg.Provider]
	snap, err := reader.Read(t.Context(), ref)
	must(t, err)
	apiReader := snapshotReader{ref, snap}
	path := "/tickets/" + target.ticket
	post := func(text, visibility, key string, want int) string {
		t.Helper()
		status, _, tag := h.api(t, apiReader, h.humanSession, 3*time.Second, "GET", path, nil, "", "")
		if status != 200 {
			t.Fatalf("ticket read %d", status)
		}
		status, out, _ := h.api(t, apiReader, h.humanSession, 3*time.Second, "POST", path+"/messages", object{"body": text, "visibility": visibility}, tag.Get("ETag"), key)
		if status != want {
			t.Fatalf("%s message HTTP %d want %d", visibility, status, want)
		}
		if want != 202 {
			return ""
		}
		op, _ := out["operationId"].(string)
		if op == "" {
			t.Fatal("missing message receipt")
		}
		return op
	}
	_, writes, posts := d.site.counts()
	q := queue.Store{Scope: h.Scope, TTL: time.Minute, MaxAttempts: 5}
	state := func(op string) (string, string) {
		t.Helper()
		var state, external string
		qaRow(t, h.Scope, "select state,coalesce(external_ref,'') from operation_receipts where id=$1", []any{op}, &state, &external)
		return state, external
	}
	if !echoOnly {
		h.configure(t, d, "hybrid", "direct", "automatic", "", nil, "read", "")
		post("QA denied public", "public", newID(), 403)
		privateOp := post("QA internal discussion", "internal", newID(), 202)
		var outboxCount int
		qaRow(t, h.Scope, "select count(*) from outbox_events where event_key=$1", []any{privateOp}, &outboxCount)
		if outboxCount != 0 {
			t.Error("internal discussion acquired outbox")
		}
		h.configure(t, d, "hybrid", "direct", "automatic", "", nil, "comment", "")
		w = h.worker(t)
		b = qaBinding(t, w, d)
		// No approval evidence: the real writer must refuse before HTTP mutation.
		unapproved := post("QA unapproved", "public", newID(), 202)
		if e := q.Deliver(t.Context(), w.writers[d.cfg.Provider]); e == nil {
			t.Error("unapproved comment released")
		}
		if state, _ := state(unapproved); state != "failed" {
			t.Errorf("unapproved receipt %s", state)
		}
		if _, after, _ := d.site.counts(); after != writes {
			t.Error("unapproved source write")
		}
	}
	text := "QA approved answer"
	approved := post(text, "public", newID(), 202)
	d.evidence.Approved[approved] = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	privateJSON(t, d.cfg.EvidenceFile, d.evidence)
	d.loseReply = true
	if e := q.Deliver(t.Context(), w.writers[d.cfg.Provider]); !errors.Is(e, source.Unknown) {
		t.Fatalf("lost reply did not reconcile: %v", e)
	}
	if state, _ := state(approved); state != "reconciling" {
		t.Errorf("lost reply receipt %s", state)
	}
	qaSQL(t, h.Scope, "update outbox_events set available_at=now()-interval '1 second' where event_key=$1", approved)
	must(t, q.Deliver(t.Context(), w.writers[d.cfg.Provider]))
	final, external := state(approved)
	_, after, posted := d.site.counts()
	if final != "recorded" || external != stringID(i.notes[0].id) || after != writes+1 || posted != posts+1 {
		t.Errorf("reconciliation state=%s external=%s writes=%d posts=%d", final, external, after-writes, posted-posts)
	}
	t.Logf("approved public receipt=%s; external note id=%s; %d POST after lost reply and retry", final, external, posted-posts)
	// The GitLab Issue timestamp also advances on this Note. Supply the actual
	// independently known editor of that Issue update, not a forged service ID.
	d.editor(t, i, "ticket.updated", "", actorID, i.updated)
	must(t, b.intake().Pull(t.Context(), ""))
	result := h.expect(t, d, i.id, 2, 1, "open")
	t.Logf("after own reply: versions=%d total analysis jobs=%d", result.versions, result.jobs)
	if echoOnly {
		return
	}
	// New command currently only exposes comment writes. Even the widest
	// requested grant must stay capped at what this worker implements.
	h.configure(t, d, "hybrid", "direct", "automatic", "", nil, "transition", "")
	b = qaBinding(t, h.worker(t), d)
	if level, e := b.probe(t.Context(), b.ref(b.ProbeIssue)); e != nil || level != "comment" {
		t.Errorf("worker write ceiling %q: %v", level, e)
	}
}

type qaRelay struct {
	origin, addr, config, cert, key string
	client                          *http.Client
	process                         *exec.Cmd
}

func listenAddress(t *testing.T) string {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	must(t, e)
	addr := l.Addr().String()
	must(t, l.Close())
	return addr
}
func (r *qaRelay) stop() {
	if r.process != nil {
		_ = r.process.Process.Kill()
		_ = r.process.Wait()
		r.process = nil
	}
}
func (r *qaRelay) start(t *testing.T) {
	t.Helper()
	r.stop()
	cmd := exec.Command(os.Getenv("R5QA_RECEIVER_BIN"))
	cmd.Dir = os.Getenv("R5QA_RECEIVER_ROOT")
	cmd.Env = []string{"DATABASE_URL=" + os.Getenv("R5QA_RELAY_DSN"), "RECEIVER_ROUTES=" + r.config, "TLS_CERT=" + r.cert, "TLS_KEY=" + r.key, "RECEIVER_ADDR=" + r.addr, "TZ=UTC"}
	cmd.Stderr = os.Stderr
	must(t, cmd.Start())
	r.process = cmd
	for n := 0; n < 100; n++ {
		resp, e := r.client.Get(r.origin + "/readyz")
		if e == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		time.Sleep(60 * time.Millisecond)
	}
	t.Fatal("Receiver TLS readiness")
}
func (h *qaHarness) newRelay(t *testing.T) *qaRelay {
	t.Helper()
	admin := qaPool(t, "R5QA_RELAY_ADMIN", "receiver_migrator", "receiver")
	var count int
	must(t, admin.QueryRow(t.Context(), "select count(*) from routes").Scan(&count))
	if count != 0 {
		t.Fatal("fresh Receiver required")
	}
	routes := []object{}
	for _, d := range h.sites {
		c := d.cfg
		_, e := admin.Exec(t.Context(), "insert into routes(id,connection_ref,provider,verify_secret_ref,consumer_ref,enabled) values($1,$2,$3,$4,'qa-worker',true)", newID(), c.Binding, c.Provider, d.verifyRef)
		must(t, e)
		routes = append(routes, object{"Binding": c.Binding, "Provider": c.Provider, "Endpoint": c.Endpoint, "Project": c.Project, "Consumer": "qa-worker", "SecretRef": d.verifyRef, "Secret": d.hookSecret, "PullToken": d.pullToken, "OpsToken": d.opsToken})
	}
	dir := t.TempDir()
	addr := listenAddress(t)
	r := &qaRelay{addr: addr, origin: "https://" + addr, config: dir + "/routes.json", cert: dir + "/cert.pem", key: dir + "/key.pem"}
	cert, key, _ := certificate(t)
	must(t, os.WriteFile(r.cert, cert, 0600))
	must(t, os.WriteFile(r.key, key, 0600))
	privateJSON(t, r.config, routes)
	r.client = confinedClient(t, r.origin, addr, cert)
	h.transports[r.origin] = r.client.Transport
	t.Cleanup(r.stop)
	r.start(t)
	return r
}
func (h *qaHarness) relayCase(t *testing.T, d *qaSource, r *qaRelay) {
	h.configure(t, d, "hybrid", "receiver", "automatic", "", nil, "comment", r.origin)
	i := issueAt(160, recent())
	d.inventory(i)
	w := h.worker(t)
	b := qaBinding(t, w, d)
	path := "/webhooks/" + d.cfg.Provider + "/" + d.cfg.Binding
	if w.direct[path] != nil {
		t.Error("DMZ binding exposed direct listener")
	}
	raw, header := d.hook(i, hookAction(d), newID(), nil)
	bad := header.Clone()
	bad.Set("X-Hub-Signature", "bad")
	bad.Set("X-Gitlab-Token", "bad")
	if status, _, _ := requestJSON(t, r.client, "POST", r.origin+path, raw, bad); status != 401 {
		t.Errorf("relay forgery %d", status)
	}
	status, first, _ := requestJSON(t, r.client, "POST", r.origin+path, raw, header)
	status2, second, _ := requestJSON(t, r.client, "POST", r.origin+path, raw, header)
	if status != 202 || status2 != 202 || first["resourceId"] == nil || first["resourceId"] != second["resourceId"] {
		t.Fatalf("relay durable acceptance %d/%d", status, status2)
	}
	changed := append(append([]byte(nil), raw...), ' ')
	resign := header.Clone()
	d.sign(resign, changed)
	if status, _, _ := requestJSON(t, r.client, "POST", r.origin+path, changed, resign); status != 409 {
		t.Errorf("relay event digest conflict HTTP %d", status)
	}
	list := r.origin + "/api/v1/connections/" + d.cfg.Binding + "/deliveries"
	if status, _, _ := requestJSON(t, r.client, "GET", list, nil, http.Header{"Authorization": {"Bearer synthetic-wrong"}}); status != 401 {
		t.Errorf("relay forged consumer %d", status)
	}
	delivery := first["resourceId"].(string)
	ops := http.Header{"Authorization": {"Bearer " + d.opsToken}}
	// Real receiver process restart, then only an outbound GET/ACK from Collie.
	r.start(t)
	var hint native.Hint
	var eventID string
	var observedKeys int
	acks := 0
	capture := qaTransport(func(req *http.Request) (*http.Response, error) {
		resp, e := w.transport.RoundTrip(req)
		if e != nil {
			return resp, e
		}
		if req.Method == "POST" {
			acks++
		}
		if req.Method == "GET" && resp.StatusCode == 200 {
			raw, e := io.ReadAll(resp.Body)
			resp.Body.Close()
			if e != nil {
				return nil, e
			}
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			var data struct {
				Items []struct {
					EventID string
					Payload json.RawMessage
				}
			}
			if json.Unmarshal(raw, &data) == nil && len(data.Items) == 1 {
				eventID = data.Items[0].EventID
				_ = json.Unmarshal(data.Items[0].Payload, &hint)
				var fields object
				_ = json.Unmarshal(data.Items[0].Payload, &fields)
				observedKeys = len(fields)
			}
		}
		return resp, nil
	})
	client := &http.Client{Transport: relay{b, capture}, Timeout: 5 * time.Second}
	e := receiver.Pull(t.Context(), b.intake(), b.poller, client, r.origin)
	status, after, _ := requestJSON(t, r.client, "GET", list+"/"+delivery, nil, ops)
	if observedKeys != 4 {
		t.Errorf("relay hint field count %d", observedKeys)
	}
	t.Logf("receiver after restart: HTTP %d state=%v ACK attempts=%d changeRef=%q", status, after["state"], acks, hint.ChangeRef)
	if e != nil || after["state"] != "acked" || acks != 1 {
		if eventID != "" {
			live, err := b.live(t.Context(), b.ref(hint.ExternalID), "webhook")
			must(t, err)
			_, _, resolveErr := b.poller.Resolve(t.Context(), live, eventID, hint)
			t.Logf("actual adapter Resolve of untouched relay NativeHint: %v", resolveErr)
		}
		t.Errorf("DMZ consumer failed (pull=%v, state=%v)", e, after["state"])
		h.expect(t, d, i.id, 0, 0, "")
	} else {
		h.expect(t, d, i.id, 1, 1, "open")
	}
	must(t, b.intake().Due(t.Context()))
	h.expect(t, d, i.id, 1, 1, "open")
	// Grant revocation blocks outbound lease and ACK credentials before network I/O.
	qaSQL(t, h.Scope, "update connection_grants set revoked_at=now() where id=$1", d.cfg.Grant)
	req, _ := http.NewRequestWithContext(t.Context(), "GET", list, nil)
	if _, e = client.Transport.RoundTrip(req); e == nil {
		t.Error("revoked relay grant still usable")
	}
	qaSQL(t, h.Scope, "update connection_grants set revoked_at=null where id=$1", d.cfg.Grant)
}

func (h *qaHarness) command(t *testing.T) {
	// The standalone command can use loopback endpoints and a process-local CA
	// bundle. gitlab.com is tested through the confined module transport above;
	// never let the standalone binary resolve that real hostname.
	configs := []Config{}
	var ca []byte
	var direct *qaSource
	for _, d := range h.sites {
		if d.deployment != "jira_cloud" && d.deployment != "gitlab_self_managed" {
			continue
		}
		mode, ingress := "poll", ""
		if d.jira() {
			mode, ingress = "webhook", "direct"
			direct = d
			d.cfg.ProbeIssue = "170"
		}
		h.configure(t, d, mode, ingress, "automatic", "", nil, "comment", "")
		d.inventory(issueAt(170, recent()))
		configs = append(configs, d.cfg)
		ca = append(ca, d.cert...)
	}
	dir := t.TempDir()
	config, certFile, keyFile, caFile := dir+"/config", dir+"/cert", dir+"/key", dir+"/ca"
	privateJSON(t, config, configs)
	must(t, os.WriteFile(caFile, ca, 0600))
	cert, key, _ := certificate(t)
	must(t, os.WriteFile(certFile, cert, 0600))
	must(t, os.WriteFile(keyFile, key, 0600))
	addr := listenAddress(t)
	client := confinedClient(t, "https://"+addr, addr, cert)
	cmd := exec.Command(os.Getenv("R5QA_NATIVE_BIN"))
	cmd.Dir = "../../.."
	cmd.Env = []string{"DATABASE_URL=" + os.Getenv("R5QA_DSN"), "COLLIE_ORG_ID=" + h.Org, "COLLIE_WORKSPACE_ID=" + h.Workspace, "COLLIE_WORKER_USER=" + h.User, "COLLIE_NATIVE_CONFIG=" + config, "COLLIE_NATIVE_ADDR=" + addr, "TLS_CERT=" + certFile, "TLS_KEY=" + keyFile, "SSL_CERT_FILE=" + caFile, "SSL_CERT_DIR=" + dir + "/empty", "GODEBUG=x509sslcertoverrideplatform=1", "TZ=UTC"}
	must(t, os.Mkdir(dir+"/empty", 0700))
	cmd.Stderr = os.Stderr
	must(t, cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	path := "https://" + addr + "/webhooks/jira/" + direct.cfg.Binding
	raw, head := direct.hook(direct.issues[170], "created", newID(), nil)
	var status int
	for n := 0; n < 100; n++ {
		req, _ := http.NewRequestWithContext(t.Context(), "POST", path, bytes.NewReader(raw))
		req.Header = head.Clone()
		resp, e := client.Do(req)
		if e == nil {
			status = resp.StatusCode
			resp.Body.Close()
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	if status != 202 {
		t.Errorf("standalone Jira direct HTTP %d", status)
	}
	for n := 0; n < 80; n++ {
		ok := true
		for _, d := range h.sites {
			if d.deployment == "jira_cloud" || d.deployment == "gitlab_self_managed" {
				ok = ok && h.counts(t, d, 170).ticket != ""
			}
		}
		if ok {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, d := range h.sites {
		if d.deployment == "jira_cloud" || d.deployment == "gitlab_self_managed" {
			h.expect(t, d, 170, 1, 1, "open")
		}
	}
	must(t, cmd.Process.Signal(os.Interrupt))
	must(t, cmd.Wait())
}

func (h *qaHarness) crossSiteReceipt(t *testing.T) {
	t.Helper()
	first := h.sites[0]
	h.configure(t, first, "poll", "", "manual", "", nil, "comment", "")
	i := issueAt(190, recent())
	first.inventory(i)
	b := qaBinding(t, h.worker(t), first)
	must(t, b.intake().Due(t.Context()))
	original := h.expect(t, first, i.id, 1, 0, "open").ticket
	// A recorded public operation on site A, using a note ID which happens to
	// coincide with an independent note on sites B/C/D.
	qaSQL(t, h.Scope, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref,result)
 values($1,$2,$3,$4,$5,'postMessage',$6,'qa','recorded','9000',jsonb_build_object('ticketId',$6::text))`, newID(), h.Org, h.Workspace, h.human, newID(), original)
	eventID := newID()
	for _, d := range h.sites[1:] {
		t.Run(d.deployment, func(t *testing.T) {
			h.configure(t, d, "hybrid", "direct", "command", "/analyze", nil, "comment", "")
			independent, coincident := issueAt(190, recent().Add(-time.Second)), issueAt(191, recent().Add(-time.Second))
			for n, issue := range []*testIssue{independent, coincident} {
				var body any = "/analyze"
				if d.deployment == "jira_cloud" {
					body = adf("/analyze")
				}
				issue.note(issue.created.Add(time.Second), body, false)
				issue.notes[0].id = 9001 - n
				d.editor(t, issue, "ticket.updated", "", actorID, issue.updated)
			}
			d.inventory(independent, coincident)
			w := h.worker(t)
			srv := httptest.NewTLSServer(w)
			defer srv.Close()
			path := srv.URL + "/webhooks/" + d.cfg.Provider + "/" + d.cfg.Binding
			verb := "create"
			if d.jira() {
				verb = "created"
			}
			for _, issue := range []*testIssue{independent, coincident} {
				raw, head := d.hook(issue, verb, eventID, &issue.notes[0])
				eventID = newID()
				status, _, _ := requestJSON(t, srv.Client(), "POST", path, raw, head)
				if status != 202 {
					t.Errorf("Note/Comment hook HTTP %d", status)
				}
				h.expect(t, d, issue.id, 1, 1, "open")
			}
			t.Logf("different site receipt note 9000: control jobs=%d coincident jobs=%d", h.counts(t, d, independent.id).jobs, h.counts(t, d, coincident.id).jobs)
		})
	}
}

func (h *qaHarness) diagnostics(t *testing.T) {
	t.Run("cross_site_receipt", func(t *testing.T) { h.crossSiteReceipt(t) })
	// Exercise each provider's live reader lock boundary once.
	for _, d := range []*qaSource{h.sites[0], h.sites[3]} {
		t.Run("manual_"+d.deployment, func(t *testing.T) { h.manual(t, d) })
	}
}

func TestR5QA(t *testing.T) {
	if len(os.Getenv("R5QA_FRESH")) != 64 {
		t.Skip("run.sh integration on a fresh QA archive")
	}
	h := newHarness(t)
	r := h.newRelay(t)
	for _, d := range h.sites {
		t.Run(d.deployment, func(t *testing.T) {
			t.Run("V11_direct_poll", func(t *testing.T) { h.directPoll(t, d) })
			t.Run("V11_offline", func(t *testing.T) { h.offline(t, d) })
			t.Run("V11_relay", func(t *testing.T) { h.relayCase(t, d, r) })
			t.Run("V12_triggers_filters", func(t *testing.T) { h.triggerCases(t, d) })
			t.Run("V12_history", func(t *testing.T) { h.historical(t, d) })
			t.Run("V12_egress_receipts_echo", func(t *testing.T) { h.egress(t, d, false) })
		})
	}
	t.Run("standalone_cmd", func(t *testing.T) { h.command(t) })
	t.Run("diagnostics", func(t *testing.T) { h.diagnostics(t) })
}

// Recheck only the four observed failures on a separate, fresh candidate.
func TestR5Regression(t *testing.T) {
	if len(os.Getenv("R5QA_FRESH")) != 64 {
		t.Skip("run.sh integration on a fresh QA archive")
	}
	h := newHarness(t)
	r := h.newRelay(t)
	t.Run("DMZ", func(t *testing.T) {
		for _, d := range h.sites {
			t.Run(d.deployment, func(t *testing.T) { h.relayCase(t, d, r) })
		}
	})
	t.Run("manual", func(t *testing.T) {
		for _, d := range h.sites {
			t.Run(d.deployment, func(t *testing.T) {
				h.configure(t, d, "poll", "", "manual", "", nil, "comment", "")
				i := issueAt(181, recent())
				d.inventory(i)
				w := h.worker(t)
				must(t, qaBinding(t, w, d).intake().Due(t.Context()))
				h.manualLive(t, d, w.writers[d.cfg.Provider], i.id)
			})
		}
	})
	t.Run("cross_site_receipt", func(t *testing.T) { h.crossSiteReceipt(t) })
	t.Run("GitLab_echo", func(t *testing.T) {
		for _, d := range h.sites {
			if !d.jira() {
				t.Run(d.deployment, func(t *testing.T) { h.egress(t, d, true) })
			}
		}
	})
}

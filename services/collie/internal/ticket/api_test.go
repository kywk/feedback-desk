package ticket

import (
	"collie/internal/cases"
	"collie/internal/platform"
	"collie/internal/queue"
	"collie/internal/source"
	v "collie/internal/verification"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

type fake struct{ hidden bool }

func (f *fake) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	if f.hidden || r.Project != "demo" || r.Actor != "verified" {
		return source.Snapshot{}, source.Hidden
	}
	return source.Snapshot{TicketID: r.ExternalID, ReporterRef: "verified", Summary: "demo", Description: "body", Version: "r2", ETag: `"opaque"`, Control: "active", SourceState: "open", Status: "open"}, nil
}

type tracer struct{ t *testing.T }

func (tr tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}
func (tr tracer) TraceQueryEnd(_ context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	if d.Err != nil {
		tr.t.Log(d.Err)
	}
}
func TestFreshV09(t *testing.T) {
	if os.Getenv("T09_FRESH") == "" {
		t.Skip("isolated Flyway database only")
	}
	ctx := context.Background()
	cfg, e := pgxpool.ParseConfig(os.Getenv("T09_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.User != "collie_app" {
		t.Fatal("requires local fixture")
	}
	cfg.ConnConfig.Tracer = tracer{t}
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer p.Close()
	var empty bool
	if e = p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&empty); e != nil || !empty {
		t.Fatal("requires fresh database")
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := tx.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	org, ws, conn := newID(), newID(), newID()
	exec("insert into organizations(id,slug,name,state) values($1,'demo','demo','active')", org)
	exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true)", org, ws)
	exec("select set_config('app.user_id',$1,true)", newID())
	exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'demo','demo','active','DEMO',1,false)", ws, org)
	var cli, admin string
	for _, role := range []string{"admin", "reporter", "other"} {
		u, om, wm := newID(), newID(), newID()
		exec("select set_config('app.user_id',$1,true)", u)
		exec("insert into users(id,kind,display_name,platform_admin) values($1,'human','demo',false)", u)
		sum := sha256.Sum256([]byte(role))
		exec("insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '5 minutes')", newID(), u, base64.RawURLEncoding.EncodeToString(sum[:]))
		exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, u)
		exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", wm, org, ws, om)
		if role == "reporter" {
			cli = org + "." + ws + "." + u + "." + newID()
			sum := sha256.Sum256([]byte(cli))
			exec("insert into api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at) values($1,$2,$3,$4,'cli',$5,'{tickets:read}',now()+interval '5 minutes')", newID(), org, ws, wm, base64.RawURLEncoding.EncodeToString(sum[:]))
		}
		if role == "other" {
			role = "reporter"
		}
		exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", newID(), org, ws, wm, role)
		if role == "admin" {
			admin = u
			exec("insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'site','verified',now())", newID(), org, ws, wm)
		}
	}
	exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','demo','https://example.invalid','site',true,'healthy')", conn, org)
	exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'demo','{read,sync,comment}')", newID(), org, ws, conn)
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	f := &fake{}
	origin := "https://local.invalid"
	var compared cases.Comparison
	lifecycle := &cases.Store{
		Access: func(context.Context, pgx.Tx, platform.Scope, cases.Input) cases.Access {
			return cases.Access{Read: true, Operate: true, Revision: "grant"}
		},
		Current: func(context.Context, pgx.Tx, platform.Scope, v.Clearance) bool { return true },
		Analyze: func(_ context.Context, _ pgx.Tx, _ platform.Scope, c cases.Comparison) bool {
			compared = c
			return c.Decision == "resolved" || c.Decision == "unresolved"
		},
	}
	Register(mux, p, Config{Lifecycle: lifecycle, Reader: f, Origin: origin, UploadDir: t.TempDir()})
	actor := "reporter"
	base := origin + "/api/v1/workspaces/" + ws
	call := func(method, path, body, key, match string, want int) obj {
		t.Helper()
		if !strings.HasPrefix(path, "https://") {
			path = base + path
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("If-Match", match)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s expected %d got %d %s", method, want, w.Code, w.Body.String())
		}
		if w.Body.String() == "abc" {
			return nil
		}
		var out obj
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("invalid response")
		}
		out["etag"] = w.Header().Get("ETag")
		return out
	}
	get := func(path string) obj { t.Helper(); return call("GET", path, "", "", "", 200) }
	if get("/workbench")["aiConfigured"] != false {
		t.Fatal("unexpected AI")
	}
	call("GET", "/sources", "", "", "", 403)
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("abc")))
	file := call("POST", "/attachments", fmt.Sprintf(`{"digest":%q,"name":"sample","size":3,"mediaType":"text/plain"}`, digest), "a", "", 200)
	aid := str(file, "attachmentId")
	if call("POST", "/attachments", fmt.Sprintf(`{"digest":%q,"name":"sample","size":3,"mediaType":"text/plain"}`, digest), "a", "", 200)["attachmentId"] != aid {
		t.Fatal("upload replay")
	}
	call("PUT", str(file, "uploadUrl"), "abc", "", "", 200)
	call("PUT", str(file, "uploadUrl"), "abc", "", "", 409)
	call("POST", "/attachments/"+aid+"/complete", fmt.Sprintf(`{"digest":"sha256:%064d"}`, 0), "bad", str(file, "etag"), 422)
	call("POST", "/attachments/"+aid+"/complete", fmt.Sprintf(`{"digest":%q}`, digest), "complete", str(file, "etag"), 200)
	direct := fmt.Sprintf(`{"summary":"demo","description":"body","labels":["test"],"attachmentIds":[%q]}`, aid)
	actor = "other"
	call("POST", "/tickets", direct, "a", "", 422)
	actor = "reporter"
	first := call("POST", "/tickets", direct, "a", "", 202)
	if call("POST", "/tickets", direct, "a", "", 202)["operationId"] != first["operationId"] {
		t.Fatal("replay")
	}
	call("POST", "/tickets", "{}", "a", "", 409)
	call("POST", "/tickets", `{"summary":"a","summary":"b","description":"c"}`, "dup", "", 400)
	path := "/tickets/" + str(first, "resourceId")
	op := "/operations/" + str(first, "operationId")
	d := get(path)
	if files, ok := d["attachmentIds"].([]any); !ok || len(files) != 1 || files[0] != aid {
		t.Fatal("detail lost attachment")
	}
	get(op)
	actor = cli
	get(path)
	call("POST", "/tickets", direct, "cli", "", 403)
	call("GET", origin+"/api/v1/workspaces/"+newID()+"/tickets", "", "", "", 404)
	actor = "reporter"
	get(path + "/attachments")
	down := get(path + "/attachments/" + aid)
	get(str(down, "downloadUrl"))
	actor = "other"
	for _, target := range []string{path, op, str(down, "downloadUrl")} {
		call("GET", target, "", "", "", 404)
	}
	if len(get("/tickets")["items"].([]any)) != 0 {
		t.Fatal("cross reporter")
	}
	actor = "reporter"
	msg := `{"body":"more","visibility":"public"}`
	call("POST", path+"/messages", msg, "m", "", 428)
	call("POST", path+"/messages", msg, "m", str(d, "etag"), 202)
	call("POST", path+"/messages", msg, "m", str(d, "etag"), 202)
	call("POST", path+"/messages", msg, "m2", str(d, "etag"), 412)
	if get(path)["inputRevision"] != "i2" {
		t.Fatal("revision")
	}
	actor = "admin"
	get(path + "/receipts")
	call("POST", path+"/messages", `{"body":"private","visibility":"internal"}`, "internal", str(get(path), "etag"), 202)
	actor = "reporter"
	if len(get(path + "/messages")["items"].([]any)) != 1 {
		t.Fatal("private message")
	}
	actor = "admin"
	get("/sources")
	get("/workbench/sources")
	body := `{"mode":"api","trigger":{"kind":"manual"},"permissions":{"level":"comment"},"filters":{},"enabled":true}`
	sourceBody := fmt.Sprintf(`{"connectionRef":%q,"projectRef":"demo",`, conn) + body[1:]
	call("POST", "/sources", strings.Replace(sourceBody, "api", "hybrid", 1), "x", "", 403)
	binding := str(call("POST", "/sources", sourceBody, "s", "", 200), "connectionId")
	sp := "/sources/" + binding
	call("PUT", sp, body, "", str(get(sp), "etag"), 200)
	call("POST", sp+"/imports", `{"from":"2026-01-01T00:00:00Z","until":"2026-01-02T00:00:00Z"}`, "i", str(get(sp), "etag"), 200)
	ext := fmt.Sprintf(`{"connectionId":%q,"externalId":"42","sourceRevision":"r2"}`, binding)
	filtered := strings.Replace(body, `"filters":{}`, `"filters":{"labels":["urgent"]}`, 1)
	call("PUT", sp, filtered, "", str(get(sp), "etag"), 200)
	call("POST", "/tickets", ext, "excluded", "", 404)
	call("PUT", sp, body, "", str(get(sp), "etag"), 200)
	call("POST", "/tickets", strings.Replace(ext, "r2", "r1", 1), "bad", "", 409)
	f.hidden = true
	call("POST", "/tickets", ext, "ext", "", 404)
	f.hidden = false
	ref := call("POST", "/tickets", ext, "ext", "", 202)
	if call("POST", "/tickets", ext, "ext2", "", 202)["resourceId"] != ref["resourceId"] {
		t.Fatal("external dedup")
	}
	ep := "/tickets/" + str(ref, "resourceId")
	oldSend := call("POST", ep+"/messages", msg, "send", str(get(ep), "etag"), 202)
	cursor := str(get("/tickets?limit=1"), "nextCursor")
	if cursor == "" {
		t.Fatal("pagination")
	}
	get("/tickets?cursor=" + cursor)
	actor = "reporter"
	call("GET", "/tickets?cursor="+cursor, "", "", "", 400)
	actor = "admin"
	call("GET", "/tickets?cursor="+cursor+"&label=test", "", "", "", 400)
	f.hidden = true
	call("GET", ep, "", "", "", 404)
	call("POST", "/tickets", ext, "ext", "", 404)
	summaries := get("/tickets?label=test&keyword=BODY")["items"].([]any)
	if len(summaries) != 1 {
		t.Fatal("filtered list")
	}
	for _, key := range []string{"attachmentIds", "reporterRef", "description", "environment"} {
		if _, present := summaries[0].(obj)[key]; present {
			t.Fatalf("unexpected summary field %s", key)
		}
	}
	f.hidden = false
	call("POST", ep+"/actions", `{"action":"takeover"}`, "take-external", str(get(ep), "etag"), 202)
	if get("/operations/" + str(oldSend, "operationId"))["state"] != "failed" {
		t.Fatal("stale outbox")
	}
	off := strings.Replace(body, "true", "false", 1)
	call("PUT", sp, off, "", str(get(sp), "etag"), 200)
	call("GET", ep, "", "", "", 404)
	call("PUT", sp, body, "", str(get(sp), "etag"), 200)
	actor = "reporter"
	for _, suffix := range []string{"/events", "/jobs", "/receipts"} {
		call("GET", path+suffix, "", "", "", 404)
	}
	action := func(body, key string, want int) obj {
		t.Helper()
		return call("POST", path+"/actions", body, key, str(get(path), "etag"), want)
	}
	takeover := `{"action":"takeover"}`
	action(takeover, "forbidden", 403)
	actor = "admin"
	call("POST", path+"/acceptance", `{"outcome":"resolved"}`, "deny", str(get(path), "etag"), 403)
	events := get(path + "/events")["items"].([]any)
	if len(events) != 3 || events[1].(obj)["inputRevision"] != "i2" || events[1].(obj)["commentId"] == nil {
		t.Fatalf("events %v", events)
	}
	action(`{"action":"pause"}`, "pause", 202)
	giveBack := `{"action":"return_ai"}`
	action(giveBack, "no-policy", 409)
	fixture := func(fn func()) {
		t.Helper()
		tx, e = p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(ctx)
		exec("select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, admin)
		fn()
		if e = tx.Commit(ctx); e != nil {
			t.Fatal(e)
		}
	}
	policy, ai, grant, provider, instruction, def := newID(), newID(), newID(), newID(), newID(), newID()
	fixture(func() {
		exec("insert into policies(id,organization_id,workspace_id,version,max_risk,max_parallel,enabled) values($1,$2,$3,1,1,1,true)", policy, org, ws)
		exec("insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'managed','fake','https://fake.invalid','fake',true,'healthy')", ai, org)
		exec("insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,'fake','{invoke}')", grant, org, ws, ai)
		exec("insert into ai_providers(id,organization_id,workspace_id,grant_id,kind,enabled,config) values($1,$2,$3,$4,'managed',true,'{}')", provider, org, ws, grant)
		exec("insert into instructions values($1,now(),$2,$3,'pm',1,'demo','{}','{}','{}')", instruction, org, ws)
		exec("insert into agent_definitions(id,organization_id,workspace_id,provider_id,role,name,version,target,capabilities,params,instruction_id) values($1,$2,$3,$4,'pm','fake',1,'fake','{}','{}',$5)", def, org, ws, provider, instruction)
		exec("insert into role_routes(id,organization_id,workspace_id,role,priority,definition_id,enabled) values($1,$2,$3,'pm',1,$4,true)", newID(), org, ws, def)
	})
	receipt := action(giveBack, "return", 202)
	oid := str(receipt, "operationId")
	job := str(get("/operations/"+oid), "jobId")
	q := queue.Store{Scope: source.Scope{Pool: p, Org: org, Workspace: ws, User: admin}, TTL: time.Minute, Limit: 1, MaxAttempts: 2}
	claim := func(job string) queue.Job {
		t.Helper()
		j, err := q.Claim(ctx, "fake")
		if err != nil || j.ID != job {
			t.Fatalf("claim %s: %v %v", job, j, err)
		}
		return j
	}
	firstJob := claim(job)
	task := newID()
	fixture(func() {
		exec(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 select $1,r.organization_id,r.workspace_id,w.id,'pm',r.version_id,r.policy_id,'fake','fake','{}','running',now()+interval '1 minute'
 from workflow_runs r join work_items w on w.run_id=r.id where w.id=$2`, task, job)
	})
	asWriter := func(j queue.Job) Writer {
		return Writer{TicketID: j.Ticket, InputID: j.Version, JobID: j.ID, Owner: j.Owner, Token: j.Token, Epoch: j.Epoch}
	}
	writer := asWriter(firstJob)
	checkWrite := func(allow bool) {
		t.Helper()
		fixture(func() {
			err := writer.CheckWrite(ctx, tx)
			if allow && err != nil || !allow && !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("allow=%t, err=%v", allow, err)
			}
		})
	}
	checkWrite(true)
	writer.Epoch++
	checkWrite(false)
	writer.Epoch--
	tp := "/tasks/" + task
	cancel := `{"reason":"stop"}`
	actor = "reporter"
	call("POST", tp+"/cancel", cancel, "deny", str(get(tp), "etag"), 403)
	actor = "admin"
	action(fmt.Sprintf(`{"action":"assign","userId":%q}`, admin), "assign", 202)
	jobs := get(path + "/jobs?state=leased&eventId=" + oid)["items"].([]any)
	if len(jobs) != 1 || jobs[0].(obj)["leaseToken"] != nil || jobs[0].(obj)["taskId"] != task {
		t.Fatal(jobs)
	}
	checkWrite(true)
	old := str(get(path), "etag")
	action(takeover, "take", 202)
	checkWrite(false)
	call("POST", path+"/actions", takeover, "take", old, 202)
	call("POST", path+"/actions", takeover, "late", old, 412)
	if get(tp)["state"] != "cancelling" || get(path)["control"] != "manual_takeover" {
		t.Fatal("takeover")
	}
	fixture(func() {
		var fenced bool
		if err := tx.QueryRow(ctx, `select state='cancelled' and writer_epoch>1 and lease_token>1 and lease_until is null from work_items where id=$1`, job).Scan(&fenced); err != nil || !fenced {
			t.Fatal("lease not fenced", err)
		}
		exec("update agent_tasks set state='cancelled',cancelled_at=now() where id=$1", task)
	})
	returned := action(giveBack, "again", 202)
	next := claim(str(get("/operations/"+str(returned, "operationId")), "jobId"))
	if next.Version == firstJob.Version || q.Complete(ctx, firstJob, nil) == nil {
		t.Fatal("old job revived")
	}
	checkWrite(false)
	writer = asWriter(next)
	checkWrite(true)
	fixture(func() {
		task = newID()
		exec(`insert into agent_tasks(id,organization_id,workspace_id,work_id,role,input_version_id,policy_id,operation_key,authorization_digest,input,state,deadline)
 select $1,r.organization_id,r.workspace_id,w.id,'pm',r.version_id,r.policy_id,'fake2','fake','{}','running',now()+interval '1 minute'
 from workflow_runs r join work_items w on w.run_id=r.id where w.id=$2`, task, next.ID)
	})
	tp = "/tasks/" + task
	tag := str(get(tp), "etag")
	call("POST", tp+"/cancel", cancel, "stop", tag, 202)
	call("POST", tp+"/cancel", cancel, "stop", tag, 202)
	call("POST", tp+"/cancel", cancel, "stale", tag, 412)
	checkWrite(false)
	if q.Validate(ctx, next) == nil {
		t.Fatal("cancelled job")
	}
	if get(tp)["state"] != "cancelling" {
		t.Fatal("cancel")
	}
	action(`{"action":"close","reason":"done"}`, "close", 202)
	call("POST", path+"/messages", msg, "late", str(get(path), "etag"), 409)
	action(`{"action":"reopen","reason":"more"}`, "reopen", 202)
	fixture(func() {
		exec("update agent_tasks set state='cancelled',cancelled_at=now() where id=$1", task)
	})
	start := func(key string) {
		t.Helper()
		op := action(`{"action":"analyze"}`, key, 202)
		writer = asWriter(claim(str(get("/operations/"+str(op, "operationId")), "jobId")))
		checkWrite(true)
	}
	start("supplement")
	call("POST", path+"/messages", msg, "supplement", str(get(path), "etag"), 202)
	checkWrite(false)
	start("closing")
	action(`{"action":"close","reason":"closed"}`, "close2", 202)
	checkWrite(false)
	action(`{"action":"reopen","reason":"again"}`, "reopen2", 202)
	checkWrite(false)
	start("expiry")
	fixture(func() {
		exec("update work_items set lease_until=clock_timestamp()+interval '100 milliseconds' where id=$1", writer.JobID)
		exec("select pg_sleep(0.12)")
	})
	checkWrite(false)
	actor = "reporter"
	tag = str(get(path), "etag")
	accept := func(outcome string, want int) obj {
		return call("POST", path+"/acceptance", `{"outcome":"`+outcome+`"}`, "done", tag, want)
	}
	accept("resolved", 409)
	inviteRound := func(ticketID, version string) {
		fixture(func() {
			plan, env, invite := newID(), newID(), newID()
			var run, sourceRev string
			if err := tx.QueryRow(ctx, `select r.id::text,v.source_revision from workflow_runs r join ticket_versions v on v.id=r.version_id where v.id=$1`, version).Scan(&run, &sourceRev); err != nil {
				t.Fatal(err)
			}
			exec("update workflow_runs set state='running' where id=$1", run)
			exec("update tickets set phase='acceptance' where id=$1", ticketID)
			exec("insert into environments(id,organization_id,workspace_id,name,deployment_source) values($1,$2,$3,$4,'fake')", env, org, ws, env)
			exec(`insert into repair_plans(id,organization_id,workspace_id,run_id,version,digest,risk,scope,strategy,acceptance,verification) values($1,$2,$3,$4,1,'plan',1,'demo','demo','demo','demo')`, plan, org, ws, run)
			proof := v.Clearance{Subject: v.Subject{TicketID: ticketID, VersionID: version, SourceRevision: sourceRev, RunID: run, PlanID: plan, EnvironmentID: env, PlanDigest: "plan"}, EvidenceDigest: "proof", DeploymentDigest: "deploy", VerificationIDs: []string{newID()}}
			exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,result,external_ref)
 values($1,$2,$3,$4,$5,'case.invite',$6,'digest','recorded',$7,'confirmed')`, invite, org, ws, admin, newID(), ticketID, obj{"Clearance": proof, "Invitation": cases.Invitation{Version: "v2"}})
			exec(`insert into workflow_events(id,organization_id,workspace_id,run_id,sequence,stage,actor_ref,reason,receipt_id) values($1,$2,$3,$4,2,'acceptance',$5,'invite',$6)`, newID(), org, ws, run, admin, invite)
		})
		tag = str(get("/tickets/"+ticketID), "etag")
	}
	inviteRound(writer.TicketID, writer.InputID)
	lifecycle.Current = func(context.Context, pgx.Tx, platform.Scope, v.Clearance) bool { return false }
	accept("resolved", 412)
	lifecycle.Current = func(context.Context, pgx.Tx, platform.Scope, v.Clearance) bool { return true }
	done := accept("resolved", 202)
	if accept("resolved", 202)["operationId"] != done["operationId"] || get(path)["status"] != "closed" {
		t.Fatal("acceptance replay")
	}
	accept("help", 409)
	actor = "admin"
	q.Reader = f
	back := call("POST", ep+"/actions", giveBack, "return-external", str(get(ep), "etag"), 202)
	externalJob := claim(str(get("/operations/"+str(back, "operationId")), "jobId"))
	writer = asWriter(externalJob)
	checkWrite(true)
	fixture(func() {
		sc, err := (&request{org: org, ws: ws, user: admin}).scope()
		if err != nil {
			t.Fatal(err)
		}
		if err = ExternalReopen(ctx, tx, sc, lifecycle, writer.TicketID, "missing"); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("missing source event", err)
		}
		response := cases.Response{TicketID: writer.TicketID, VersionID: writer.InputID, ReporterRef: "verified", SourceRevision: "r2", ReceiptID: newID(), Outcome: "resolved"}
		if err = ExternalAccept(ctx, tx, sc, lifecycle, "missing", response); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatal("missing source receipt", err)
		}
	})
	call("POST", ep+"/actions", `{"action":"cancel","reason":"stop"}`, "cancel-external", str(get(ep), "etag"), 202)
	checkWrite(false)
	if q.Complete(ctx, externalJob, nil) == nil {
		t.Fatal("cancelled ticket")
	}
	call("DELETE", sp, "", "", str(get(sp), "etag"), 200)
	call("GET", ep, "", "", "", 404)

	action(`{"action":"reopen","reason":"regression"}`, "regression", 202)
	if compared.Decision != "resolved" || compared.EvidenceDigest != "proof" || compared.NewInput == compared.PreviousInput || get(path)["progress"] != "triage" {
		t.Fatal("reanalysis")
	}
	actor = "reporter"
	version := compared.NewVersionID
	inviteRound(str(first, "resourceId"), version)
	again := call("POST", path+"/acceptance", `{"outcome":"unresolved","comment":"still broken"}`, "again", tag, 202)
	if compared.Decision != "unresolved" || compared.NewVersionID == version || get(path)["progress"] != "triage" || again["state"] != "recorded" {
		t.Fatal("unresolved")
	}
	if file := os.Getenv("T22_JOB_FILE"); file != "" {
		fixture(func() {
			var work string
			if err := tx.QueryRow(ctx, `select id::text from work_items where dedup_key=$1`, "ticket:"+compared.NewVersionID+":analyze").Scan(&work); err != nil {
				t.Fatal(err)
			}
			f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := fmt.Fprintln(f, org, ws, admin, work, compared.NewVersionID); err != nil {
				t.Fatal(err)
			}
		})
	}

	other := str(call("POST", "/tickets", `{"summary":"another","description":"private"}`, "other", "", 202), "resourceId")
	var input string
	fixture(func() {
		if err := tx.QueryRow(ctx, "select id::text from ticket_versions where ticket_id=$1", other).Scan(&input); err != nil {
			t.Fatal(err)
		}
		if _, err := queue.ScheduleAnalysis(ctx, tx, input, newID()); err != nil {
			t.Fatal(err)
		}
	})
	inviteRound(other, input)
	call("POST", "/tickets/"+other+"/acceptance", `{"outcome":"help"}`, "human", tag, 202)
	if get("/tickets/" + other)["control"] != "manual_takeover" || get(path)["progress"] != "triage" {
		t.Fatal("help isolation")
	}
}

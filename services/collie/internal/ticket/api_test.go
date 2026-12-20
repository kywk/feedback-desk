package ticket

import (
	"collie/internal/source"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type fake struct{ hidden bool }

func (f *fake) Read(_ context.Context, r source.Reference) (source.Snapshot, error) {
	if f.hidden || r.Project != "demo" || r.Actor != "verified" {
		return source.Snapshot{}, source.Hidden
	}
	return source.Snapshot{TicketID: r.ExternalID, ReporterRef: "verified", Summary: "demo", Description: "body", Version: "r2", Control: "active", SourceState: "open", Status: "open"}, nil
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
	var cli string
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
	Register(mux, p, Config{Reader: f, Origin: origin, UploadDir: t.TempDir()})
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
	call("POST", ep+"/messages", msg, "send", str(get(ep), "etag"), 202)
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
	if len(get("/tickets?label=test")["items"].([]any)) != 1 {
		t.Fatal("filtered list")
	}
	f.hidden = false
	off := strings.Replace(body, "true", "false", 1)
	call("PUT", sp, off, "", str(get(sp), "etag"), 200)
	call("GET", ep, "", "", "", 404)
	call("PUT", sp, body, "", str(get(sp), "etag"), 200)
	call("DELETE", sp, "", "", str(get(sp), "etag"), 200)
	call("GET", ep, "", "", "", 404)
}

package retention

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIsolatedUpload(t *testing.T) {
	if os.Getenv("R10_UPLOAD_TEST") != "1" {
		t.Skip("run sh internal/retention/test.sh")
	}
	const bucket = "airedale-attachments"
	const endpoint = "http://127.0.0.1:9000"
	t.Setenv("AIREDALE_S3_BUCKET", bucket)
	t.Setenv("AIREDALE_S3_ENDPOINT", endpoint)
	t.Setenv("AIREDALE_S3_ACCESS_KEY", bucket)
	t.Setenv("AIREDALE_S3_REGION", "us-east-1")
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s3 := func(method, key string, want int) {
		t.Helper()
		body := ""
		if method == "PUT" {
			body = "abc"
		}
		r, e := http.NewRequestWithContext(ctx, method, endpoint+"/"+key, strings.NewReader(body))
		must(e)
		r.Close = true
		r.Header.Set("X-Amz-Content-Sha256", digest(body))
		must(v4.NewSigner().SignHTTP(ctx, aws.Credentials{AccessKeyID: bucket, SecretAccessKey: os.Getenv("AIREDALE_S3_SECRET_KEY")}, r, digest(body), "s3", "us-east-1", time.Now()))
		res, e := storage.Do(r)
		must(e)
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s got %d want %d", method, res.StatusCode, want)
		}
	}
	s3("GET", "collie-evidence/fixture", 403)
	s3("DELETE", "collie-evidence/"+id()+"/"+id(), 403)
	s3("DELETE", bucket+"/unexpected", 403)
	p, e := pgxpool.New(ctx, "host=127.0.0.1 user=airedale_app sslmode=disable dbname=airedale")
	must(e)
	defer p.Close()
	org, ws, user, om, wm, report, token := id(), id(), id(), id(), id(), id(), digest(id())
	seed := func(fn func(func(string, ...any))) {
		tx, e := p.Begin(ctx)
		must(e)
		defer tx.Rollback(ctx)
		exec := func(s string, a ...any) { t.Helper(); _, e := tx.Exec(ctx, s, a...); must(e) }
		exec("SELECT set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true)", org, ws, user)
		fn(exec)
		must(tx.Commit(ctx))
	}
	seed(func(x func(string, ...any)) {
		x("INSERT INTO organizations(id,slug,name,state) VALUES($1,'test','test','active')", org)
		x("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','test',true)", user)
		x("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", om, org, user)
		x("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'test','test','active','T',1,false)", ws, org)
		x("INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id) VALUES($1,$2,'session',$3,now()+interval '1 hour',$4,$5)", id(), user, digest(token), org, ws)
		x("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", wm, org, ws, om)
		x("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,'workspace_admin')", id(), org, ws, wm)
		x("INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at) VALUES($1,$2,$3,'T1',$4,'test','test','{}','open',false,false,1,now())", report, org, ws, user)
	})
	add := func(state string, expired, attached bool) string {
		oid := id()
		key := ws + "/" + oid
		s3("PUT", bucket+"/"+key, 200)
		seed(func(x func(string, ...any)) {
			x("INSERT INTO objects(id,organization_id,workspace_id,bucket,object_key,digest,mime,filename,bytes,state) VALUES($1,$2,$3,$4,$5,$6,'text/plain','fixture',3,$7)", oid, org, ws, bucket, key, digest("abc"), state)
			x("INSERT INTO uploads(id,organization_id,workspace_id,owner_ref,object_id,nonce_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+case when $7 then interval '-1 hour' else interval '1 hour' end)", id(), org, ws, user, oid, id(), expired)
			if attached {
				x("INSERT INTO attachments(id,organization_id,workspace_id,report_id,object_id,caption,author_ref,revision,visibility) VALUES($1,$2,$3,$4,$5,'test',$6,1,'internal')", id(), org, ws, report, oid, user)
			}
		})
		return bucket + "/" + key
	}
	old := add("available", true, false)
	keep := []string{add("pending", true, false), add("quarantined", true, false), add("available", false, false), add("available", false, true)}
	m := http.NewServeMux()
	Register(m, p)
	auth, key, scope := token, id(), ws
	call := func(op, body string, want int) object {
		t.Helper()
		method := "POST"
		if op == "" {
			method = "GET"
		} else if op == "/policy" || op == "/hold" {
			method = "PUT"
		}
		r := httptest.NewRequest(method, "/api/v1/workspaces/"+scope+"/retention"+op, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		key = id()
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s got %d want %d", op, w.Code, want)
		}
		var result object
		must(json.Unmarshal(w.Body.Bytes(), &result))
		return result
	}
	auth = digest(id())
	call("", "", 401)
	auth = token
	scope = id()
	call("", "", 403)
	scope = ws
	usage := func() object { return call("", "", 200)["categories"].([]any)[0].(object) }
	if u := usage(); u["enabled"] != false || u["bytes"] != float64(12) {
		t.Fatal(u)
	}
	tick := func(want int) {
		t.Helper()
		j := job{ws: ws, op: "schedule", key: id()}
		if _, got := j.run(ctx, p, token); got != want {
			t.Fatalf("tick %d", got)
		}
	}
	tick(200)
	preview := func() string {
		t.Helper()
		out := call("/preview", "{}", 200)
		if len(out["items"].([]any)) != 1 {
			t.Fatal("candidate count")
		}
		return `{"previewId":"` + out["previewId"].(string) + `"}`
	}
	saved := key
	first := preview()
	key = saved
	call("/preview", "{}", 409)
	call("/hold", `{"caseId":"`+report+`","held":true}`, 200)
	call("/execute", first, 409)
	if len(call("", "", 200)["holds"].([]any)) != 1 {
		t.Fatal("hold")
	}
	expired := preview()
	seed(func(x func(string, ...any)) {
		x("UPDATE operation_receipts SET checked_at=now()-interval '6 minutes' WHERE action='retention.preview' AND state='accepted'")
	})
	call("/execute", expired, 409)
	changed := preview()
	seed(func(x func(string, ...any)) {
		x("UPDATE objects SET state=state WHERE object_key=$1", strings.TrimPrefix(old, bucket+"/"))
	})
	call("/execute", changed, 409)
	second := preview()
	t.Setenv("AIREDALE_S3_BUCKET", "wrong")
	call("/execute", second, 503)
	t.Setenv("AIREDALE_S3_BUCKET", bucket)
	call("/execute", second, 409)
	s3("HEAD", old, 200)
	third := preview()
	if len(call("/execute", third, 200)["items"].([]any)) != 1 {
		t.Fatal("execute")
	}
	call("/execute", third, 409)
	s3("HEAD", old, 404)
	for _, k := range keep {
		s3("HEAD", k, 200)
	}
	if usage()["bytes"] != float64(9) {
		t.Fatal("usage")
	}
	next := add("available", true, false)
	call("/hold", `{"caseId":"`+report+`","held":false}`, 200)
	if len(call("", "", 200)["holds"].([]any)) != 0 {
		t.Fatal("release")
	}
	seed(func(x func(string, ...any)) {
		x("INSERT INTO retention_defaults(id,organization_id,category,enabled) VALUES($1,$2,'upload',true)", id(), org)
	})
	if usage()["enabled"] != true {
		t.Fatal("organization default")
	}
	call("/policy", `{"category":"upload","days":null,"enabled":false}`, 200)
	tick(200)
	s3("HEAD", next, 200)
	stale := preview()
	call("/policy", `{"category":"upload","days":null,"enabled":true}`, 200)
	call("/execute", stale, 409)
	tick(200)
	s3("HEAD", next, 404)
	deleted, failed := 0, 0
	for _, a := range call("", "", 200)["audit"].([]any) {
		switch a.(object)["action"] {
		case "retention.upload.deleted":
			deleted++
		case "retention.upload.failed":
			failed++
		}
	}
	if deleted != 2 || failed != 1 {
		t.Fatal("audit")
	}
	seed(func(x func(string, ...any)) { x("DELETE FROM member_roles WHERE member_id=$1", wm) })
	call("", "", 403)
	tick(403)
}

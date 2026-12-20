package secrets

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"collie/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

func key() []byte { k := make([]byte, 32); rand.Read(k); return k }
func TestEnvelope(t *testing.T) {
	c := Config{Keys: map[string][]byte{"v1": key()}}
	a, e := c.seal("v1", []byte("one"), []byte("test"))
	if e != nil {
		t.Fatal(e)
	}
	b, _ := c.seal("v1", []byte("one"), []byte("test"))
	if bytes.Equal(a, b) {
		t.Fatal("reused ciphertext")
	}
	if _, e = c.open(a, []byte("two")); e == nil {
		t.Fatal("accepted wrong context")
	}
}

func TestVault(t *testing.T) {
	if len(os.Getenv("COLLIE_IDENTITY_FRESH")) != 64 || os.Getenv("COLLIE_VAULT_URL") == "" {
		t.Skip("run sh internal/identity/test-postgres.sh vault")
	}
	ctx := t.Context()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	app, e := pgxpool.New(ctx, os.Getenv("COLLIE_DATABASE_URL"))
	must(e)
	defer app.Close()
	vault, e := pgxpool.New(ctx, os.Getenv("COLLIE_VAULT_URL"))
	must(e)
	defer vault.Close()
	org, e := identity.Bootstrap(ctx, app, "synthetic", "test-password")
	must(e)
	var user string
	must(app.QueryRow(ctx, "select id from users").Scan(&user))
	token, cid := id(), id()
	_, e = app.Exec(ctx, "insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '1 hour')", cid, user, digest(token))
	must(e)
	dir := t.TempDir()
	socketDir, e := os.MkdirTemp("/tmp", "vault-")
	must(e)
	defer os.Remove(socketDir)
	socket := socketDir + "/test.sock"
	defer os.Remove(socket)
	t.Setenv("COLLIE_VAULT_SOCKET", socket)
	c := Config{Keys: map[string][]byte{"v1": key(), "v2": key()}, MAC: key(), External: map[string]map[string]string{org: {"fixture/a": dir + "/a", "fixture/b": dir + "/b"}}}
	must(os.WriteFile(dir+"/a", []byte("private-A"), 0600))
	must(os.WriteFile(dir+"/b", []byte("private-B"), 0600))
	raw, _ := json.Marshal(c)
	must(os.WriteFile(dir+"/config", raw, 0600))
	must(exec.Command("go", "build", "-o", dir+"/vault", "./cmd/vault").Run())
	cmd := exec.Command(dir + "/vault")
	cmd.Env = []string{"COLLIE_VAULT_CONFIG=" + dir + "/config", "COLLIE_VAULT_SOCKET=" + socket, "COLLIE_VAULT_URL=" + os.Getenv("COLLIE_VAULT_URL")}
	must(cmd.Start())
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	for range 200 {
		if _, e = os.Stat(socket); e == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mux := http.NewServeMux()
	Register(mux, app)
	base := "/api/v1/organizations/" + org + "/secrets"
	send := func(path, body, k, tag string) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Idempotency-Key", k)
		r.Header.Set("If-Match", tag)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	call := func(path, body, k, tag string, want int) (metadata, string) {
		t.Helper()
		w := send(path, body, k, tag)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		if strings.Contains(w.Body.String(), "private-") || strings.Contains(w.Body.String(), "fixture/") {
			t.Fatal("leak")
		}
		var m metadata
		must(json.Unmarshal(w.Body.Bytes(), &m))
		if path == base+"?limit=1" {
			var page struct {
				Items []metadata
				Next  string `json:"nextCursor"`
			}
			must(json.Unmarshal(w.Body.Bytes(), &page))
			if len(page.Items) != 1 || page.Next == "" {
				t.Fatal("page")
			}
			return page.Items[0], page.Next
		}
		return m, w.Header().Get("ETag")
	}
	old := `{"provider":"builtin","value":"private-one"}`
	fresh := `{"provider":"builtin","value":"private-two"}`
	results := make(chan *httptest.ResponseRecorder, 4)
	for range cap(results) {
		go func() { results <- send(base, old, "k", "") }()
	}
	var m metadata
	for range cap(results) {
		w := <-results
		var created metadata
		must(json.Unmarshal(w.Body.Bytes(), &created))
		if w.Code != 200 || created.ID == "" || (m.ID != "" && m.ID != created.ID) {
			t.Fatalf("concurrent create status %d", w.Code)
		}
		m = created
	}
	again, _ := call(base, old, "k", "", 200)
	if again.ID != m.ID || m.ID == "" {
		t.Fatal("replay")
	}
	call(base, fresh, "k", "", 409)
	call(base, `{"provider":"builtin","value":"a","secretRef":"b"}`, "extra", "", 422)
	call(strings.Replace(base, org, id(), 1), "", "", "", 404)
	path := base + "/" + m.ID
	_, tag := call(path, "", "", "", 200)
	const master = "/api/v1/master-key"
	_, mt := call(master, "", "", "", 200)
	call(master+"/rotate", `{"targetVersion":"missing"}`, "bad", mt, 422)
	call(master+"/rotate", `{"targetVersion":"v2"}`, "switch", mt, 200)
	call(master+"/rotate", `{"targetVersion":"v1"}`, "other", mt, 412)
	call(path+"/rotate", fresh, "r", "", 428)
	n, _ := call(path+"/rotate", fresh, "r", tag, 200)
	call(path+"/rotate", fresh, "r", tag, 200)
	call(path+"/rotate", fresh, "new", tag, 412)
	call(base, `{"provider":"external","secretRef":"fixture/unknown"}`, "e", "", 422)
	x, _ := call(base, `{"provider":"external","secretRef":"fixture/a"}`, "e", "", 200)
	_, xt := call(base+"/"+x.ID, "", "", "", 200)
	call(base+"/"+x.ID+"/rotate", old, "mix", xt, 422)
	y, _ := call(base+"/"+x.ID+"/rotate", `{"provider":"external","secretRef":"fixture/b"}`, "r", xt, 200)
	_, cursor := call(base+"?limit=1", "", "", "", 200)
	call(base+"?cursor="+cursor, "", "", "", 200)
	call(base+"?cursor="+cursor+"x", "", "", "", 400)
	if _, e = app.Exec(ctx, "select * from secrets"); e == nil {
		t.Fatal("app access")
	}
	var allowed bool
	must(app.QueryRow(ctx, `select bool_or(has_any_column_privilege(oid,'SELECT,INSERT,UPDATE,REFERENCES') or has_table_privilege(oid,'DELETE,TRUNCATE,TRIGGER')) from pg_class where relname in ('secrets','vault_master','vault_versions','vault_receipts')`).Scan(&allowed))
	if allowed {
		t.Fatal("unexpected app grants")
	}
	if _, e = vault.Exec(ctx, "select digest from credentials"); e == nil {
		t.Fatal("vault credential access")
	}
	tx, e := vault.Begin(ctx)
	must(e)
	defer tx.Rollback(ctx)
	var count int
	must(tx.QueryRow(ctx, "select count(*) from secrets").Scan(&count))
	if count != 0 {
		t.Fatal("unscoped rows")
	}
	q := request{User: user, Org: org, Credential: cid, Proof: digest(token)}
	must(q.authorize(ctx, tx))
	p := processor{c, vault}
	for item, want := range map[metadata]string{m: "private-one", n: "private-two", x: "private-A", y: "private-B"} {
		v, e := p.resolve(ctx, tx, org, item.ID, item.Version)
		must(e)
		if string(v) != want {
			t.Fatal("wrong plaintext")
		}
	}
	must(os.WriteFile(dir+"/a", []byte("changed"), 0600))
	if _, e = p.resolve(ctx, tx, org, x.ID, x.Version); e == nil {
		t.Fatal("mutable external reference")
	}
	must(tx.QueryRow(ctx, "select count(*) from secrets where convert_from(ciphertext,'UTF8')::jsonb->>'Master'='v2'").Scan(&count))
	if count != 1 {
		t.Fatal("master version")
	}
	_, e = tx.Exec(ctx, "select set_config('app.organization_id',$1,true)", id())
	must(e)
	must(tx.QueryRow(ctx, "select count(*) from vault_versions").Scan(&count))
	if count != 0 {
		t.Fatal("cross-org history")
	}
	must(tx.Rollback(ctx))
	a, e := app.Begin(ctx)
	must(e)
	defer a.Rollback(ctx)
	_, e = a.Exec(ctx, "select set_config('app.organization_id',$1,true),set_config('app.user_id',$2,true)", org, user)
	must(e)
	var audit string
	must(a.QueryRow(ctx, "select json_agg(t)::text from audit_logs t").Scan(&audit))
	if strings.Contains(audit, "private-") || strings.Contains(audit, "fixture/") || strings.Count(audit, "vault.") != 4 {
		t.Fatal("audit")
	}
	_, e = a.Exec(ctx, "update organization_members set role='member'")
	must(e)
	_, e = a.Exec(ctx, "update users set platform_admin=false")
	must(e)
	must(a.Commit(ctx))
	call(base, old, "k", "", 403)
	call(master, "", "", "", 403)
	_, e = app.Exec(ctx, "update credentials set revoked_at=now()")
	must(e)
	call(base, "", "", "", 401)
	q.Operation = "list"
	q.Limit = 1
	if _, e = p.run(ctx, q); e != status(401) {
		t.Fatal("stale principal")
	}
}

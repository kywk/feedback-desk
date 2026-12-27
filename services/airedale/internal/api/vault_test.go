package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"airedale/internal/secrets"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Like TestV07, requires its own empty, migrated loopback database.
func TestVaultAPI(t *testing.T) {
	if os.Getenv("AIREDALE_VAULT_TEST") != "1" {
		t.Skip("requires isolated vault fixture")
	}
	ctx := t.Context()
	pool := func(role string) *pgxpool.Pool {
		p, err := pgxpool.New(ctx, "host=127.0.0.1 sslmode=disable dbname=airedale user="+role)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	app, reader := pool("airedale_app"), pool("airedale_vault")
	admin := Account{Login: "vaultadmin", Password: token(), DisplayName: "admin"}
	member := Account{Login: "vaultuser", Password: token(), DisplayName: "member"}
	setup, err := Bootstrap(ctx, app, Setup{Organization: "Vault", Project: "Vault", Slug: "vault", KeyPrefix: "V", Admin: admin, Members: []Account{member}})
	if err != nil {
		t.Fatal(err)
	}
	org := setup["organizationId"].(string)
	mount := filepath.Join(t.TempDir(), "mounted")
	if err := os.WriteFile(mount, []byte("fixture-mounted"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := secrets.Config{Pool: app, MAC: []byte(token()[:32]), Keys: map[string][]byte{"v1": []byte(token()[:32]), "v2": []byte(token()[:32])}, External: map[string]map[string]string{org: {"fixture-ref": mount}}}
	if _, err := secrets.New(cfg); err == nil {
		t.Fatal("accepted app reader")
	}
	cfg.Pool = reader
	vault, err := secrets.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewWithVault(ctx, app, vault)
	if err != nil {
		t.Fatal(err)
	}
	var tag string
	call := func(want int, path, auth, key, match string, body object) object {
		t.Helper()
		method := "GET"
		var b bytes.Buffer
		if body != nil {
			method = "POST"
			json.NewEncoder(&b).Encode(body)
			if key == "" {
				key = id()
			}
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		tag = w.Header().Get("ETag")
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || bytes.Contains(w.Body.Bytes(), []byte("fixture-")) {
			t.Fatalf("vault status or redaction failure: got %d want %d", w.Code, want)
		}
		var out object
		if json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("unexpected response")
		}
		return out
	}
	login := func(a Account) object {
		return call(200, "/auth/local", "", "", "", object{"login": a.Login, "password": a.Password})
	}
	principal := login(admin)
	auth, user := principal["accessToken"].(string), principal["userId"].(string)
	other := login(member)["accessToken"].(string)
	base := "/organizations/" + org + "/secrets"
	const master = "/master-key"
	call(403, base, other, "", "", nil)
	call(403, master, other, "", "", nil)
	call(404, "/organizations/"+id()+"/secrets", auth, "", "", nil)
	key := id()
	input := object{"provider": "builtin", "value": "fixture-original"}
	first := call(200, base, auth, key, "", input)
	sid, ver := first["secretId"].(string), first["keyVersion"].(string)
	if len(first) != 3 || call(200, base, auth, key, "", input)["secretId"] != sid {
		t.Fatal("create replay")
	}
	changed := object{"provider": "builtin", "value": "fixture-next"}
	call(409, base, auth, key, "", changed)
	call(422, base, auth, "", "", object{"provider": "builtin", "value": "fixture-original", "secretRef": "fixture-ref"})
	call(422, base, auth, "", "", object{"provider": "external", "secretRef": "fixture-unknown"})
	call(200, master, auth, "", "", nil)
	oldMaster := tag
	call(422, master+"/rotate", auth, "", oldMaster, object{"targetVersion": "fixture-unconfigured"})
	switchKey := id()
	rotate := object{"targetVersion": "v2"}
	for range 2 {
		if call(200, master+"/rotate", auth, switchKey, oldMaster, rotate)["keyVersion"] != "v2" {
			t.Fatal("master replay")
		}
	}
	call(412, master+"/rotate", auth, "", oldMaster, object{"targetVersion": "v1"})
	resolve := func(secret, version, want string) {
		t.Helper()
		q := &request{ctx: ctx, org: org}
		if err := transaction(q, app, func() {
			q.scope(user)
			current, e := secrets.ReferenceVersion(ctx, q.tx, org, secret)
			check(e)
			if want != "" {
				require(current == version, 409)
			}
			called := false
			err := vault.WithVersion(ctx, q.tx, org, secret, version, func(raw []byte) error { called = true; require(string(raw) == want, 409); return nil })
			require((want != "") == called && called == (err == nil), 409)
		}); err != nil {
			t.Fatal(err)
		}
	}
	resolve(sid, ver, "fixture-original")
	path := base + "/" + sid
	call(200, path, auth, "", "", nil)
	old := tag
	call(428, path+"/rotate", auth, "", "", changed)
	update := id()
	second := call(200, path+"/rotate", auth, update, old, changed)
	if second["rotatedAt"] == nil || second["keyVersion"] == ver || call(200, path+"/rotate", auth, update, old, changed)["keyVersion"] != second["keyVersion"] {
		t.Fatal("rotate replay")
	}
	call(412, path+"/rotate", auth, "", old, changed)
	resolve(sid, ver, "")
	resolve(sid, second["keyVersion"].(string), "fixture-next")
	ext := call(200, base, auth, "", "", object{"provider": "external", "secretRef": "fixture-ref"})
	resolve(ext["secretId"].(string), ext["keyVersion"].(string), "fixture-mounted")
	page := call(200, base+"?limit=1", auth, "", "", nil)
	cursor := page["nextCursor"].(string)
	call(400, base+"?cursor="+cursor+"x", auth, "", "", nil)
	if len(call(200, base+"?cursor="+cursor, auth, "", "", nil)["items"].([]any)) != 1 {
		t.Fatal("pagination")
	}
	// The application cannot read the ciphertext, and a replay must recheck membership.
	q := &request{ctx: ctx, org: org}
	if err := transaction(q, app, func() {
		q.scope(user)
		var readable, leaked bool
		check(q.row("SELECT has_any_column_privilege('vault_versions','SELECT'), EXISTS(SELECT FROM identity_receipts WHERE result::text LIKE '%fixture-%')").Scan(&readable, &leaked))
		require(!readable && !leaked, 409)
		q.exec("UPDATE organization_members SET role='member' WHERE organization_id=$1 AND user_id=$2", org, user)
	}); err != nil {
		t.Fatal(err)
	}
	call(403, base, auth, key, "", input)
	h = handler(app)
	call(503, master, auth, "", "", nil)
}

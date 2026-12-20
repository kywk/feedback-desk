package workspace

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"collie/internal/identity"
	"collie/internal/secrets"
	"collie/internal/template"
	"dbcheck"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Run against a newly provisioned disposable Collie database, like TestManagement.
func TestServiceTokenStatus(t *testing.T) {
	dsn := os.Getenv("T04_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated T04_TEST_DATABASE_URL")
	}
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("invalid test pool")
	}
	defer pool.Close()
	must(dbcheck.Verify(ctx, pool, "collie", "../../db/manifest.json"))
	tx, err := pool.Begin(ctx)
	must(err)
	defer tx.Rollback(ctx)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		must(err)
	}

	org, ws, user, member, foreignOrg, foreignWS := uuid(), uuid(), uuid(), uuid(), uuid(), uuid()
	token := org + "." + ws + "." + user + "." + uuid()
	hash := sha256.Sum256([]byte(token))
	exec("insert into users(id,kind,display_name,platform_admin) values($1,'service','Status',false)", user)
	createWorkspace := func(o, w string) {
		exec("select set_config('app.user_id',$1,true),set_config('app.organization_id',$2,true),set_config('app.workspace_id',$3,true)", user, o, w)
		exec("insert into organizations(id,name,slug,state) values($1,'Status',$2,'active')", o, "status-"+o[24:])
		exec("insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'status','Status','active','S',1,false)", w, o)
	}
	createWorkspace(foreignOrg, foreignWS)
	// Keep the transaction scoped to the token owner's workspace for the inserts.
	createWorkspace(org, ws)
	om := uuid()
	exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", om, org, user)
	exec("insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", member, org, ws, om)
	exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'developer')", uuid(), org, ws, member)
	exec("insert into api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at) values($1,$2,$3,$4,'service',$5,'{tickets:read}',now()+interval '1 hour')", uuid(), org, ws, member, base64.RawURLEncoding.EncodeToString(hash[:]))
	must(tx.Commit(ctx))

	mux := http.NewServeMux()
	identity.Register(mux, pool)
	Register(mux, pool)
	RegisterConnections(mux, pool)
	template.Register(mux, pool)
	secrets.Register(mux, pool)
	check := func(path, bearer string, want int, code string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, r)
		var body struct{ Code string }
		must(json.Unmarshal(out.Body.Bytes(), &body))
		if out.Code != want || body.Code != code || out.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s got %d %q, want %d %q with no-store", path, out.Code, body.Code, want, code)
		}
	}
	check("me", token, 200, "")
	check("workspaces/"+ws, token, 403, "forbidden")
	check("organizations/"+org+"/service-accounts", token, 403, "forbidden")
	for _, resource := range []string{"templates", "connections", "secrets"} {
		check("organizations/"+org+"/"+resource, token, 403, "forbidden")
		path := "organizations/" + foreignOrg + "/" + resource
		check(path, token, 404, "not_found")
		check(path, token+"x", 401, "unauthorized")
	}
	check("workspaces/"+ws+"/connection-grants", token, 403, "forbidden")
	for _, path := range []string{
		"workspaces/" + foreignWS,
		"organizations/" + foreignOrg + "/service-accounts",
		"workspaces/" + foreignWS + "/tokens",
		"workspaces/" + foreignWS + "/connection-grants",
	} {
		check(path, token, 404, "not_found")
		check(path, token+"x", 401, "unauthorized")
	}
}

package platform

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Called with two workspaces in one organization from the synthetic workflow.
func checkConnectionStorage(t *testing.T, app *pgx.Conn, a, other Scope, write func(Scope, string, string, ...any)) {
	t.Helper()
	ctx := t.Context()
	o, w := a.OrganizationID, a.WorkspaceID
	s, c, g, r := NewID(), NewID(), NewID(), NewID()
	const envelope = "INSERT INTO vault_versions(organization_id,secret_id,key_version,master_version,ciphertext) VALUES($1,$2,$3,'v1','synthetic')"
	const grant = "INSERT INTO connection_grants(organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions) VALUES($1,$2,$3,$4,$5,'demo','{read}')"
	const repo = "INSERT INTO repositories(organization_id,workspace_id,id,grant_id,mode,config) VALUES($1,$2,$3,$4,'remote','{}')"
	err := WithScope(ctx, app, a, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO vault_secrets(organization_id,id,provider,key_version) VALUES($1,$2,'builtin','one')", o, s); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, envelope, o, s, "one")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	write(a, "42501", "SELECT ciphertext FROM vault_versions")
	write(a, "42501", "UPDATE vault_versions SET ciphertext='other'")
	write(a, "42501", envelope, NewID(), s, "two")
	write(a, "23505", envelope, o, s, "one")
	write(a, "23503", "UPDATE vault_secrets SET key_version='missing' WHERE id=$1", s)
	write(a, "", `INSERT INTO connections(organization_id,id,name,kind,endpoint,secret_id,secret_version,private_workspace_id,instance_key)
 VALUES($1,$2,'demo','git','https://127.0.0.1/demo',$3,'one',$4,'current')`, o, c, s, w)
	write(other, "23514", grant, o, other.WorkspaceID, NewID(), c, "current")
	write(a, "23514", grant, o, w, NewID(), c, "stale")
	write(a, "", grant, o, w, g, c, "current")
	checkSourceStorage(t, app, a, other, s, write)
	write(a, "23505", grant, o, w, NewID(), c, "current")
	write(other, "23503", repo, o, other.WorkspaceID, NewID(), g)
	write(a, "", repo, o, w, r, g)
	write(a, "", "UPDATE repositories SET config=config WHERE id=$1 AND row_version=1", r)
	write(a, "42501", "UPDATE repositories SET row_version=1")
	write(a, "", "UPDATE connection_grants SET revoked_at=now() WHERE id=$1", g)
	write(a, "23514", "UPDATE connection_grants SET revoked_at=NULL WHERE id=$1", g)
	write(a, "", envelope, o, s, "two")
	write(a, "", "UPDATE vault_secrets SET key_version='two',rotated_at=now() WHERE id=$1", s)
	write(a, "23514", grant, o, w, NewID(), c, "current")

	check := func(conn *pgx.Conn, scope Scope, query string, args ...any) {
		t.Helper()
		if err := WithScope(ctx, conn, scope, func(tx pgx.Tx) error {
			var ok bool
			if err := tx.QueryRow(ctx, query, args...).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				t.Fatalf("unexpected visibility or version: %s", query)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	foreign := Scope{NewID(), w, a.UserID}
	check(app, a, "SELECT row_version=2 FROM repositories WHERE id=$1", r)
	check(app, a, "SELECT row_version=2 AND revoked_at IS NOT NULL FROM connection_grants WHERE id=$1", g)
	check(app, foreign, "SELECT NOT EXISTS(SELECT FROM connections) AND NOT EXISTS(SELECT FROM vault_secrets)")
	for _, scope := range []Scope{other, foreign} {
		check(app, scope, "SELECT NOT EXISTS(SELECT FROM repositories) AND NOT EXISTS(SELECT FROM connection_grants)")
	}
	reader, err := pgx.Connect(ctx, "host=127.0.0.1 user=airedale_vault sslmode=disable dbname=airedale")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close(ctx)
	check(reader, a, "SELECT count(*)=2 FROM vault_versions WHERE secret_id=$1", s)
	check(reader, foreign, "SELECT NOT EXISTS(SELECT FROM vault_versions)")
	var hidden bool
	if err := reader.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM vault_versions)").Scan(&hidden); err != nil || !hidden {
		t.Fatal("reader scope leaked", err)
	}
}

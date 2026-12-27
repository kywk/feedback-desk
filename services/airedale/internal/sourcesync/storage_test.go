package sourcesync

import (
	"errors"
	"os"
	"testing"
	"time"

	"airedale/internal/platform"
	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

// Use only a disposable, migrated local database. Reconnect between commits
// so no in-memory state can substitute for a durable receipt or source fence.
func TestSourceSyncStorage(t *testing.T) {
	socket := os.Getenv("AIREDALE_SYNC_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires isolated PostgreSQL socket")
	}
	if socket[0] != '/' {
		t.Fatal("local socket required")
	}
	ctx := t.Context()
	scope := platform.Scope{OrganizationID: platform.NewID(), WorkspaceID: platform.NewID(), UserID: platform.NewID()}
	org, ws := scope.OrganizationID.String(), scope.WorkspaceID.String()
	cfg, err := pgx.ParseConfig("user=airedale_app dbname=sync_test sslmode=disable port=5432")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Host = socket
	cfg.Fallbacks = nil
	run := func(f func(pgx.Tx) error) {
		t.Helper()
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		if err := platform.WithScope(ctx, conn, scope, f); err != nil {
			t.Fatal(err)
		}
	}
	b := source.Binding{ID: id(), Kind: "jira", Version: 1, Config: []byte(`{"trigger":{"kind":"manual"}}`)}
	now := time.Now().UTC()
	i := tracker.Issue{ID: "42", Title: "synthetic", Revision: "1", UpdatedAt: now}
	var tid string
	run(func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		secret, connection, grant := id(), id(), id()
		exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,'test','active')", org, org)
		exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'w','W','active','A',1,true)", ws, org)
		exec("INSERT INTO vault_secrets(organization_id,id,provider,key_version) VALUES($1,$2,'builtin','one')", org, secret)
		exec("INSERT INTO vault_versions(organization_id,secret_id,key_version,master_version,ciphertext) VALUES($1,$2,'one','v1','synthetic')", org, secret)
		exec("INSERT INTO connections(organization_id,id,name,kind,endpoint,secret_id,secret_version,instance_key) VALUES($1,$2,'tracker','jira','https://127.0.0.1/tracker',$3,'one','tracker')", org, connection, secret)
		exec("INSERT INTO connection_grants(organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions) VALUES($1,$2,$3,$4,'tracker','demo','{read,sync}')", org, ws, grant, connection)
		exec("INSERT INTO source_bindings(organization_id,workspace_id,id,kind,grant_id,connection_id,project_ref) VALUES($1,$2,$3,'jira',$4,$5,'demo')", org, ws, b.ID, grant, connection)
		tid, err = Apply(ctx, tx, org, ws, b, i)
		return err
	})
	run(func(tx pgx.Tx) error {
		same, err := Apply(ctx, tx, org, ws, b, i)
		if err != nil {
			return err
		}
		if same != tid {
			t.Fatal("duplicate ticket")
		}
		i.Closed, i.Revision, i.UpdatedAt = true, "2", now.Add(time.Second)
		_, err = Apply(ctx, tx, org, ws, b, i)
		return err
	})
	run(func(tx pgx.Tx) error {
		i.Closed, i.Revision, i.UpdatedAt = false, "3", now.Add(2*time.Second)
		if _, err := Apply(ctx, tx, org, ws, b, i); err != nil {
			return err
		}
		stale := i
		stale.UpdatedAt, stale.Revision, stale.Closed = now, "1", true
		if _, err := Apply(ctx, tx, org, ws, b, stale); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT round=2 AND write_blocked AND input_revision='i3' AND source_revision='3' AND (SELECT count(*) FROM source_changes)=3 FROM tickets WHERE id=$1`, tid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			t.Fatal("stale or repeated input changed lifecycle")
		}
		if _, err := Reconcile(ctx, tx, org, ws, b, i); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT NOT write_blocked FROM tickets WHERE id=$1", tid).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			t.Fatal("source fence not reconciled")
		}
		task := id()
		if _, err := tx.Exec(ctx, `INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT organization_id,workspace_id,$1,id,round,input_revision,source_revision,control_version,1,'pm','synthetic' FROM tickets WHERE id=$2`, task, tid); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,1,'synthetic',now()+interval '1 hour' FROM tasks WHERE id=$2`, id(), task)
		return err
	})
	// The synthetic binding has no authorized endpoint. Resolution must fence
	// both the ticket and the claimed attempt without contacting a tracker.
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if err = Run(ctx, conn, scope, nil); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected denied binding, got %v", err)
	}
	run(func(tx pgx.Tx) error {
		var blocked bool
		if err := tx.QueryRow(ctx, `SELECT write_blocked AND EXISTS(SELECT FROM task_attempts WHERE phase='stopping')
 AND EXISTS(SELECT FROM source_sync WHERE health='unavailable' AND watermark IS NULL)
 FROM tickets WHERE id=$1`, tid).Scan(&blocked); err != nil {
			return err
		}
		if !blocked {
			t.Fatal("revocation fence lost")
		}
		return nil
	})
}

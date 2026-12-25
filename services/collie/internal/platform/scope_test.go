package platform

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func syntheticID() pgtype.UUID {
	var id pgtype.UUID
	binary.BigEndian.PutUint64(id.Bytes[:8], uint64(time.Now().UnixMilli())<<16)
	rand.Read(id.Bytes[6:])
	id.Bytes[6] = 0x70 | id.Bytes[6]&15
	id.Bytes[8] = 0x80 | id.Bytes[8]&63
	id.Valid = true
	return id
}

func TestScopeRequired(t *testing.T) {
	id := syntheticID()
	bad := id
	bad.Bytes[6] = 0x40
	for _, s := range []Scope{{WorkspaceID: id, UserID: id}, {OrganizationID: id, UserID: id}, {OrganizationID: id, WorkspaceID: id}, {id, id, bad}} {
		if WithScope(t.Context(), nil, s, nil) == nil {
			t.Fatal("accepted invalid scope")
		}
	}
}

// Run only on a dedicated fresh fixture. PGPORT and PGPASSWORD identify
// the local disposable database. No cleanup or repair on failure.
func TestScopeIsolation(t *testing.T) {
	if os.Getenv("COLLIE_V1_FIXTURE") != "1" {
		t.Skip("requires isolated Collie V1")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, "host=127.0.0.1 dbname=collie user=collie_app sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	checkTenantTables(t, conn)
	if t.Failed() {
		t.FailNow() // Never seed an improperly isolated fixture.
	}
	var ok bool
	check(conn.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM organizations)
        AND NOT has_database_privilege(current_database(),'CREATE,TEMP')
        AND NOT has_schema_privilege('public','CREATE')
        AND (SELECT count(*)=1 AND bool_and(version='1' AND success AND type='SQL') FROM flyway_schema_history)
        AND (SELECT count(*)=69 AND count(*) FILTER(WHERE relrowsecurity AND relforcerowsecurity)=63
             AND bool_and(relowner='collie_migrator'::regrole)
             FROM pg_class WHERE relnamespace='public'::regnamespace AND relkind='r' AND relname <> 'flyway_schema_history')`).Scan(&ok))
	if !ok {
		t.Fatal("expected fresh isolated V1 with restricted app")
	}
	a := Scope{syntheticID(), syntheticID(), syntheticID()}
	b := Scope{a.OrganizationID, syntheticID(), a.UserID}
	c := Scope{syntheticID(), syntheticID(), syntheticID()}
	private, member := syntheticID(), syntheticID()
	workspace := `INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)
        VALUES($1,$2,$3,'Synthetic','active','TEST',1,false)`
	insertCase := `INSERT INTO cases(id,organization_id,workspace_id,title,state) VALUES($1,$2,$3,'Example','open')`
	for _, s := range []Scope{a, b, c} {
		check(WithScope(ctx, conn, s, func(tx pgx.Tx) error {
			exec := func(q string, args ...any) { t.Helper(); _, err := tx.Exec(ctx, q, args...); check(err) }
			if s != b {
				exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,'Test','active')", s.OrganizationID, s.OrganizationID.String())
				exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','Test',false)", s.UserID)
			}
			exec(workspace, s.WorkspaceID, s.OrganizationID, s.WorkspaceID.String())
			if s == a {
				exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", member, s.OrganizationID, s.UserID)
				exec(`INSERT INTO connections(id,organization_id,private_workspace_id,kind,name,endpoint,instance_key,enabled,health)
                    VALUES($1,$2,$3,'jira','private','synthetic','test',false,'unknown')`, private, s.OrganizationID, s.WorkspaceID)
				exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
                    VALUES($1,$2,$3,'user','read','case','test','ok')`, syntheticID(), s.OrganizationID, s.WorkspaceID)
			}
			exec(insertCase, syntheticID(), s.OrganizationID, s.WorkspaceID)
			check(tx.QueryRow(ctx, `SELECT count(*)=1 AND bool_and(workspace_id=$1)
                AND scope_id('app.user_id')=$2 AND (SELECT count(*) FROM audit_logs)=$3 FROM cases`,
				s.WorkspaceID, s.UserID, map[bool]int{true: 1}[s == a]).Scan(&ok))
			if !ok {
				t.Fatal("scope leak")
			}
			exec("UPDATE cases SET state='closed' WHERE row_version=1")
			check(tx.QueryRow(ctx, "SELECT row_version=2 FROM cases").Scan(&ok))
			if !ok {
				t.Fatal("version did not advance")
			}
			return nil
		}))
	}
	deny := func(s Scope, code, q string, args ...any) {
		t.Helper()
		err := WithScope(ctx, conn, s, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q, args...); return err })
		var e *pgconn.PgError
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("expected %s, got %v", code, err)
		}
	}
	event := `INSERT INTO outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token,delivered_at)
        VALUES($1,$2,$3,'one','example','{}',now(),1,1,now())`
	check(WithScope(ctx, conn, a, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, event, syntheticID(), a.OrganizationID, a.WorkspaceID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO work_items(id,organization_id,workspace_id,stage,dedup_key,state,priority,available_at,
            attempts,lease_owner,lease_until,lease_token,writer_epoch)
            VALUES($1,$2,$3,'analysis','one','leased',1,now(),1,'test',now()-interval '1 second',1,1)`,
			syntheticID(), a.OrganizationID, a.WorkspaceID)
		return err
	}))
	deny(a, "23505", event, syntheticID(), a.OrganizationID, a.WorkspaceID)
	deny(a, "23514", "UPDATE work_items SET state='completed',lease_owner=NULL,lease_until=NULL WHERE lease_token=1")
	deny(b, "42501", insertCase, syntheticID(), a.OrganizationID, a.WorkspaceID)
	deny(b, "42501", `INSERT INTO connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions)
        VALUES($1,$2,$3,$4,'test','{}')`, syntheticID(), b.OrganizationID, b.WorkspaceID, private)
	deny(c, "23503", "INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", syntheticID(), c.OrganizationID, c.WorkspaceID, member)
	deny(a, "23514", insertCase, pgtype.UUID{Valid: true}, a.OrganizationID, a.WorkspaceID)
	deny(a, "42501", "UPDATE audit_logs SET outcome='changed'")
	deny(a, "42501", "UPDATE flyway_schema_history SET success=false")
	deny(a, "42501", "CREATE TABLE forbidden(id uuid)")
	deny(a, "42501", "SELECT ciphertext FROM secrets")
	check(conn.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM cases) AND NOT EXISTS(SELECT FROM workspaces)
        AND scope_id('app.user_id') IS NULL AND scope_id('app.organization_id') IS NULL
        AND scope_id('app.workspace_id') IS NULL`).Scan(&ok))
	if !ok {
		t.Fatal("transaction settings escaped")
	}
}

// Check the tenant columns independently of the V1 totals. A new table must
// stay isolated even if the table counts are updated in the same migration.
func checkTenantTables(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	var exposed []string
	err := conn.QueryRow(t.Context(), `SELECT ARRAY(
 SELECT c.relname::text FROM pg_class c
 WHERE c.relnamespace='public'::regnamespace AND c.relkind IN ('r','p')
 AND EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid=c.oid AND NOT a.attisdropped
             AND a.attname IN ('organization_id','workspace_id'))
 AND NOT (c.relrowsecurity AND c.relforcerowsecurity AND row_security_active(c.oid))
 ORDER BY c.relname)`).Scan(&exposed)
	if err != nil || len(exposed) != 0 {
		t.Fatalf("tenant tables without enforced RLS: %v (%v)", exposed, err)
	}

	// pg_get_expr renders the V1 predicate in the pinned PostgreSQL 16 fixture.
	const predicate = `((organization_id = scope_id('app.organization_id'::text)) AND (scope_id('app.user_id'::text) IS NOT NULL) AND (workspace_id = scope_id('app.workspace_id'::text)))`
	for table, want := range map[string][]string{
		"agent_rule_sets":      {"active_version", "draft_version"},
		"agent_rules":          {"enabled"},
		"ai_bindings":          {"provider_id", "state", "subproject_ref"},
		"ai_catalogs":          {"etag", "last_success_at", "state", "targets"},
		"agent_attempt_events": {},
		"agent_usage":          {"amount", "currency", "quality"},
	} {
		t.Run(table, func(t *testing.T) {
			var policy, grants bool
			var updates []string
			err := conn.QueryRow(t.Context(), `SELECT
 c.relrowsecurity AND c.relforcerowsecurity AND row_security_active(c.oid)
 AND (SELECT count(*)=1 AND bool_and(polname='tenant_scope' AND polcmd='*' AND polpermissive
      AND polroles=ARRAY['collie_app'::regrole::oid] AND pg_get_expr(polqual,c.oid)=$2
      AND pg_get_expr(polwithcheck,c.oid)=$2) FROM pg_policy WHERE polrelid=c.oid),
 c.relowner='collie_migrator'::regrole AND current_user='collie_app'
 AND (SELECT count(*)=2 AND bool_and(grantee='collie_app'::regrole AND NOT is_grantable
      AND privilege_type IN ('SELECT','INSERT')) FROM aclexplode(c.relacl) WHERE grantee<>c.relowner)
 AND has_table_privilege(c.oid,'SELECT') AND has_table_privilege(c.oid,'INSERT'),
 ARRAY(SELECT CASE WHEN x.grantee='collie_app'::regrole AND x.privilege_type='UPDATE'
           AND NOT x.is_grantable THEN a.attname::text ELSE 'unexpected grant' END
       FROM pg_attribute a CROSS JOIN LATERAL aclexplode(a.attacl) x
       WHERE a.attrelid=c.oid AND NOT a.attisdropped ORDER BY a.attname)
 FROM pg_class c WHERE c.relnamespace='public'::regnamespace AND c.relkind='r' AND c.relname=$1`, table, predicate).Scan(&policy, &grants, &updates)
			if err != nil || !policy || !grants || !slices.Equal(updates, want) {
				t.Fatalf("tenant policy=%t grants=%t update=%v want=%v err=%v", policy, grants, updates, want, err)
			}
		})
	}
}

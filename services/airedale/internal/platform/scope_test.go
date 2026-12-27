package platform

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestMissingScope(t *testing.T) {
	s := Scope{NewID(), NewID(), NewID()}
	s.UserID.Bytes[6] = 0x40
	if WithScope(context.Background(), nil, s, nil) == nil {
		t.Fatal("accepted non-v7 user")
	}
	if WithScope(context.Background(), nil, Scope{}, nil) == nil {
		t.Fatal("accepted empty scope")
	}
}

// db/test.sh runs this binary inside a newly provisioned networkless container.
func TestSynthetic(t *testing.T) {
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" {
		t.Skip("run sh db/test.sh")
	}
	ctx := context.Background()
	const dsn = "host=127.0.0.1 user=airedale_app sslmode=disable dbname="
	conn, err := pgx.Connect(ctx, dsn+"airedale")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if other, err := pgx.Connect(ctx, dsn+"postgres"); err == nil {
		other.Close(ctx)
		t.Fatal("cross database connection")
	}
	a := Scope{NewID(), NewID(), NewID()}
	b := Scope{NewID(), NewID(), NewID()}
	o, w, u := a.OrganizationID, a.WorkspaceID, a.UserID
	r, r2, m, mem, wm, obj := NewID(), NewID(), NewID(), NewID(), NewID(), NewID()
	run := func(s Scope, fn func(pgx.Tx)) {
		t.Helper()
		if err := WithScope(ctx, conn, s, func(tx pgx.Tx) error { fn(tx); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	check := func(row pgx.Row) {
		t.Helper()
		var ok bool
		if err := row.Scan(&ok); err != nil || !ok {
			t.Fatalf("assertion failed: %v", err)
		}
	}
	deny := func(code, q string, args ...any) {
		t.Helper()
		err := WithScope(ctx, conn, a, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q, args...); return err })
		var e *pgconn.PgError
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("%s: wanted %s, got %v", q, code, err)
		}
	}
	check(conn.QueryRow(ctx, "SELECT count(*)=1 FROM flyway_schema_history WHERE success AND version='1' AND type='SQL'"))
	const event = `INSERT INTO report_events(id,organization_id,workspace_id,report_id,revision,kind,actor_ref,occurred_at,message_id,payload)
 VALUES($1,$2,$3,$4,1,$5,'actor',now(),$6,$7)`
	const outbox = `INSERT INTO outbox_events(id,organization_id,workspace_id,event_key,topic,payload,available_at,attempts,lease_token,lease_until)
 VALUES($1,$2,$3,$4,'test','{}',now(),1,1,now()+$5::interval)`
	const finish = "UPDATE outbox_events SET delivered_at=now() WHERE event_key=$1 AND lease_token=1"
	const hold = "INSERT INTO report_holds(id,organization_id,workspace_id,report_id,reason) VALUES($1,$2,$3,$4,'test')"
	const attach = `INSERT INTO attachments(id,organization_id,workspace_id,report_id,object_id,message_id,caption,author_ref,revision,visibility)
 VALUES($1,$2,$3,$4,$5,$6,'',$7,1,'public')`
	run(a, func(tx pgx.Tx) {
		exec := func(q string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, q, args...); err != nil {
				t.Fatal(q, err)
			}
		}
		exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,'a','A','active')", o)
		exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','test',false)", u)
		exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", mem, o, u)
		exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'w','W','active','A',1,true)", w, o)
		exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", wm, o, w, mem)
		exec("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,'developer')", NewID(), o, w, wm)
		for i, id := range []any{r, r2} {
			exec(`INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
 VALUES($1,$2,$3,$4,'ref','test','test','{}','open',false,false,1,now())`, id, o, w, []string{"A-1", "A-2"}[i])
		}
		exec(`INSERT INTO messages(id,organization_id,workspace_id,report_id,author_ref,revision,author_kind,visibility,body)
 VALUES($1,$2,$3,$4,'actor',1,'team','public','test')`, m, o, w, r)
		exec("INSERT INTO message_drafts(id,organization_id,workspace_id,report_id,author_id,body,state) VALUES($1,$2,$3,$4,$5,'draft','draft')", NewID(), o, w, r, wm)
		exec("INSERT INTO objects(id,organization_id,workspace_id,bucket,object_key,digest,mime,filename,bytes,state) VALUES($1,$2,$3,'test','key','hash','text/plain','file',1,'available')", obj, o, w)
		exec("INSERT INTO uploads(id,organization_id,workspace_id,owner_ref,object_id,nonce_hash,expires_at) VALUES($1,$2,$3,'actor',$4,'hash',now()+interval '1 hour')", NewID(), o, w, obj)
		exec(outbox, NewID(), o, w, "expired", "-1 minute")
		exec(outbox, NewID(), o, w, "done", "1 hour")
		exec(finish, "done")
		exec("UPDATE reports SET deleted_at=now(),revision=2 WHERE id=$1", r2)
		exec(event, NewID(), o, w, r, "comment.created", m, "{}")
		check(tx.QueryRow(ctx, "SELECT sequence=1 FROM report_events"))
	})
	check(conn.QueryRow(ctx, "SELECT scope_id('user_id') IS NULL AND NOT EXISTS(SELECT FROM reports)"))
	for _, s := range []Scope{b, {o, b.WorkspaceID, u}, {b.OrganizationID, w, u}} {
		run(s, func(tx pgx.Tx) { check(tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM reports)")) })
	}
	run(Scope{o, w, b.UserID}, func(tx pgx.Tx) { check(tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM message_drafts)")) })
	deny("23514", finish, "expired")
	deny("23505", outbox, NewID(), o, w, "done", "1 hour")
	// The app cannot renumber a report. A soft-deleted key remains reserved
	// even when a new report is inserted through the permitted path.
	deny("42501", "UPDATE reports SET display_key='A-3' WHERE id=$1", r)
	deny("23505", `INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,title,description,labels,status,shared,takeover,revision,latest_activity_at)
        VALUES($1,$2,$3,'A-2','ref','test','test','{}','open',false,false,1,now())`, NewID(), o, w)
	deny("42501", hold, NewID(), o, b.WorkspaceID, r)
	deny("23503", hold, NewID(), o, w, NewID())
	deny("23514", hold, "00000000-0000-4000-8000-000000000000", o, w, r)
	deny("23503", event, NewID(), o, w, r2, "comment.created", m, "{}")
	deny("23514", event, NewID(), o, w, r, "comment.updated", nil, "{}")
	deny("23514", event, NewID(), o, w, r, "ticket.created", m, "{}")
	deny("23514", event, NewID(), o, w, r, "ticket.created", nil, "[]")
	deny("23514", attach, NewID(), o, w, r, obj, m, "wrong")
	deny("23503", attach, NewID(), o, w, r2, obj, m, "actor")
	for _, q := range []string{"CREATE TABLE forbidden(id int)", "CREATE TEMP TABLE forbidden(id int)", "UPDATE flyway_schema_history SET success=false", "DELETE FROM report_events", "UPDATE audit_logs SET outcome='other'", "SELECT * FROM secrets"} {
		deny("42501", q)
	}
	run(a, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, attach, NewID(), o, w, r, obj, m, "actor"); err != nil {
			t.Fatal(err)
		}
		check(tx.QueryRow(ctx, "SELECT count(*)=1 FROM attachments"))
		check(tx.QueryRow(ctx, "SELECT count(*)=1 FROM message_drafts"))
		if _, err := tx.Exec(ctx, "UPDATE messages SET revision=2,body='',deleted_at=now() WHERE row_version=1"); err != nil {
			t.Fatal(err)
		}
		check(tx.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM attachments) AND (SELECT row_version=2 FROM messages)"))
	})
	deny("23514", "UPDATE uploads SET claimed_at=NULL")
	deny("23514", attach, NewID(), o, w, r, obj, nil, "actor")
}

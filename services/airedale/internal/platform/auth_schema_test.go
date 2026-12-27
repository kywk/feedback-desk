package platform

import (
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Exercise discovery as the application role before any tenant is selected.
func TestSyntheticAuthScope(t *testing.T) {
	if os.Getenv("AIREDALE_SYNTHETIC") != "1" {
		t.Skip("run sh db/test.sh")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, "host=127.0.0.1 user=airedale_app sslmode=disable dbname=airedale")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	check := func(q string, args ...any) {
		t.Helper()
		var ok bool
		if err := tx.QueryRow(ctx, q, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: %v", q, err)
		}
	}
	deny := func(code, q string, args ...any) {
		t.Helper()
		exec("SAVEPOINT negative")
		_, err := tx.Exec(ctx, q, args...)
		var e *pgconn.PgError
		if !errors.As(err, &e) || e.Code != code {
			t.Fatalf("%s: want %s, got %v", q, code, err)
		}
		exec("ROLLBACK TO negative")
		exec("RELEASE negative")
	}
	scope := func(u, o, w string) {
		exec("SELECT set_config('app.user_id',$1,true),set_config('app.organization_id',$2,true),set_config('app.workspace_id',$3,true)", u, o, w)
	}
	u, admin, o, w, m, other := NewID().String(), NewID().String(), NewID().String(), NewID().String(), NewID().String(), NewID().String()
	scope(u, o, w)
	exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','member',false),($2,'human','admin',true)", u, admin)
	const org = "INSERT INTO organizations(id,slug,name,state) VALUES($1,$1::uuid::text,'org',$2)"
	exec(org, o, "active")
	exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", m, o, u)
	exec("INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) VALUES($1,$2,'w','W','active','A',1,true)", w, o)
	check(`SELECT time_zone='UTC' AND template_id IS NULL AND auto_triage AND default_product_id IS NULL AND confirmation_policy='{"reminderDays":[3,7],"expireAfterDays":14}'::jsonb FROM workspaces`)
	exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", NewID(), o, w, m)
	exec("SAVEPOINT template_scope")
	exec("UPDATE workspaces SET time_zone='Asia/Taipei'")
	check("SELECT time_zone='Asia/Taipei' FROM workspaces")
	deny("22023", "UPDATE workspaces SET time_zone='Invalid/Zone'")

	template, bound := NewID(), NewID().String()
	const publish = "INSERT INTO templates(id,organization_id,name,version,defaults) VALUES($1,$2,'demo',$3,'{}')"
	const hiddenTemplates = "SELECT NOT EXISTS(SELECT FROM templates)"
	deny("42501", publish, template, o, 1)
	exec(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
		SELECT $1,organization_id,workspace_id,id,'workspace_admin' FROM workspace_members`, NewID())
	exec(publish, template, o, 1)
	deny("23505", publish, NewID(), o, 1)
	exec(publish, NewID(), o, 2)
	check("SELECT max(version)=2 FROM templates")
	deny("42501", publish, NewID(), other, 1)
	deny("42501", "UPDATE templates SET defaults='{}'")
	deny("42501", "DELETE FROM templates")
	deny("42501", "UPDATE workspaces SET template_id=$1", template)
	exec("UPDATE workspace_members SET state='suspended'")
	check(hiddenTemplates)
	deny("42501", publish, NewID(), o, 3)

	scope(u, o, "")
	exec("UPDATE organization_members SET role='organization_admin'")
	check("SELECT count(*)=2 FROM templates")
	deny("42501", publish, NewID(), o, 3)
	exec("UPDATE organization_members SET role='member'")
	check(hiddenTemplates)
	const bindTemplate = `INSERT INTO workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting,template_id)
		VALUES($1,$2,'bound','Bound','active','B',1,false,$3)`
	scope(u, other, bound)
	exec(org, other, "active")
	check(hiddenTemplates)
	deny("23503", bindTemplate, bound, other, template)
	scope(u, o, bound)
	exec(bindTemplate, bound, o, template)
	check(hiddenTemplates)
	exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", NewID(), o, bound, m)
	check("SELECT count(*)=1 AND bool_and(id=$1) FROM templates", template)
	exec("UPDATE organization_members SET state='disabled'")
	check(hiddenTemplates)
	exec("ROLLBACK TO template_scope")
	exec("RELEASE template_scope")

	deny("42501", "INSERT INTO auth_org_index VALUES ($1,'active')", NewID())
	deny("42501", "UPDATE auth_member_index SET role='organization_admin'")
	scope(admin, other, "")
	exec(org, other, "disabled")

	// Anonymous discovery must not expose the directory or change tenant scope.
	scope("", "", "")
	const entry = "SELECT count(*)=1 AND bool_and(organization_id=$2) FROM public_entry($1)"
	const hidden = "SELECT NOT EXISTS(SELECT FROM public_entry($1))"
	check(entry, w, o)
	check(hidden, other)
	check("SELECT NOT EXISTS(SELECT FROM public_entry_index) AND NOT EXISTS(SELECT FROM workspaces) AND NOT EXISTS(SELECT FROM auth_workspaces())")
	scope(u, o, w)
	deny("42501", "UPDATE public_entry_index SET public_reporting=true")
	deny("42501", "INSERT INTO public_entry_index VALUES ($1,$2,'active','active',true)", w, o)
	exec("UPDATE workspaces SET public_reporting=false")
	check(hidden, w)
	exec("UPDATE workspaces SET public_reporting=true,state='disabled'")
	check(hidden, w)
	exec("UPDATE workspaces SET state='active'")
	exec("UPDATE organizations SET state='suspended'")
	check(hidden, w)
	exec("UPDATE organizations SET state='active'")
	check(entry, w, o)

	// The session ID is a scoped principal, never a workspace membership.
	anon, report, product := NewID().String(), NewID(), NewID()
	scope(anon, o, w)
	const issue = "INSERT INTO public_sessions(id,organization_id,workspace_id,digest,expires_at) VALUES($1,$2,$3,$4,now()+interval '15 minutes')"
	deny("42501", issue, NewID(), o, w, "wrong")
	exec(issue, anon, o, w, anon)
	deny("42501", "UPDATE public_sessions SET expires_at=now()")
	deny("42501", "UPDATE public_sessions SET digest='replacement'")
	deny("42501", "DELETE FROM public_sessions")
	const locked = "SELECT report_id IS NULL FROM public_sessions WHERE digest=$1 FOR UPDATE"
	check(locked, anon)
	check("SELECT NOT EXISTS(SELECT FROM auth_workspaces())")
	const invisible = "SELECT NOT EXISTS(SELECT FROM public_sessions)"
	scope(u, o, w)
	check(invisible)
	scope(anon, other, w)
	check(invisible)
	scope(anon, o, other)
	check(invisible)
	scope(anon, o, w)
	const create = `INSERT INTO reports(id,organization_id,workspace_id,display_key,reporter_ref,product_id,title,description,labels,status,shared,takeover,revision,latest_activity_at)
	VALUES($1,$2,$3,$4,$5,$6,'title','original','{}','open',false,false,1,now())`
	foreign := NewID()
	exec(create, foreign, o, w, "A-1", u, product)
	exec(create, report, o, w, "A-2", anon, product)
	deny("42501", "UPDATE reports SET product_id=NULL")
	const bind = "UPDATE public_sessions SET report_id=$1"
	deny("23514", bind, foreign)
	exec(bind, report)
	check("SELECT report_id=$1 FROM public_sessions FOR UPDATE", report)
	deny("23514", bind, report)
	deny("23514", bind, nil)

	expired := NewID().String()
	scope(expired, o, w)
	lateReport := NewID()
	exec(create, lateReport, o, w, "A-3", expired, product)
	deny("42501", `INSERT INTO public_sessions(id,organization_id,workspace_id,digest,expires_at,report_id)
	VALUES($1,$2,$3,$4,now(),$5)`, expired, o, w, expired, lateReport)
	exec(`INSERT INTO public_sessions(id,organization_id,workspace_id,digest,expires_at)
	VALUES($1,$2,$3,$4,now()-interval '1 minute')`, expired, o, w, expired)
	deny("23514", bind, lateReport)

	const empty = "SELECT NOT EXISTS(SELECT FROM auth_organizations()) AND NOT EXISTS(SELECT FROM auth_workspaces())"
	const noWorkspace = "SELECT NOT EXISTS(SELECT FROM auth_workspaces())"
	const visible = "SELECT count(*)=1 FROM auth_workspaces() WHERE organization_id=$1 AND workspace_id=$2"
	scope("", "", "")
	check(empty)
	scope(NewID().String(), "", "")
	check(empty)
	scope(admin, "", "")
	check("SELECT count(*)=2 FROM auth_organizations() WHERE organization_id IN ($1,$2)", o, other)
	check(noWorkspace)
	scope(u, "", "")
	check("SELECT count(*)=1 AND bool_and(organization_id=$1) FROM auth_organizations()", o)
	check(visible, o, w)
	check("SELECT NOT EXISTS(SELECT FROM organizations) AND NOT EXISTS(SELECT FROM workspaces) AND NOT EXISTS(SELECT FROM workspace_members)")

	const receipt = `INSERT INTO identity_receipts(id,actor_ref,action,target_ref,operation_key,request_digest,result)
        VALUES($1,$2,'create','org','key','digest','{}')`
	exec(receipt, NewID(), u)
	deny("23505", receipt, NewID(), u)
	deny("42501", receipt, NewID(), admin)
	deny("42501", "UPDATE identity_receipts SET result='{}'")
	deny("42501", "DELETE FROM identity_receipts")
	scope(admin, "", "")
	check("SELECT NOT EXISTS(SELECT FROM identity_receipts)")
	exec(receipt, NewID(), admin)
	scope(u, o, w)
	check("SELECT count(*)=1 AND bool_and(actor_ref=$1) FROM identity_receipts", u)
	const credential = `INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id)
        VALUES($1,$2,'session',$1::uuid::text,now()+interval '1 hour',$3,$4)`
	session := NewID()
	exec(credential, session, u, nil, nil)
	exec(credential, NewID(), u, o, w)
	deny("23503", credential, NewID(), u, o, nil)
	deny("23503", credential, NewID(), u, nil, w)
	deny("23503", credential, NewID(), u, other, w)
	deny("42501", credential, NewID(), admin, nil, nil)
	deny("42501", "UPDATE credentials SET workspace_id=NULL,organization_id=NULL")
	scope("", "", "")
	check("SELECT NOT EXISTS(SELECT FROM credentials) AND NOT EXISTS(SELECT FROM identity_receipts)")
	exec("SELECT set_config('app.credential_digest',$1,true)", session.String())
	check("SELECT id=$1 FROM credentials WHERE kind='session' FOR UPDATE", session)
	check("SELECT count(*)=1 FROM credentials")
	deny("42501", "UPDATE credentials SET revoked_at=now() WHERE id=$1", session)
	scope(admin, "", "")
	check("SELECT NOT EXISTS(SELECT FROM credentials)")
	scope(u, o, w)
	check("UPDATE credentials SET revoked_at=now() WHERE id=$1 RETURNING row_version=2", session)
	scope("", "", "")
	check("SELECT NOT EXISTS(SELECT FROM credentials)")
	scope(u, o, w)

	exec("UPDATE workspace_members SET state='suspended'")
	check(noWorkspace)
	exec("UPDATE organization_members SET role='organization_admin'")
	exec("UPDATE workspaces SET state='disabled'")
	check(visible, o, w)
	exec("UPDATE organization_members SET role='member'")
	exec("UPDATE workspace_members SET state='active'")
	check(noWorkspace)
	exec("UPDATE workspaces SET state='active'")
	check(visible, o, w)
	exec("UPDATE organization_members SET state='disabled'")
	check(empty)
	exec("UPDATE organization_members SET state='active'")
	check(visible, o, w)
	exec("UPDATE organizations SET state='suspended'")
	check(empty)
	exec("UPDATE organizations SET state='active'")
	check(visible, o, w)
	exec("UPDATE users SET disabled_at=now() WHERE id=$1", u)
	check(empty)
	scope(admin, "", "")
	exec("UPDATE users SET disabled_at=now() WHERE id=$1", admin)
	check(empty)
}

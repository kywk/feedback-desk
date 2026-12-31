package platform

import (
	"testing"

	"airedale/internal/testfixture"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Reuse TestWorkflow's authenticated scopes and synthetic vault version.
func checkSourceStorage(t *testing.T, db *pgx.Conn, a, other Scope, secret pgtype.UUID, write func(Scope, string, string, ...any)) {
	t.Helper()
	o, w := a.OrganizationID, a.WorkspaceID
	orgMember, member, conn, grant, binding := NewID(), NewID(), NewID(), NewID(), NewID()
	exec := func(sql string, args ...any) { t.Helper(); write(a, "", sql, args...) }
	deny := func(code, sql string, args ...any) { t.Helper(); write(a, code, sql, args...) }
	exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','reviewer',false)", a.UserID)
	exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", orgMember, o, a.UserID)
	exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", member, o, w, orgMember)
	exec(`INSERT INTO connections(organization_id,id,name,kind,endpoint,secret_id,secret_version,instance_key)
         VALUES($1,$2,'tracker','jira','https://127.0.0.1/tracker',$3,'one','tracker')`, o, conn, secret)
	exec(`INSERT INTO connection_grants(organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions)
         VALUES($1,$2,$3,$4,'tracker','demo','{read,sync}')`, o, w, grant, conn)
	const bind = `INSERT INTO source_bindings(organization_id,workspace_id,id,kind,grant_id,connection_id,project_ref)
         VALUES($1,$2,$3,'jira',$4,$5,'demo')`
	write(other, "23514", bind, o, other.WorkspaceID, NewID(), grant, conn)
	exec(bind, o, w, binding, grant, conn)
	deny("23505", bind, o, w, NewID(), grant, conn)
	exec("INSERT INTO source_sync(organization_id,workspace_id,binding_id,binding_version,connection_version,grant_version) VALUES($1,$2,$3,1,1,1)", o, w, binding)
	exec("UPDATE source_sync SET health='ready',last_poll=now() WHERE binding_id=$1", binding)
	exec("UPDATE source_bindings SET config='{}' WHERE id=$1 AND row_version=1", binding)
	deny("42501", "UPDATE source_bindings SET grant_id=NULL")
	const imp = `INSERT INTO source_imports(organization_id,workspace_id,id,binding_id,binding_version,from_at,until_at)
         VALUES($1,$2,$3,$4,2,now(),now()+$5::interval)`
	deny("23514", imp, o, w, NewID(), binding, "0 days")
	exec(imp, o, w, NewID(), binding, "1 day")

	account := NewID()
	const link = `INSERT INTO external_accounts(organization_id,workspace_id,id,member_id,connection_id,instance_key,external_user_id,verified_at)
         VALUES($1,$2,$3,$4,$5,'tracker','demo',now())`
	exec(link, o, w, account, member, conn)
	deny("23505", link, o, w, NewID(), member, conn)
	exec("UPDATE external_accounts SET revoked_at=now() WHERE id=$1", account)
	deny("23514", "UPDATE external_accounts SET revoked_at=NULL WHERE id=$1", account)
	exec(link, o, w, NewID(), member, conn)

	ref, receipt, ticket := NewID(), NewID(), NewID()
	exec(`INSERT INTO source_refs(organization_id,workspace_id,id,binding_id,kind,external_id)
         VALUES($1,$2,$3,$4,'jira','17')`, o, w, ref, binding)
	exec("UPDATE source_refs SET external_updated_at=now(),external_snapshot='{}' WHERE id=$1", ref)
	exec(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
         VALUES($1,$2,$3,$4,'worker','event','sync','demo','digest','recorded','{}')`, o, w, receipt, NewID())
	withWorkflowFixture(t, db, a, func(seed testfixture.Exec) {
		testfixture.Ticket(seed, o.String(), w.String(), ticket.String(), ref.String(), receipt.String(), "WF-17", "r1")
	})
	const delivery = "INSERT INTO source_deliveries(organization_id,workspace_id,connection_id,event_id,receipt_id) VALUES($1,$2,$3,'event',$4)"
	exec(delivery, o, w, conn, receipt)
	deny("23505", delivery, o, w, conn, receipt)
	const change = `INSERT INTO source_changes(organization_id,workspace_id,id,binding_id,ticket_id,event_key,source_revision,kind,occurred_at)
         VALUES($1,$2,$3,$4,$5,'event','r1','created',now())`
	deny("23514", change, o, w, NewID(), NewID(), ticket)
	exec(change, o, w, NewID(), binding, ticket)
	deny("23505", change, o, w, NewID(), binding, ticket)
	deny("42501", "DELETE FROM source_changes")

	group, knowledge := NewID(), NewID()
	exec("INSERT INTO cases(organization_id,workspace_id,id,actor_id,reason) VALUES($1,$2,$3,$4,'confirmed')", o, w, group, member)
	const associate = "INSERT INTO case_links(organization_id,workspace_id,case_id,ticket_id,actor_id,active) VALUES($1,$2,$3,$4,$5,true)"
	deny("23503", associate, o, w, group, NewID(), member)
	exec(associate, o, w, group, ticket, member)
	exec("UPDATE case_links SET active=false WHERE case_id=$1 AND row_version=1", group)
	deny("42501", "UPDATE case_links SET row_version=1")
	exec("SELECT 1 FROM case_links WHERE case_id=$1 AND row_version=2 AND NOT active", group)
	const version = `INSERT INTO knowledge_versions(organization_id,workspace_id,knowledge_id,revision,title,body,source_refs,state,actor_id)
         VALUES($1,$2,$3,$4,'demo','verified',ARRAY[$5::text],$6,$7)`
	deny("23514", version, o, w, knowledge, 1, ticket.String(), "confirmed", member)
	exec(version, o, w, knowledge, 1, ticket.String(), "candidate", member)
	deny("23503", version, o, w, knowledge, 3, ticket.String(), "confirmed", member)
	exec(version, o, w, knowledge, 2, ticket.String(), "confirmed", member)
	deny("23505", version, o, w, knowledge, 2, ticket.String(), "rejected", member)
	deny("42501", "UPDATE knowledge_versions SET state='confirmed'")
	for _, scope := range []Scope{other, {NewID(), w, a.UserID}} {
		write(scope, "", `SELECT 1 WHERE NOT EXISTS(SELECT FROM source_sync) AND NOT EXISTS(SELECT FROM source_imports)
            AND NOT EXISTS(SELECT FROM source_changes) AND NOT EXISTS(SELECT FROM source_deliveries)
            AND NOT EXISTS(SELECT FROM external_accounts) AND NOT EXISTS(SELECT FROM cases)
            AND NOT EXISTS(SELECT FROM case_links) AND NOT EXISTS(SELECT FROM knowledge_versions)`)
	}
	exec("UPDATE source_bindings SET deleted_at=now(),enabled=false WHERE id=$1 AND row_version=2", binding)
	deny("23514", "UPDATE source_bindings SET deleted_at=NULL WHERE id=$1", binding)
}

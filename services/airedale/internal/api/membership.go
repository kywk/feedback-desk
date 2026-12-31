package api

import (
	"crypto/subtle"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (q *request) matchesPassword(user string) bool {
	var stored string
	check(q.row("SELECT password_hash FROM users WHERE id=$1 AND login=$2", user, q.input["login"]).Scan(&stored))
	parts := strings.Split(stored, "$")
	return len(parts) == 4 && subtle.ConstantTimeCompare([]byte(stored), []byte(passwordHash(q.input["password"].(string), parts[2]))) == 1
}

const orgMembers = `SELECT jsonb_build_object('userId',u.id,'displayName',u.display_name,'kind',u.kind,'role',o.role,'state',o.state)
 FROM organization_members o JOIN users u ON u.id=o.user_id`
const services = `SELECT jsonb_build_object('userId',u.id,'displayName',u.display_name,'state',o.state)
 FROM organization_members o JOIN users u ON u.id=o.user_id AND u.kind='service'`
const workspaceMembers = `SELECT jsonb_build_object('userId',u.id,'displayName',u.display_name,'roles',ARRAY(SELECT role FROM member_roles WHERE member_id=w.id ORDER BY role))
 FROM organization_members o JOIN users u ON u.id=o.user_id AND u.disabled_at IS NULL
 JOIN workspace_members w ON w.member_id=o.id AND w.state='active' AND o.state='active'`

func (q *request) memberQuery() string {
	if q.ws != "" {
		return workspaceMembers
	}
	if strings.Contains(q.op, "ServiceAccount") {
		return services
	}
	return orgMembers
}
func (q *request) accountView(user string) object {
	var rev string
	check(q.row(`SELECT concat_ws(':',u.row_version,coalesce(o.row_version,0),coalesce(w.row_version,0))
 FROM users u LEFT JOIN organization_members o ON o.user_id=u.id LEFT JOIN workspace_members w ON w.member_id=o.id
 WHERE u.id=$1 AND u.disabled_at IS NULL`, user).Scan(&rev))
	m := collect[object](q, q.memberQuery()+" WHERE u.id=$1", user)
	var view object
	if len(m) > 0 {
		view = m[0]
	} else if q.ws != "" {
		view = q.one("SELECT jsonb_build_object('userId',u.id,'displayName',u.display_name,'state','eligible') FROM users u JOIN organization_members o ON o.user_id=u.id WHERE u.id=$1 AND o.state='active'", user)
	} else {
		require(q.memberQuery() == orgMembers, 404)
		view = q.one("SELECT jsonb_build_object('userId',id,'displayName',display_name,'state','eligible') FROM users WHERE id=$1 AND kind='human'", user)
	}
	q.tag(q.session, q.org, q.ws, rev, view)
	return view
}

func membershipWrite(op string) bool {
	switch op {
	case "putWorkspaceMember", "removeWorkspaceMember", "putOrganizationMember", "removeOrganizationMember", "updateServiceAccount":
		return true
	}
	return false
}

func membershipLookup(op string) bool {
	return op == "lookupWorkspaceMembershipReceipt" || op == "lookupOrganizationMembershipReceipt"
}

func (q *request) lookupMembershipReceipt() {
	fields(q.input, "operation target idempotencyKey", "")
	op, key := q.input["operation"].(string), q.input["idempotencyKey"].(string)
	user := strings.ToLower(q.input["target"].(string))
	require(uuid7.MatchString(user) && operationKey.MatchString(key), 400)
	var receipt string
	if q.ws != "" {
		require(op == "putWorkspaceMember" || op == "removeWorkspaceMember", 400)
		check(q.row(`SELECT id FROM operation_receipts WHERE organization_id=$1 AND workspace_id=$2
 AND actor_ref=$3 AND action=$4 AND target_ref=$5 AND operation_key=$6 AND state='recorded'`, q.org, q.ws, q.actor, op, user, hash(op, user, key)).Scan(&receipt))
	} else {
		require(op == "putOrganizationMember" || op == "removeOrganizationMember", 400)
		target := hash(q.org, user)
		check(q.row(`SELECT id FROM identity_receipts WHERE actor_ref=$1 AND action=$2 AND target_ref=$3 AND operation_key=$4`, q.user, op, target, hash(q.user, op, target, key)).Scan(&receipt))
	}
	q.output = object{"receiptId": receipt, "operation": op, "target": user, "status": "committed"}
}

func account(q *request) {
	q.authenticate()
	if q.ws != "" {
		q.enter()
		require(q.admin(), 403)
	} else {
		memberOp := strings.Contains(q.op, "OrganizationMember")
		if memberOp {
			q.directoryAdmin()
		} else {
			q.orgAdmin()
		}
	}
	if membershipLookup(q.op) {
		q.lookupMembershipReceipt()
		return
	}
	if strings.HasPrefix(q.op, "list") {
		q.page(collect[object](q, q.memberQuery()+" WHERE u.id::text>$1 ORDER BY u.id LIMIT $2", q.cursor(), q.limit+1), "userId")
		return
	}
	if strings.HasPrefix(q.op, "create") {
		q.createAccount()
		return
	}
	user := q.r.PathValue("userId")
	if q.r.Method == "GET" {
		q.output = q.accountView(user)
		return
	}
	if q.ws != "" {
		if q.beginReceipt(user) {
			return
		}
		q.output = q.accountView(user)
		q.precondition()
		change := q.setWorkspaceMember(user)
		q.auditOperation(user, change)
		q.finish(false)
		return
	}
	target := hash(q.org, user)
	if q.onceGlobal(target) {
		return
	}
	q.output = q.accountView(user)
	q.precondition()
	change := q.setOrgMember(user)
	q.saveGlobalChange(target, user, change)
}

func (q *request) createAccount() {
	m := q.input
	if q.op == "createLocalUser" {
		fields(m, "login password displayName", "")
		n := len(m["password"].(string))
		require(n >= 12 && n <= 4096, 422)
	} else {
		fields(m, "displayName", "")
	}
	if q.onceGlobal(q.org) {
		return
	}
	user := id()
	if q.op == "createLocalUser" {
		q.exec("INSERT INTO users(id,kind,display_name,platform_admin,login,password_hash) VALUES($1,'human',$2,false,$3,$4)", user, m["displayName"], m["login"], passwordHash(m["password"].(string), token()))
	} else {
		q.exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'service',$2,false)", user, m["displayName"])
	}
	q.exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", id(), q.org, user)
	q.output = q.accountView(user)
	q.saveGlobal(q.org, user)
}
func (q *request) setOrgMember(user string) object {
	role, state := "member", "disabled"
	switch q.op {
	case "putOrganizationMember":
		fields(q.input, "role state", "")
		role = q.input["role"].(string)
		choices([]string{role}, "organization_admin member")
		require(q.output["kind"] != "service", 403)
	case "updateServiceAccount":
		fields(q.input, "state", "")
	case "removeOrganizationMember":
		require(q.output["state"] != "eligible", 404)
	}
	if q.r.Method != "DELETE" {
		state = q.input["state"].(string)
		choices([]string{state}, "active disabled")
	}
	change := object{"organizationId": q.org, "before": object{"role": q.output["role"], "state": q.output["state"]}, "after": object{"role": role, "state": state}}
	if state == "disabled" {
		require(q.output["state"] != "eligible", 404)
		change["workspaces"] = q.disableAssignments(user)
		change["removedGroupIds"] = collect[string](q, `WITH removed AS (
 DELETE FROM organization_group_members WHERE organization_id=$1 AND organization_member_id=(
 SELECT id FROM organization_members WHERE user_id=$2) RETURNING group_id
 ), bumped AS (
 UPDATE organization_groups SET name=name WHERE id IN (SELECT group_id FROM removed) RETURNING id
 ) SELECT id FROM bumped ORDER BY id`, q.org, user)
	}
	q.exec(`INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(organization_id,user_id) DO UPDATE SET role=excluded.role,state=excluded.state`, id(), q.org, user, role, state)
	var ok bool
	check(q.row("SELECT EXISTS(SELECT FROM organization_members o JOIN users u ON u.id=o.user_id WHERE o.role='organization_admin' AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL)").Scan(&ok))
	if !ok {
		q.adminConflict = "Last human organization administrator"
		require(false, 409)
	}
	if q.r.Method == "DELETE" {
		q.record(user)
	} else {
		q.output = q.accountView(user)
	}
	return change
}

// The organization lock protects the assignment index. Lock affected
// workspaces in UUID order before touching any assignment or preference.
func (q *request) disableAssignments(user string) []object {
	var om string
	check(q.row("SELECT id FROM organization_members WHERE user_id=$1", user).Scan(&om))
	q.exec("SELECT set_config('app.revoking_member_id',$1,true)", om)
	ids := collect[string](q, `SELECT workspace_id FROM auth_assignment_index
 WHERE organization_id=$1 AND member_id=$2 AND state<>'disabled' ORDER BY workspace_id`, q.org, om)
	q.exec("SELECT set_config('app.revoking_member_id','',true)")
	// Pipeline both passes. Each statement executes under its own workspace
	// scope and a failure aborts the entire transaction, including preferences.
	changes := make([]object, 0, len(ids))
	batch := &pgx.Batch{}
	const scope = "SELECT set_config('app.workspace_id',$1,true)"
	for _, ws := range ids {
		batch.Queue(scope, ws)
		batch.Queue("SELECT id FROM workspaces WHERE id=$1 FOR UPDATE", ws).QueryRow(func(row pgx.Row) error {
			var locked string
			return row.Scan(&locked)
		})
	}
	for _, ws := range ids {
		batch.Queue(scope, ws)
		batch.Queue(`WITH disabled AS (
 UPDATE workspace_members SET state='disabled' WHERE member_id=$1 AND state<>'disabled' RETURNING id
 ), revoked AS (
 UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL AND member_id IN (SELECT id FROM disabled)
 ), removed AS (
 DELETE FROM member_roles WHERE member_id IN (SELECT id FROM disabled) RETURNING role
 ) SELECT ARRAY(SELECT role FROM removed ORDER BY role) FROM disabled`, om).QueryRow(func(row pgx.Row) error {
			var before []string
			if err := row.Scan(&before); err != nil {
				return err
			}
			changes = append(changes, object{"workspaceId": ws, "before": before, "after": []string{}})
			return nil
		})
		batch.Queue(workspaceAdminSQL).QueryRow(func(row pgx.Row) error { return q.requireWorkspaceAdmin(row, ws) })
	}
	batch.Queue(scope, "")
	check(q.tx.SendBatch(q.ctx, batch).Close())
	return changes
}

func (q *request) setWorkspaceMember(user string) object {
	var om, kind, wm string
	check(q.row("SELECT o.id,u.kind FROM organization_members o JOIN users u ON u.id=o.user_id WHERE o.user_id=$1 AND o.state='active' AND u.disabled_at IS NULL", user).Scan(&om, &kind))
	roles := []string{}
	state := "disabled"
	if q.r.Method == "PUT" {
		fields(q.input, "roles", "")
		roles = q.input["roles"].([]string)
		choices(roles, "workspace_admin developer reviewer viewer reporter")
		require(kind == "human" || !slices.Contains(roles, "workspace_admin"), 403)
		state = "active"
	} else {
		require(q.output["state"] != "eligible", 404)
	}
	check(q.row(`INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(organization_id,workspace_id,member_id) DO UPDATE SET state=excluded.state RETURNING id`, id(), q.org, q.ws, om, state).Scan(&wm))
	q.exec("UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL AND member_id=$1", wm)
	before := collect[string](q, `WITH removed AS (DELETE FROM member_roles WHERE member_id=$1 RETURNING role)
 SELECT role FROM removed ORDER BY role`, wm)
	if len(roles) > 0 {
		ids := make([]string, len(roles))
		for i := range ids {
			ids[i] = id()
		}
		q.exec(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT x.id,$1,$2,$3,x.role FROM unnest($4::uuid[],$5::text[]) AS x(id,role)`, q.org, q.ws, wm, ids, roles)
	}
	check(q.requireWorkspaceAdmin(q.row(workspaceAdminSQL), q.ws))
	if state == "disabled" {
		q.record(user)
	} else {
		q.output = q.accountView(user)
	}
	return object{"before": before, "after": roles}
}

const workspaceAdminSQL = `SELECT EXISTS(SELECT FROM member_roles r JOIN workspace_members w ON w.id=r.member_id JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE r.role='workspace_admin' AND w.state='active' AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL)`

func (q *request) requireWorkspaceAdmin(row pgx.Row, ws string) error {
	var ok bool
	if err := row.Scan(&ok); err != nil {
		return err
	}
	if !ok {
		q.adminConflict = "Last human workspace administrator: " + ws
		return problem(409)
	}
	return nil
}

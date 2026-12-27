package api

import (
	"crypto/subtle"
	"slices"
	"strings"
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

func account(q *request) {
	q.authenticate()
	if q.ws != "" {
		q.enter()
		require(q.admin(), 403)
	} else {
		q.orgAdmin()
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
	q.output = q.accountView(user)
	if q.r.Method == "GET" {
		return
	}
	if q.ws != "" {
		if q.replay(user) {
			return
		}
		q.precondition()
		q.setWorkspaceMember(user)
		q.finish(false)
		return
	}
	target := hash(q.org, user)
	if q.onceGlobal(target) {
		return
	}
	q.precondition()
	q.setOrgMember(user)
	q.saveGlobal(target, user)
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
func (q *request) setOrgMember(user string) {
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
	// Resolve assignments while the caller is still an active administrator,
	// including when removing their own membership.
	if state == "disabled" {
		for _, q.ws = range q.candidates("workspace", "") {
			q.scope(q.user)
			var affected bool
			check(q.row(`SELECT EXISTS(SELECT FROM workspace_members w JOIN organization_members o ON o.id=w.member_id WHERE o.user_id=$1 AND w.state='active')`, user).Scan(&affected))
			if !affected {
				continue
			}
			q.exec(`UPDATE workspace_members SET state='disabled' WHERE member_id IN (SELECT id FROM organization_members WHERE user_id=$1)`, user)
			q.revokeMember(user)
			q.requireWorkspaceAdmin()
		}
		q.ws = ""
		q.scope(q.user)
	}
	q.exec(`INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(organization_id,user_id) DO UPDATE SET role=excluded.role,state=excluded.state`, id(), q.org, user, role, state)
	var ok bool
	check(q.row("SELECT EXISTS(SELECT FROM organization_members o JOIN users u ON u.id=o.user_id WHERE o.role='organization_admin' AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL)").Scan(&ok))
	require(ok, 409)
	if q.r.Method == "DELETE" {
		q.record(user)
	} else {
		q.output = q.accountView(user)
	}
}
func (q *request) revokeMember(user string) {
	q.exec(`UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE revoked_at IS NULL AND member_id IN
 (SELECT w.id FROM workspace_members w JOIN organization_members o ON w.member_id=o.id WHERE o.user_id=$1)`, user)
}
func (q *request) setWorkspaceMember(user string) {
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
	q.revokeMember(user)
	q.exec("DELETE FROM member_roles WHERE member_id=$1", wm)
	for _, role := range roles {
		q.addRole(wm, role)
	}
	q.requireWorkspaceAdmin()
	if state == "disabled" {
		q.record(user)
	} else {
		q.output = q.accountView(user)
	}
}

func (q *request) requireWorkspaceAdmin() {
	var ok bool
	check(q.row(`SELECT EXISTS(SELECT FROM member_roles r JOIN workspace_members w ON w.id=r.member_id JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE r.role='workspace_admin' AND w.state='active' AND o.state='active' AND u.kind='human' AND u.disabled_at IS NULL)`).Scan(&ok))
	require(ok, 409)
}

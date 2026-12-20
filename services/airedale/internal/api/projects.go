package api

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

func registerProjects(add routes) {
	add("GET /api/v1/workspaces", "listProjects", projects)
	add("POST /api/v1/organizations/{organizationId}/workspaces", "createProject", createProject)
	add("GET "+workspace, "readProject", project)
	add("PUT "+workspace, "updateProject", project)
	add("GET "+workspace+"/members", "listMembers", members)
	add("GET "+workspace+"/members/{memberId}", "readMember", member)
	add("PUT "+workspace+"/members/{memberId}", "setMember", member)
	add("GET "+workspace+"/tokens", "listTokens", tokens)
	add("POST "+workspace+"/tokens", "issueToken", issueToken)
	add("GET "+workspace+"/tokens/{tokenId}", "readToken", tokenInfo)
	add("DELETE "+workspace+"/tokens/{tokenId}", "revokeToken", tokenInfo)
}

func (q *request) insertProject() {
	m := q.input
	q.exec(`INSERT INTO workspaces(id,organization_id,name,slug,key_prefix,next_number,public_reporting,state) VALUES($1,$2,$3,$4,$5,1,$6,$7)`, q.ws, q.org, m["name"], m["slug"], m["keyPrefix"], m["publicReporting"], m["state"])
}

func (q *request) addMember(om, role string) {
	q.member = id()
	q.exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", q.member, q.org, q.ws, om)
	q.addRole(q.member, role)
}

func (q *request) addRole(wm, role string) {
	q.exec("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,$5)", id(), q.org, q.ws, wm, role)
}

func (q *request) project() object {
	var m object
	var version int64
	check(q.row(`SELECT jsonb_build_object('workspaceId',id,'organizationId',organization_id,'name',name,'slug',slug,'keyPrefix',key_prefix,'publicReporting',public_reporting,'state',state),row_version FROM workspaces WHERE id=$1`, q.ws).Scan(&m, &version))
	m["roles"] = q.roles
	q.tag(m, version)
	return m
}

func projects(q *request) {
	q.authenticate()
	var all []object
	for _, q.org = range q.organizations() {
		q.scope(q.user)
		for _, q.ws = range collect[string](q, "SELECT id::text FROM workspaces WHERE id::text>$1 ORDER BY id FOR SHARE", q.cursor()) {
			q.scope(q.user)
			if q.membership() {
				m := q.project()
				if m["state"] == "active" || q.admin() {
					all = append(all, m)
				}
			}
		}
	}
	slices.SortFunc(all, func(a, b object) int { return strings.Compare(a["workspaceId"].(string), b["workspaceId"].(string)) })
	q.etag = ""
	q.page(all, "workspaceId")
}

func validateProject(m object) {
	fields(m, "name slug keyPrefix publicReporting state", "")
	choices([]string{m["state"].(string)}, "active disabled suspended")
}

func createProject(q *request) {
	q.authenticate()
	validateProject(q.input)
	q.org = q.r.PathValue("organizationId")
	q.scope(q.user)
	var om, role string
	check(q.row(`SELECT o.id,o.role FROM organization_members o JOIN organizations g ON g.id=o.organization_id WHERE g.state='active' AND o.user_id=$1 AND o.state='active' FOR UPDATE OF o FOR SHARE OF g`, q.user).Scan(&om, &role))
	require(role == "organization_admin", 403)
	// Organization-wide idempotency index for a workspace that did not exist yet.
	actor := hash(q.org, q.user, q.key)
	err := q.row("SELECT target_ref FROM system_audit WHERE action=$1 AND actor_ref=$2", q.op, actor).Scan(&q.ws)
	if err == nil {
		q.scope(q.user)
		require(q.membership() && q.admin(), 404)
		require(q.replay(q.org), 409)
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	q.ws = id()
	q.scope(q.user)
	q.insertProject()
	q.addMember(om, "workspace_admin")
	q.roles = []string{"workspace_admin"}
	q.systemAudit(actor, q.ws)
	q.replay(q.org)
	q.output = q.project()
	q.etag = ""
	q.finish(false)
}

func project(q *request) {
	q.authorize("")
	q.output = q.project()
	if q.op == "readProject" {
		return
	}
	require(q.admin(), 403)
	m := q.input
	validateProject(m)
	if q.replay(q.ws) {
		q.etag = ""
		return
	}
	q.precondition()
	q.exec("UPDATE workspaces SET name=$2,slug=$3,key_prefix=$4,public_reporting=$5,state=$6 WHERE id=$1", q.ws, m["name"], m["slug"], m["keyPrefix"], m["publicReporting"], m["state"])
	q.output = q.project()
	q.etag = ""
	q.finish(false)
}

const memberSQL = `SELECT jsonb_build_object('memberId',coalesce(w.id,o.id),'displayName',u.display_name,
 'roles',CASE WHEN w.id IS NULL THEN ARRAY['reporter'] ELSE ARRAY(SELECT role FROM member_roles WHERE member_id=w.id ORDER BY role) END,
 'state',coalesce(w.state,'disabled'))
 FROM organization_members o JOIN users u ON u.id=o.user_id LEFT JOIN workspace_members w ON w.member_id=o.id
 WHERE o.state='active' AND u.disabled_at IS NULL`

func members(q *request) {
	q.authorize("")
	require(q.team(), 403)
	q.page(collect[object](q, memberSQL+" AND w.state='active' AND w.id::text>$1 ORDER BY w.id LIMIT $2", q.cursor(), q.limit+1), "memberId")
}

func member(q *request) {
	q.authorize("")
	require(q.admin(), 403)
	target := q.r.PathValue("memberId")
	var om, wm string
	var version int64
	check(q.row(`SELECT o.id,coalesce(w.id::text,''),coalesce(w.row_version,0) FROM organization_members o LEFT JOIN workspace_members w ON w.member_id=o.id WHERE o.id=$1 OR w.id=$1 FOR SHARE OF o`, target).Scan(&om, &wm, &version))
	q.output = q.one(memberSQL+" AND o.id=$1", om)
	q.tag(q.ws, q.output, version)
	if q.op == "readMember" {
		return
	}
	m := q.input
	fields(m, "state roles", "")
	roles := m["roles"].([]string)
	choices(roles, "workspace_admin developer reviewer viewer reporter")
	choices([]string{m["state"].(string)}, "active disabled suspended")
	if q.replay(target) {
		q.etag = ""
		return
	}
	q.precondition()
	if wm == "" {
		wm = id()
		q.exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,$5)", wm, q.org, q.ws, om, m["state"])
	} else {
		q.exec("UPDATE workspace_members SET state=$1 WHERE id=$2", m["state"], wm)
		q.exec("DELETE FROM member_roles WHERE member_id=$1", wm)
		q.exec("UPDATE api_tokens SET revoked_at=now() WHERE member_id=$1 AND revoked_at IS NULL", wm)
	}
	for _, role := range roles {
		q.addRole(wm, role)
	}
	var valid bool
	check(q.row(`SELECT EXISTS(SELECT FROM workspace_members w JOIN member_roles r ON r.member_id=w.id JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id WHERE r.role='workspace_admin' AND w.state='active' AND o.state='active' AND u.disabled_at IS NULL AND u.kind='human')`).Scan(&valid))
	require(valid, 409)
	q.output = q.one(memberSQL+" AND o.id=$1", om)
	q.finish(false)
}

const tokenSQL = `SELECT jsonb_strip_nulls(jsonb_build_object('tokenId',id,'memberId',member_id,'createdAt',created_at,'revokedAt',revoked_at,
 'grant',jsonb_build_object('kind',kind,'scopes',scopes,'expiresAt',expires_at,'memberId',CASE WHEN kind='service' THEN member_id END)))
 FROM api_tokens WHERE (member_id=$1 OR ($2 AND kind='service'))`

func tokens(q *request) {
	q.authorize("")
	q.page(collect[object](q, tokenSQL+" AND id::text>$3 ORDER BY id LIMIT $4", q.member, q.admin(), q.cursor(), q.limit+1), "tokenId")
}

func tokenInfo(q *request) {
	q.authorize("")
	target := q.r.PathValue("tokenId")
	q.output = q.one(tokenSQL+" AND id=$3", q.member, q.admin(), target)
	q.tag(q.output)
	if q.op == "readToken" {
		return
	}
	if q.replay(target) {
		q.etag = ""
		return
	}
	q.precondition()
	require(q.output["revokedAt"] == nil, 409)
	q.exec("UPDATE api_tokens SET revoked_at=now() WHERE id=$1", target)
	q.record(target)
	q.finish(false)
}

func issueToken(q *request) {
	q.authorize("")
	m := q.input
	fields(m, "kind scopes expiresAt", "memberId")
	scopes := m["scopes"].([]string)
	target := q.member
	if m["kind"] != "service" {
		require(m["memberId"] == nil, 400)
	}
	switch m["kind"] {
	case "api", "cli":
		choices(scopes, "tickets:read tickets:write messages:write attachments:write mcp")
	case "inspection":
		require(q.team(), 403)
		choices(scopes, "inspection:read inspection:reply inspection:confirm")
	case "service":
		require(q.admin(), 403)
		choices(scopes, "changes:read tickets:read messages:write")
		target, _ = m["memberId"].(string)
		require(uuid.MatchString(target), 400)
		check(q.row(`SELECT w.id FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE w.id=$1 AND u.kind='service' AND u.disabled_at IS NULL AND o.state='active' AND w.state='active' AND EXISTS(SELECT FROM member_roles WHERE member_id=w.id AND role<>'reporter') FOR SHARE OF o,u`, target).Scan(&target))
	default:
		require(false, 400)
	}
	expires, err := time.Parse(time.RFC3339Nano, m["expiresAt"].(string))
	require(err == nil, 400)
	if q.replay(target) {
		return
	}
	require(expires.After(time.Now()), 422)
	raw, tid := token(), id()
	q.exec(`INSERT INTO api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, tid, q.org, q.ws, target, m["kind"], digest(raw), scopes, expires)
	q.output = object{"tokenId": tid, "accessToken": raw, "expiresAt": expires}
	q.finish(true)
}

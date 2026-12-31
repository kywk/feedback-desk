package api

import (
	"errors"
	"regexp"
	"strings"

	"airedale/internal/intake"
	"github.com/jackc/pgx/v5"
)

func registerProjects(add routes) {
	add("GET /api/v1/organizations", "listOrganizations", organization)
	add("POST /api/v1/organizations", "createOrganization", organization)
	add("GET /api/v1/organizations/{organizationId}", "readOrganization", organization)
	add("PUT /api/v1/organizations/{organizationId}", "updateOrganization", organization)
	add("GET /api/v1/organizations/{organizationId}/access-matrix", "readAccessMatrix", directory)
	add("GET /api/v1/organizations/{organizationId}/groups", "listOrganizationGroups", directory)
	add("POST /api/v1/organizations/{organizationId}/groups", "createOrganizationGroup", directory)
	add("GET /api/v1/organizations/{organizationId}/groups/{groupId}", "readOrganizationGroup", directory)
	add("PUT /api/v1/organizations/{organizationId}/groups/{groupId}", "replaceOrganizationGroup", directory)
	add("DELETE /api/v1/organizations/{organizationId}/groups/{groupId}", "deleteOrganizationGroup", directory)
	add("POST /api/v1/organizations/{organizationId}/group-receipt-lookup", "lookupOrganizationGroupReceipt", directory)
	add("POST /api/v1/organizations/{organizationId}/users", "createLocalUser", account)
	add("POST /api/v1/organizations/{organizationId}/membership-receipt-lookup", "lookupOrganizationMembershipReceipt", account)
	add("GET /api/v1/organizations/{organizationId}/members", "listOrganizationMembers", account)
	add("GET /api/v1/organizations/{organizationId}/members/{userId}", "readOrganizationMember", account)
	add("PUT /api/v1/organizations/{organizationId}/members/{userId}", "putOrganizationMember", account)
	add("DELETE /api/v1/organizations/{organizationId}/members/{userId}", "removeOrganizationMember", account)
	add("POST /api/v1/workspaces/{workspaceId}/membership-receipt-lookup", "lookupWorkspaceMembershipReceipt", account)
	add("GET /api/v1/workspaces/{workspaceId}/members", "listWorkspaceMembers", account)
	add("GET /api/v1/workspaces/{workspaceId}/members/{userId}", "readWorkspaceMember", account)
	add("PUT /api/v1/workspaces/{workspaceId}/members/{userId}", "putWorkspaceMember", account)
	add("DELETE /api/v1/workspaces/{workspaceId}/members/{userId}", "removeWorkspaceMember", account)
	add("GET /api/v1/organizations/{organizationId}/service-accounts", "listServiceAccounts", account)
	add("POST /api/v1/organizations/{organizationId}/service-accounts", "createServiceAccount", account)
	add("GET /api/v1/organizations/{organizationId}/service-accounts/{userId}", "readServiceAccount", account)
	add("PUT /api/v1/organizations/{organizationId}/service-accounts/{userId}", "updateServiceAccount", account)
	add("GET /api/v1/organizations/{organizationId}/workspaces", "listWorkspaces", project)
	add("POST /api/v1/organizations/{organizationId}/workspaces", "createWorkspace", project)
	add("GET /api/v1/workspaces/{workspaceId}", "readWorkspace", project)
	add("PUT /api/v1/workspaces/{workspaceId}", "updateWorkspace", project)
	add("POST /api/v1/workspaces/{workspaceId}/tokens", "issueToken", tokenEndpoint)
	add("GET /api/v1/workspaces/{workspaceId}/tokens", "listTokens", tokenEndpoint)
	add("GET /api/v1/workspaces/{workspaceId}/tokens/{tokenId}", "readToken", tokenEndpoint)
	add("DELETE /api/v1/workspaces/{workspaceId}/tokens/{tokenId}", "revokeToken", tokenEndpoint)
}
func (q *request) insertProject() {
	m := q.input
	q.exec(`INSERT INTO workspaces(id,organization_id,name,slug,key_prefix,next_number,public_reporting,state) VALUES($1,$2,$3,$4,$5,1,$6,$7)`, q.ws, q.org, m["name"], m["slug"], m["keyPrefix"], m["publicReporting"], m["state"])
	check(intake.InitWorkspace(q.ctx, q.tx, q.org, q.ws))
}

func (q *request) addMember(om, role string) {
	q.member = id()
	q.exec("INSERT INTO workspace_members(id,organization_id,workspace_id,member_id,state) VALUES($1,$2,$3,$4,'active')", q.member, q.org, q.ws, om)
	q.addRole(q.member, role)
}

func (q *request) addRole(wm, role string) {
	q.exec("INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) VALUES($1,$2,$3,$4,$5)", id(), q.org, q.ws, wm, role)
}

func (q *request) candidates(kind, after string) []string {
	if kind == "organization" {
		return collect[string](q, "SELECT organization_id::text FROM public.auth_organizations() WHERE organization_id::text>$1 ORDER BY organization_id", after)
	}
	return collect[string](q, "SELECT workspace_id::text FROM public.auth_workspaces() WHERE organization_id=$1 AND workspace_id::text>$2 ORDER BY workspace_id", q.org, after)
}

var slugPattern = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func (q *request) orgAccess() (string, string) {
	q.scope(q.user)
	// Serialize membership mutations before reading either administrator.
	// A waiter gets a fresh READ COMMITTED snapshot after a concurrent removal.
	if membershipWrite(q.op) || groupWrite(q.op) {
		q.exec("SELECT id FROM organizations WHERE id=$1 FOR UPDATE", q.org)
	}
	var om, role string
	lock := " FOR SHARE OF g,o"
	if (q.r.Method != "GET" && !membershipLookup(q.op) && q.op != "lookupOrganizationGroupReceipt") || runOperation(q.op) {
		lock = " FOR UPDATE OF g,o"
	}
	err := q.row(`SELECT o.id,o.role FROM organizations g JOIN organization_members o ON o.organization_id=g.id
 WHERE g.state='active' AND o.user_id=$1 AND o.state='active'`+lock, q.user).Scan(&om, &role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ""
	}
	check(err)
	return om, role
}
func (q *request) orgAdmin() string {
	q.org = q.r.PathValue("organizationId")
	om, role := q.orgAccess()
	require(om != "", 404)
	require(role == "organization_admin", 403)
	return om
}

func (q *request) readOrg() object {
	var m object
	var v int64
	check(q.row("SELECT jsonb_build_object('organizationId',id,'slug',slug,'name',name,'state',state),row_version FROM organizations WHERE id=$1 FOR SHARE", q.org).Scan(&m, &v))
	q.tag(m, v)
	return m
}

func organization(q *request) {
	q.authenticate()
	q.org = q.r.PathValue("organizationId")
	switch q.op {
	case "listOrganizations":
		var items []object
		for _, q.org = range q.candidates("organization", q.cursor()) {
			om, _ := q.orgAccess()
			if om != "" || q.platformAdmin {
				items = append(items, q.readOrg())
			}
			if len(items) > q.limit {
				break
			}
		}
		q.etag = ""
		q.page(items, "organizationId")
	case "readOrganization":
		om, _ := q.orgAccess()
		require(om != "" || q.platformAdmin, 404)
		q.output = q.readOrg()
	case "createOrganization":
		require(q.platformAdmin, 403)
		fields(q.input, "slug name", "")
		require(slugPattern.MatchString(q.input["slug"].(string)), 400)
		if q.onceGlobal("platform") {
			return
		}
		q.org = id()
		q.scope(q.user)
		q.exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,$3,'active')", q.org, q.input["slug"], q.input["name"])
		q.exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'organization_admin','active')", id(), q.org, q.user)

		q.output = q.readOrg()
		q.saveGlobal("platform", q.org)
	case "updateOrganization":
		require(q.platformAdmin, 403)
		fields(q.input, "name state", "")
		choices([]string{q.input["state"].(string)}, "active disabled")
		q.scope(q.user)
		q.exec("SELECT id FROM organizations WHERE id=$1 FOR UPDATE", q.org)
		if q.onceGlobal(q.org) {
			return
		}
		q.readOrg()
		q.precondition()
		q.exec("UPDATE organizations SET name=$2,state=$3 WHERE id=$1", q.org, q.input["name"], q.input["state"])
		q.output = q.readOrg()
		q.saveGlobal(q.org, q.org)
	}
}

func (q *request) readProject() object {
	var m object
	var version int64
	check(q.row(`SELECT jsonb_build_object('workspaceId',id,'organizationId',organization_id,'name',name,'slug',slug,'publicReporting',public_reporting,'state',state,
 'autoTriage',auto_triage,'confirmationPolicy',confirmation_policy) ||
 CASE WHEN template_id IS NULL THEN '{}'::jsonb ELSE
 (SELECT jsonb_build_object('templateId',t.id,'defaults',t.defaults) FROM templates t
 WHERE t.organization_id=workspaces.organization_id AND t.id=workspaces.template_id) END ||
 CASE WHEN default_product_id IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('defaultProductId',default_product_id) END,row_version FROM workspaces WHERE id=$1`, q.ws).Scan(&m, &version))
	require(m != nil, 404)
	m["roles"] = q.roles
	m["missing"] = []string{"sources", "repositories", "agents", "verification"}
	if m["templateId"] != nil {
		m["missing"] = []string{"credentials", "grants", "sources", "repositories", "agents", "verification"}
	}
	q.tag(q.session, m, version)
	return m
}

// Lock the organization before the workspace. Every role change uses this
// same order, including removal of the last active administrator.
func (q *request) enter() string {
	bound := q.op != "switchWorkspace" && q.op != "readWorkspace"
	if bound {
		require(q.selectedWS != "" && q.ws == q.selectedWS, 403)
	}
	check(q.row("SELECT organization_id FROM public.auth_workspaces() WHERE workspace_id=$1", q.ws).Scan(&q.org))
	if bound {
		require(q.org == q.selectedOrg, 403)
	}

	_, role := q.orgAccess()
	require(role != "", 404)
	var state string
	lock := " FOR SHARE"
	if (q.r.Method != "GET" && !membershipLookup(q.op)) || runOperation(q.op) {
		lock = " FOR UPDATE"
	}
	err := q.row("SELECT state FROM workspaces WHERE id=$1"+lock, q.ws).Scan(&state)
	check(err)
	admin := role == "organization_admin" && (q.op == "readWorkspace" || q.op == "updateWorkspace")
	require(state == "active" || admin, 404)
	q.roles = []string{}
	member := q.membership()
	require(member || admin, 404)
	// A removed assignment may later be reactivated with the same ID. Never
	// let its previous session write under the new grant.
	if bound && member {
		var current bool
		check(q.row(`SELECT c.created_at>=w.updated_at AND c.expires_at>clock_timestamp()
 FROM credentials c JOIN workspace_members w ON w.workspace_id=c.workspace_id AND w.organization_id=c.organization_id
 WHERE c.id=$1 AND w.id=$2`, q.session, q.member).Scan(&current))
		require(current, 404)
	}
	return role
}

func project(q *request) {
	q.authenticate()
	switch q.op {
	case "listWorkspaces":
		q.org = q.r.PathValue("organizationId")
		om, role := q.orgAccess()
		require(om != "", 404)
		var items []object
		for _, q.ws = range q.candidates("workspace", q.cursor()) {
			q.scope(q.user)
			var state string
			err := q.row("SELECT state FROM workspaces WHERE id=$1 FOR SHARE", q.ws).Scan(&state)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			check(err)
			if role != "organization_admin" && (state != "active" || !q.membership()) {
				continue
			}
			m := q.readProject()
			for _, k := range []string{"roles", "missing", "publicReporting", "defaultProductId", "autoTriage", "confirmationPolicy", "templateId", "defaults"} {
				delete(m, k)
			}
			items = append(items, m)
			if len(items) > q.limit {
				break
			}
		}
		q.etag = ""
		q.page(items, "workspaceId")
	case "createWorkspace":
		om := q.orgAdmin()
		fields(q.input, "name slug", "publicReporting defaultProductId autoTriage confirmationPolicy templateId")
		slug := q.input["slug"].(string)
		require(slugPattern.MatchString(slug), 400)
		if templateID, ok := q.input["templateId"].(string); ok {
			require(uuid7.MatchString(templateID), 400)
			var found bool
			check(q.row("SELECT true FROM templates WHERE organization_id=$1 AND id=$2", q.org, templateID).Scan(&found))
		}
		if q.onceGlobal(q.org) {
			return
		}
		q.ws = id()
		q.scope(q.user)
		public, _ := q.input["publicReporting"].(bool)
		q.exec("INSERT INTO workspaces(id,organization_id,name,slug,key_prefix,next_number,public_reporting,state,template_id) VALUES($1,$2,$3,$4,$5,1,$6,'active',$7)", q.ws, q.org, q.input["name"], slug, strings.ToUpper(slug), public, q.input["templateId"])
		check(intake.InitWorkspace(q.ctx, q.tx, q.org, q.ws))
		q.updatePolicy()
		q.addMember(om, "workspace_admin")
		q.roles = []string{"workspace_admin"}

		q.output = q.readProject()
		q.saveGlobal(q.org, q.ws)
	default:
		role := q.enter()
		q.output = q.readProject()
		if q.op == "readWorkspace" {
			return
		}
		require(role == "organization_admin", 403)
		fields(q.input, "name state", "publicReporting defaultProductId autoTriage confirmationPolicy")
		choices([]string{q.input["state"].(string)}, "active disabled")
		if q.replay(q.ws) {
			return
		}
		q.precondition()
		q.exec("UPDATE workspaces SET name=$2,state=$3,public_reporting=coalesce($4,public_reporting) WHERE id=$1", q.ws, q.input["name"], q.input["state"], q.input["publicReporting"])
		q.updatePolicy()
		q.output = q.readProject()
		q.finish(false)
	}
}

func (q *request) updatePolicy() {
	m := q.input
	if m["defaultProductId"] == nil && m["autoTriage"] == nil && m["confirmationPolicy"] == nil {
		return
	}
	if product, ok := m["defaultProductId"].(string); ok {
		require(uuid7.MatchString(product), 400)
	}
	q.exec("UPDATE workspaces SET default_product_id=coalesce($2,default_product_id),auto_triage=coalesce($3,auto_triage),confirmation_policy=coalesce($4,confirmation_policy) WHERE id=$1", q.ws, m["defaultProductId"], m["autoTriage"], m["confirmationPolicy"])
}

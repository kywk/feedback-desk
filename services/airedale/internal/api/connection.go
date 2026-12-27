package api

import (
	"strings"

	"airedale/internal/connection"
	"airedale/internal/secrets"
)

func registerConnections(add routes) {
	add("GET /api/v1/organizations/{organizationId}/connections", "listConnections", connections)
	add("POST /api/v1/organizations/{organizationId}/connections", "createConnection", connections)
	add("GET /api/v1/organizations/{organizationId}/connections/{connectionId}", "readConnection", connections)
	add("PUT /api/v1/organizations/{organizationId}/connections/{connectionId}", "updateConnection", connections)
	add("POST /api/v1/organizations/{organizationId}/connections/{connectionId}/probe", "probeConnection", connections)
	add("GET /api/v1/workspaces/{workspaceId}/connection-grants", "listConnectionGrants", connectionGrants)
	add("POST /api/v1/workspaces/{workspaceId}/connection-grants", "grantConnection", connectionGrants)
	add("GET /api/v1/workspaces/{workspaceId}/connection-grants/{grantId}", "readConnectionGrant", connectionGrants)
	add("DELETE /api/v1/workspaces/{workspaceId}/connection-grants/{grantId}", "revokeConnectionGrant", connectionGrants)
}

func connectionID(v any) string {
	s, ok := v.(string)
	require(ok && uuid7.MatchString(s), 400)
	return strings.ToLower(s)
}

const connectionView = `SELECT jsonb_strip_nulls(jsonb_build_object(
 'connectionId',c.id,'name',c.name,'kind',c.kind,'endpoint',c.endpoint,'secretRef',c.secret_id,
 'privateWorkspaceId',c.private_workspace_id,'authScheme',c.auth_scheme,'enabled',c.enabled,
 'instanceKey',c.instance_key,'version',c.row_version,'health',c.health,'checkedAt',c.checked_at,
 'lastSuccessAt',c.last_success_at,'failureReason',c.failure_reason,
 'checks',CASE WHEN c.kind IN ('llm','mcp','bridge','corgi','a2a') THEN c.checks END))
 FROM connections c WHERE c.organization_id=$1`

func (q *request) connectionByID(cid string) object {
	return q.one(connectionView+" AND c.id=$2 FOR SHARE", q.org, cid)
}

func connections(q *request) {
	q.authenticate()
	q.orgAdmin()
	switch q.op {
	case "listConnections":
		q.page(collect[object](q, connectionView+" AND c.id::text>$2 ORDER BY c.id LIMIT $3", q.org, q.cursor(), q.limit+1), "connectionId")
	case "createConnection":
		q.writeConnection("", nil)
	default:
		cid := connectionID(q.r.PathValue("connectionId"))
		c := q.connectionByID(cid)
		q.tag(q.session, c)
		switch q.op {
		case "readConnection":
			q.output = c
		case "updateConnection":
			q.writeConnection(cid, c)
		case "probeConnection":
			q.probeConnection(cid, c)
		}
	}
}

func (q *request) checkPrivateWorkspace(ws string) {
	q.ws = ws
	q.scope(q.user)
	var active bool
	check(q.row("SELECT state='active' FROM workspaces WHERE organization_id=$1 AND id=$2 FOR SHARE", q.org, ws).Scan(&active))
	require(active, 404)
	q.ws = ""
	q.scope(q.user)
}

func (q *request) connectionSecret(ref string) string {
	version, err := secrets.ReferenceVersion(q.ctx, q.tx, q.org, ref)
	require(err == nil && version != "", 403)
	return version
}

func (q *request) currentConnectionVersion(cid, ref string) string {
	version := q.connectionSecret(ref)
	var bound string
	check(q.row("SELECT secret_version FROM connections WHERE organization_id=$1 AND id=$2", q.org, cid).Scan(&bound))
	require(version == bound, 412)
	return version
}

func (q *request) writeConnection(cid string, old object) {
	m := q.input
	var kind, private string
	target := cid
	if old == nil {
		fields(m, "name kind endpoint secretRef", "privateWorkspaceId authScheme")
		kind = m["kind"].(string)
		choices([]string{kind}, "jira gitlab git llm mcp bridge corgi a2a whippet")
		if m["privateWorkspaceId"] != nil {
			private = connectionID(m["privateWorkspaceId"])
			q.checkPrivateWorkspace(private)
		}
		target = q.org
	} else {
		fields(m, "name endpoint secretRef enabled", "authScheme")
		kind = old["kind"].(string)
	}
	scheme, _ := m["authScheme"].(string)
	if kind == "a2a" {
		if m["authScheme"] == nil && old != nil {
			scheme = old["authScheme"].(string)
		}
		choices([]string{scheme}, "bearer api_key")
	} else {
		require(m["authScheme"] == nil, 400)
	}
	endpoint := m["endpoint"].(string)
	require(connection.Approved(q.org, kind, endpoint), 403)
	ref := connectionID(m["secretRef"])
	version := q.connectionSecret(ref)
	if q.onceGlobal(target) {
		return
	}
	if old == nil {
		cid = id()
		q.exec(`INSERT INTO connections(organization_id,id,name,kind,endpoint,auth_scheme,secret_id,secret_version,private_workspace_id,instance_key,checks)
 VALUES($1,$2,$3,$4,$5,nullif($6,''),$7,$8,nullif($9,'')::uuid,$10,$11)`, q.org, cid, m["name"], kind, endpoint, scheme, ref, version, private, id(), connection.UnknownChecks())
	} else {
		q.precondition()
		// A new instance must never revive old grants, even on a round trip A → B → A.
		instance := old["instanceKey"].(string)
		if endpoint != old["endpoint"] || m["enabled"] == false {
			instance = id()
		}
		q.exec(`UPDATE connections SET name=$3,endpoint=$4,auth_scheme=nullif($5,''),secret_id=$6,secret_version=$7,
 enabled=$8,instance_key=$9,health='unknown',checks=$10,checked_at=NULL,failure_reason=NULL,
 last_success_at=CASE WHEN instance_key=$9 THEN last_success_at END WHERE organization_id=$1 AND id=$2`,
			q.org, cid, m["name"], endpoint, scheme, ref, version, m["enabled"], instance, connection.UnknownChecks())
	}
	q.output = q.connectionByID(cid)
	q.saveGlobal(target, cid)
}

func (q *request) probeConnection(cid string, c object) {
	kind, endpoint := c["kind"].(string), c["endpoint"].(string)
	require(c["enabled"] == true && connection.Approved(q.org, kind, endpoint), 403)
	ref := c["secretRef"].(string)
	version := q.currentConnectionVersion(cid, ref)
	if q.onceGlobal(cid) {
		return
	}
	q.precondition()
	require(q.vault != nil, 503)
	scheme, _ := c["authScheme"].(string)
	var result connection.Result
	err := q.vault.WithVersion(q.ctx, q.tx, q.org, ref, version, func(secret []byte) error {
		result = connection.Probe(q.ctx, q.org, kind, endpoint, scheme, secret)
		return nil
	})
	require(err == nil && result.Health != "", 503)
	q.exec(`UPDATE connections SET health=$3,checks=$4,failure_reason=nullif($5,''),checked_at=now(),
 last_success_at=CASE WHEN $3='healthy' THEN now() ELSE last_success_at END
 WHERE organization_id=$1 AND id=$2`, q.org, cid, result.Health, result.Checks, result.Reason)
	q.output = q.connectionByID(cid)
	q.saveGlobal(cid, cid)
}

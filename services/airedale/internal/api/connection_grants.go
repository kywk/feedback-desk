package api

import "airedale/internal/connection"

// Retain historical grants for inspection and revocation. Service discovery
// metadata belongs only to a live, approved AI grant.
const grantView = `SELECT jsonb_strip_nulls(jsonb_build_object(
 'grantId',g.id,'workspaceId',g.workspace_id,'connectionId',g.connection_id,
 'resourceRef',g.resource_ref,'actions',g.actions,'mode',g.mode,'revokedAt',g.revoked_at,
 'serviceKind',c.kind,'serviceName',c.name,'endpoint',c.endpoint))
 FROM connection_grants g LEFT JOIN connections c ON c.organization_id=g.organization_id
 AND c.id=g.connection_id AND c.enabled AND g.revoked_at IS NULL AND g.instance_key=c.instance_key
 AND (c.private_workspace_id IS NULL OR c.private_workspace_id=g.workspace_id)
 AND c.kind IN ('llm','mcp','bridge','corgi','a2a') AND g.actions && ARRAY['discover','invoke']
 AND EXISTS (SELECT FROM vault_secrets s WHERE s.organization_id=c.organization_id AND s.id=c.secret_id AND s.key_version=c.secret_version)
 WHERE g.organization_id=$1 AND g.workspace_id=$2`

func (q *request) grantMetadata(g object) {
	if endpoint, ok := g["endpoint"].(string); ok {
		delete(g, "endpoint")
		if !connection.Approved(q.org, g["serviceKind"].(string), endpoint) {
			delete(g, "serviceKind")
			delete(g, "serviceName")
		}
	}
}

func (q *request) grantByID(gid string) object {
	g := q.one(grantView+" AND g.id=$3 FOR SHARE OF g", q.org, q.ws, gid)
	q.grantMetadata(g)
	return g
}

func connectionGrants(q *request) {
	q.authenticate()
	orgAdmin := q.enter() == "organization_admin"
	require(orgAdmin || (q.r.Method == "GET" && q.admin()), 403)
	q.actor = q.member
	switch q.op {
	case "listConnectionGrants":
		items := collect[object](q, grantView+" AND g.id::text>$3 ORDER BY g.id LIMIT $4", q.org, q.ws, q.cursor(), q.limit+1)
		for _, g := range items {
			q.grantMetadata(g)
		}
		q.page(items, "grantId")
	case "grantConnection":
		q.grantConnection()
	default:
		gid := connectionID(q.r.PathValue("grantId"))
		g := q.grantByID(gid)
		q.tag(q.session, g)
		if q.op == "readConnectionGrant" {
			q.output = g
			return
		}
		if q.replay(gid) {
			return
		}
		q.precondition()
		require(g["revokedAt"] == nil, 409)
		q.exec("UPDATE connection_grants SET revoked_at=clock_timestamp() WHERE organization_id=$1 AND workspace_id=$2 AND id=$3", q.org, q.ws, gid)
		q.record(gid)
		q.finish(false)
	}
}

func (q *request) grantConnection() {
	m := q.input
	fields(m, "connectionId resourceRef actions", "mode")
	cid := connectionID(m["connectionId"])
	actions := m["actions"].([]string)
	choices(actions, "read webhook sync comment update push merge_request invoke discover cancel create_subproject")
	mode, ok := m["mode"].(string)
	if !ok {
		mode = "hybrid"
	}
	choices([]string{mode}, "api webhook hybrid")
	c := q.connectionByID(cid)
	require(c["privateWorkspaceId"] == nil || c["privateWorkspaceId"] == q.ws, 404)
	require(c["enabled"] == true && connection.Approved(q.org, c["kind"].(string), c["endpoint"].(string)), 403)
	q.currentConnectionVersion(cid, c["secretRef"].(string))
	if q.replay(q.ws) {
		_, err := connection.Resolve(q.ctx, q.tx, q.org, q.ws, connectionID(q.output["grantId"]))
		require(err == nil, 403)
		q.output = q.grantByID(q.output["grantId"].(string))
		return
	}
	gid := id()
	q.exec(`INSERT INTO connection_grants(organization_id,workspace_id,id,connection_id,instance_key,resource_ref,actions,mode)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, q.org, q.ws, gid, cid, c["instanceKey"], m["resourceRef"], actions, mode)
	q.output = q.grantByID(gid)
	q.finish(false)
}

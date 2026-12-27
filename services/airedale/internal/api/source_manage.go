package api

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

func registerSources(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/sources", "listSources", manageSources)
	add("POST /api/v1/workspaces/{workspaceId}/sources", "createSource", manageSources)
	add("GET /api/v1/workspaces/{workspaceId}/sources/{connectionId}", "readSource", manageSources)
	add("PUT /api/v1/workspaces/{workspaceId}/sources/{connectionId}", "updateSource", manageSources)
	add("DELETE /api/v1/workspaces/{workspaceId}/sources/{connectionId}", "deleteSource", manageSources)
	add("POST /api/v1/workspaces/{workspaceId}/sources/{connectionId}/imports", "importSource", manageSources)
	add("GET /api/v1/workspaces/{workspaceId}/workbench/sources", "listVisibleSources", manageSources)
}

type managedSource struct {
	source.Binding
	enabled, deleted              bool
	health                        string
	last                          *time.Time
	syncedConnection, syncedGrant int64
}

const sourceRows = `SELECT b.id,b.kind,coalesce(b.grant_id::text,''),coalesce(b.connection_id::text,''),
 coalesce(b.project_ref,''),b.config,b.row_version,b.enabled,b.deleted_at IS NOT NULL,
 coalesce(s.health,'unknown'),s.last_poll,coalesce(s.connection_version,0),coalesce(s.grant_version,0)
 FROM source_bindings b
 LEFT JOIN source_sync s ON (s.organization_id,s.workspace_id,s.binding_id)=(b.organization_id,b.workspace_id,b.id)
 AND s.binding_version=b.row_version
 WHERE b.organization_id=$1 AND b.workspace_id=$2 AND (b.kind<>'native' OR b.enabled)`

func scanManaged(row pgx.Row) (managedSource, error) {
	var b managedSource
	err := row.Scan(&b.ID, &b.Kind, &b.GrantID, &b.ConnectionID, &b.ProjectRef, &b.Config, &b.Version, &b.enabled, &b.deleted, &b.health, &b.last, &b.syncedConnection, &b.syncedGrant)
	return b, err
}

func (q *request) managedSource(id string) managedSource {
	lock := " FOR SHARE OF b"
	if q.r.Method != "GET" {
		lock = " FOR UPDATE OF b"
	}
	b, err := scanManaged(q.row(sourceRows+" AND b.id=$3"+lock, q.org, q.ws, id))
	check(err)
	return b
}

func (b managedSource) config() object {
	var m object
	check(json.Unmarshal(b.Config, &m))
	return m
}

func (q *request) sourceView(b managedSource, summary bool) object {
	m := object{"connectionId": b.ID, "kind": b.Kind, "health": b.health}
	if b.last != nil {
		m["lastSyncAt"] = b.last
	}
	if b.Kind == "native" {
		m["kind"], m["health"] = "builtin", "ready"
		if summary {
			m["name"] = "內建來源"
		} else {
			m["mode"], m["enabled"] = "builtin", true
		}
		return m
	}
	if !b.enabled {
		if summary {
			return nil
		}
		m["health"] = "disabled"
	} else {
		live, err := source.Authorize(q.ctx, q.tx, q.org, q.ws, b.Binding)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				check(err)
			}
			if summary {
				return nil
			}
			m["health"] = "unavailable"
		} else {
			if b.syncedConnection != live.Grant.Version || b.syncedGrant != live.Grant.GrantVersion {
				m["health"] = "unknown"
			}
			if summary {
				if q.withExternalConfig(live, func(c tracker.Config) error { return tracker.Check(q.ctx, c, "") }) != nil {
					return nil
				}
				m["name"] = b.ProjectRef
				return m
			}
		}
	}
	m["grantId"], m["connectionRef"], m["projectRef"], m["enabled"] = b.GrantID, b.ConnectionID, b.ProjectRef, b.enabled
	cfg := b.config()
	for _, key := range []string{"mode", "trigger", "permissions", "filters", "native", "intervalSeconds"} {
		if v, ok := cfg[key]; ok {
			m[key] = v
		}
	}
	if cfg["mode"] != "api" {
		native, ok := cfg["native"].(object)
		require(ok, 503)
		ingress, _ := native["ingress"].(string)
		m["webhookUrl"] = sourceWebhook(b.Kind, b.ID, ingress)
	}
	return m
}

// Filter before pagination. A hidden binding must not become a cursor or
// displace a visible source on the page.
func (q *request) listSources(summary bool) {
	cursor := q.cursor()
	var items []object
	for len(items) <= q.limit {
		rows, err := q.tx.Query(q.ctx, sourceRows+" AND b.deleted_at IS NULL AND b.id::text>$3 ORDER BY b.id LIMIT $4 FOR SHARE OF b", q.org, q.ws, cursor, q.limit+1)
		check(err)
		batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (managedSource, error) { return scanManaged(row) })
		check(err)
		for _, b := range batch {
			cursor = b.ID
			if item := q.sourceView(b, summary); item != nil {
				items = append(items, item)
			}
			if len(items) > q.limit {
				break
			}
		}
		if len(batch) <= q.limit {
			break
		}
	}
	q.page(items, "connectionId")
}

func manageSources(q *request) {
	q.authenticate()
	q.enter()
	q.actor = q.member
	if q.op == "listVisibleSources" {
		q.listSources(true)
		return
	}
	require(q.admin(), 403)
	switch q.op {
	case "listSources":
		q.listSources(false)
		return
	case "createSource":
		q.createSource()
		return
	}
	b := q.managedSource(q.r.PathValue("connectionId"))
	require(!b.deleted || q.op == "deleteSource", 404)
	if q.op == "readSource" {
		q.output = q.sourceView(b, false)
		q.tag(q.session, b.Version, q.output)
		return
	}
	require(b.Kind != "native", 403)
	if q.op == "importSource" {
		q.requireImport(b, 403)
	}
	if q.replay(b.ID) {
		switch q.op {
		case "updateSource":
			q.sourceReplay(b)
		case "importSource":
			q.checkSourceImport(b)
		}
		return
	}
	require(!b.deleted, 404)
	q.tag(q.session, b.Version, q.sourceView(b, false))
	q.precondition()
	switch q.op {
	case "deleteSource":
		q.exec("UPDATE source_bindings SET enabled=false,deleted_at=clock_timestamp() WHERE organization_id=$1 AND workspace_id=$2 AND id=$3", q.org, q.ws, b.ID)
		q.record(b.ID)
	case "importSource":
		q.importSource(b)
	case "updateSource":
		b.Config, b.enabled = sourceConfig(q.input, b.config())
		q.authorizeSource(b)
		q.exec("UPDATE source_bindings SET config=$4,enabled=$5 WHERE organization_id=$1 AND workspace_id=$2 AND id=$3", q.org, q.ws, b.ID, b.Config, b.enabled)
		q.output = q.sourceView(q.managedSource(b.ID), false)
	}
	q.finish(false)
}

func (q *request) authorizeSource(b managedSource) {
	_, err := source.Authorize(q.ctx, q.tx, q.org, q.ws, b.Binding)
	require(!errors.Is(err, pgx.ErrNoRows), 403)
	check(err)
}

func (q *request) sourceReplay(b managedSource) {
	require(!b.deleted, 404)
	q.authorizeSource(b)
	q.output = q.sourceView(b, false)
}

func (q *request) createSource() {
	var b managedSource
	b.Config, b.enabled = sourceConfig(q.input, nil)
	b.ConnectionID = connectionID(q.input["connectionRef"])
	project, ok := q.input["projectRef"].(string)
	require(ok, 400)
	b.ProjectRef = project
	err := q.row(`SELECT g.id,c.kind FROM connection_grants g JOIN connections c
 ON (c.organization_id,c.id,c.instance_key)=(g.organization_id,g.connection_id,g.instance_key)
 WHERE g.organization_id=$1 AND g.workspace_id=$2 AND g.connection_id=$3 AND g.resource_ref=$4
 AND g.revoked_at IS NULL FOR SHARE OF g,c`, q.org, q.ws, b.ConnectionID, project).Scan(&b.GrantID, &b.Kind)
	require(!errors.Is(err, pgx.ErrNoRows), 403)
	check(err)
	q.authorizeSource(b)
	if q.replay(q.ws) {
		q.sourceReplay(q.managedSource(connectionID(q.output["connectionId"])))
		return
	}
	b.ID = id()
	q.exec(`INSERT INTO source_bindings(organization_id,workspace_id,id,kind,grant_id,connection_id,project_ref,config,enabled)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, q.org, q.ws, b.ID, b.Kind, b.GrantID, b.ConnectionID, b.ProjectRef, b.Config, b.enabled)
	q.output = q.sourceView(q.managedSource(b.ID), false)
	q.finish(false)
}

func (q *request) requireImport(b managedSource, status int) {
	live, err := source.Resolve(q.ctx, q.tx, q.org, q.ws, b.ID)
	require(!errors.Is(err, pgx.ErrNoRows), status)
	check(err)
	require(b.config()["mode"] != "webhook" && slices.Contains(live.Grant.Actions, "sync"), status)
}

func (q *request) importSource(b managedSource) {
	fields(q.input, "from until", "")
	from, err := time.Parse(time.RFC3339Nano, q.input["from"].(string))
	require(err == nil, 400)
	until, err := time.Parse(time.RFC3339Nano, q.input["until"].(string))
	require(err == nil, 400)
	require(from.Before(until), 422)
	importID := id()
	q.exec(`INSERT INTO source_imports(organization_id,workspace_id,id,binding_id,binding_version,from_at,until_at)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, q.org, q.ws, importID, b.ID, b.Version, from, until)
	q.record(importID)
}

func (q *request) sourceReceipt(action, target string) {
	require(q.kind == "session" && q.admin() && uuid7.MatchString(target), 404)
	b := q.managedSource(target)
	require(b.Kind != "native", 404)
	switch action {
	case "deleteSource":
		require(b.deleted && q.output["resourceId"] == target, 404)
	case "importSource":
		q.requireImport(b, 404)
		q.checkSourceImport(b)
	default:
		require(false, 404)
	}
}

func (q *request) checkSourceImport(b managedSource) {
	var ok bool
	check(q.row(`SELECT true FROM source_imports WHERE organization_id=$1 AND workspace_id=$2
 AND id=$3 AND binding_id=$4 AND binding_version=$5`, q.org, q.ws, q.output["resourceId"], b.ID, b.Version).Scan(&ok))
}

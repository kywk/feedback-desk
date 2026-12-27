package api

import (
	"errors"
	"slices"

	agentprovider "airedale/internal/provider"
	"airedale/internal/repository"
	"github.com/jackc/pgx/v5"
)

func registerRepositories(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/repositories", "listRepositories", repositories)
	add("POST /api/v1/workspaces/{workspaceId}/repositories", "createRepository", repositories)
	add("GET /api/v1/workspaces/{workspaceId}/repositories/{repositoryId}", "readRepository", repositories)
	add("PUT /api/v1/workspaces/{workspaceId}/repositories/{repositoryId}", "replaceRepository", repositories)
}

const repositoryView = `SELECT jsonb_build_object('repositoryId',id,'ruleVersion',row_version,'config',config)
 FROM repositories WHERE organization_id=$1 AND workspace_id=$2`

func repositories(q *request) {
	q.authenticate()
	q.enter()
	require(q.admin(), 403)
	q.actor = q.member
	require(len(q.query) == 0, 400)
	if q.op == "listRepositories" {
		q.array = collect[object](q, repositoryView+" ORDER BY id", q.org, q.ws)
		if q.array == nil {
			q.array = []object{}
		}
		q.tag(q.ws, q.array)
		return
	}
	create := q.op == "createRepository"
	var old repository.Config
	target := q.ws
	var rid string
	if create {
		rid = id()
		q.status = 201
	} else {
		rid = registryID(q.r.PathValue("repositoryId"))
		target = rid
		q.output = q.one(repositoryView+" AND id=$3 FOR SHARE", q.org, q.ws, rid)
		q.tag(q.ws, q.output)
		if q.op == "readRepository" {
			return
		}
		oldConfig, _ := q.output["config"].(object)
		var ok bool
		old, ok = repository.Decode(oldConfig)
		require(ok, 503)
	}
	c, ok := repository.Decode(q.input)
	require(ok, 422)
	if create || !c.Disables(old) {
		_, err := repository.LockSource(q.ctx, q.tx, q.org, q.ws, c, "")
		require(!errors.Is(err, repository.ErrDenied) && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, agentprovider.ErrDenied), 403)
		check(err)
	}
	q.repositoryReferences(rid, c)
	if q.replay(target) {
		q.tag(q.ws, q.output)
		return
	}
	args := []any{q.org, q.ws, rid, c.Mode, c.GrantID, c.InstanceID, c}
	if create {
		q.exec(`INSERT INTO repositories(organization_id,workspace_id,id,mode,grant_id,instance_id,config)
 VALUES($1,$2,$3,$4,nullif($5,'')::uuid,nullif($6,'')::uuid,$7)`, args...)
	} else {
		q.precondition()
		q.exec(`UPDATE repositories SET mode=$4,grant_id=nullif($5,'')::uuid,instance_id=nullif($6,'')::uuid,config=$7
 WHERE organization_id=$1 AND workspace_id=$2 AND id=$3`, args...)
	}
	q.output = q.one(repositoryView+" AND id=$3", q.org, q.ws, rid)
	q.finish(false)
	q.tag(q.ws, q.output)
}

func (q *request) repositoryReferences(rid string, c repository.Config) {
	require(!slices.Contains(c.Dependencies, rid), 422)
	var n int
	if len(c.Dependencies) > 0 {
		check(q.row(`SELECT count(*) FROM repositories WHERE organization_id=$1 AND workspace_id=$2 AND id=ANY($3::uuid[])`, q.org, q.ws, c.Dependencies).Scan(&n))
		require(n == len(c.Dependencies), 422)
	}
	var sources []string
	for _, r := range c.Rules {
		sources = append(sources, r.Sources...)
	}
	if len(sources) > 0 {
		slices.Sort(sources)
		sources = slices.Compact(sources)
		check(q.row(`SELECT count(*) FROM source_bindings WHERE organization_id=$1 AND workspace_id=$2 AND id=ANY($3::uuid[])`, q.org, q.ws, sources).Scan(&n))
		require(n == len(sources), 422)
	}
}

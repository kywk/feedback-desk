package repository

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"collie/internal/analysis"
	"collie/internal/queue"
	"collie/internal/ticket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Register(mux *http.ServeMux, pool *pgxpool.Pool, cfg ticket.Config) {
	const root = "/api/v1/workspaces/{workspaceId}/repositories"
	h := ticket.RepositoryHandler(pool, cfg, handle)
	mux.HandleFunc("GET "+root, h)
	mux.HandleFunc("POST "+root, h)
	mux.HandleFunc("GET "+root+"/{repositoryId}", h)
	mux.HandleFunc("PUT "+root+"/{repositoryId}", h)
}

func id() string                       { return uuid.Must(uuid.NewV7()).String() }
func digest(v any) string              { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func tag(v analysis.Repository) string { return fmt.Sprintf("%q", digest(v)) }

func load(ctx context.Context, tx pgx.Tx, key string) ([]analysis.Repository, error) {
	rows, err := tx.Query(ctx, `select r.id::text,v.version,r.name,r.mode,r.locator,r.base_branch,r.purpose,r.stack,
 coalesce(r.grant_id::text,''),coalesce(r.instance_id::text,''),
 array(select dependency_id::text from repository_links where repo_id=r.id order by id),
 coalesce((select jsonb_agg(jsonb_build_object('action',action,'effect',effect,'pathPattern',path_pattern,
 'riskFloor',risk_floor,'sources',match_rules->'sources','modules',match_rules->'modules','keywords',match_rules->'keywords') order by id)
 from repository_rules where repo_id=r.id and version=v.version),'[]')
 from repositories r cross join lateral (select coalesce(max(version),0) as version from repository_rules where repo_id=r.id) v
 where ($1::text='' or r.id::text=$1) order by r.id for share of r`, key)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (analysis.Repository, error) {
		var r analysis.Repository
		c := &r.Config
		err := row.Scan(&r.RepositoryID, &r.RuleVersion, &c.Name, &c.Mode, &c.Locator, &c.BaseBranch, &c.Purpose, &c.Stack, &c.GrantID, &c.InstanceID, &c.Dependencies, &c.Rules)
		return r, err
	})
}

func handle(req *http.Request, a ticket.AnalysisAccess) (any, string, error) {
	ctx := req.Context()
	key := strings.ToLower(req.PathValue("repositoryId"))
	var v analysis.Repository
	if req.Method != "POST" {
		list, err := load(ctx, a.Tx, key)
		if err != nil || key == "" {
			return list, "", err
		}
		if len(list) == 0 {
			return nil, "", pgx.ErrNoRows
		}
		v = list[0]
		if req.Method != "PUT" {
			return v, tag(v), nil
		}
		if req.Header.Get("If-Match") != tag(v) {
			return nil, "", ticket.AnalysisError(412)
		}
	}
	input, err := decode(req)
	if err != nil {
		return nil, "", err
	}
	action, opKey, expected := "replaceRepository", id(), req.Header.Get("If-Match")
	if req.Method == "POST" {
		action = "createRepository"
		expected = ""
		opKey = digest([]string{action, a.Workspace, req.Header.Get("Idempotency-Key")})
		var sum string
		err = a.Tx.QueryRow(ctx, `select request_digest,result from operation_receipts where actor_ref=$1 and operation_key=$2 and action=$3`, a.User, opKey, action).Scan(&sum, &v)
		if err == nil {
			if sum != digest(input) {
				return nil, "", ticket.AnalysisError(409)
			}
			return v, tag(v), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, "", err
		}
		v.RepositoryID = id()
	}
	// A revoked grant or missing checkout must not prevent disabling an
	// existing binding. Never allow changing the binding through this exception.
	disable := v.RuleVersion > 0 && input.Mode == v.Config.Mode && input.Locator == v.Config.Locator &&
		input.GrantID == v.Config.GrantID && input.InstanceID == v.Config.InstanceID &&
		!slices.ContainsFunc(input.Rules, func(r analysis.Rule) bool { return r.Effect == "allow" })
	if !disable {
		if _, err = live(ctx, a.Tx, input); err != nil {
			return nil, "", err
		}
	}
	v.Config = input
	v.RuleVersion++
	if err = save(ctx, a, v); err != nil {
		return nil, "", err
	}
	op := id()
	_, err = a.Tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),'recorded',$10)`, op, a.Org, a.Workspace, a.User, opKey, action, v.RepositoryID, digest(input), expected, v)
	if err != nil {
		return nil, "", err
	}
	_, err = a.Tx.Exec(ctx, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,$4,$5,$6,$7,'success')`, id(), a.Org, a.Workspace, a.User, action, v.RepositoryID, op)
	return v, tag(v), err
}

func save(ctx context.Context, a ticket.AnalysisAccess, v analysis.Repository) error {
	tx, c, key := a.Tx, v.Config, v.RepositoryID
	for _, rule := range c.Rules {
		var n int
		if err := tx.QueryRow(ctx, "select count(*) from source_bindings where id=any($1::uuid[])", rule.Sources).Scan(&n); err != nil {
			return err
		}
		if n != len(rule.Sources) {
			return invalid
		}
	}
	q := `insert into repositories(id,organization_id,workspace_id,name,mode,locator,base_branch,purpose,stack,grant_id,instance_id)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,'')::uuid,nullif($11,'')::uuid)`
	if v.RuleVersion > 1 {
		q = `update repositories set name=$4,mode=$5,locator=$6,base_branch=$7,purpose=$8,stack=$9,grant_id=nullif($10,'')::uuid,instance_id=nullif($11,'')::uuid
 where id=$1 and organization_id=$2 and workspace_id=$3`
	}
	if _, err := tx.Exec(ctx, q, key, a.Org, a.Workspace, c.Name, c.Mode, c.Locator, c.BaseBranch, c.Purpose, c.Stack, c.GrantID, c.InstanceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "delete from repository_links where repo_id=$1", key); err != nil {
		return err
	}
	for _, dep := range c.Dependencies {
		res, err := tx.Exec(ctx, `insert into repository_links(id,organization_id,workspace_id,repo_id,dependency_id)
 select $1,organization_id,workspace_id,$2,id from repositories where id=$3 and id<>$2`, id(), key, dep)
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return invalid
		}
	}
	for _, r := range c.Rules {
		_, err := tx.Exec(ctx, `insert into repository_rules(id,organization_id,workspace_id,repo_id,version,action,path_pattern,effect,risk_floor,match_rules)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id(), a.Org, a.Workspace, key, v.RuleVersion, r.Action, r.PathPattern, r.Effect, r.RiskFloor, map[string][]string{"sources": r.Sources, "modules": r.Modules, "keywords": r.Keywords})
		if err != nil {
			return err
		}
	}
	// A replacement can invalidate a prior selection, including a dependency.
	if v.RuleVersion == 1 {
		return nil
	}
	rows, err := tx.Query(ctx, `select distinct w.version_id::text from workflow_runs w
 where w.state not in ('cancelled','completed','failed') and (
 exists(select 1 from agent_tasks a join work_items j on j.id=a.work_id where j.run_id=w.id and a.input->'repositories' ? $1)
 or exists(select 1 from repair_plans p join repair_targets x on x.plan_id=p.id where p.run_id=w.id and x.repo_id::text=$1))
 order by 1`, key)
	if err != nil {
		return err
	}
	versions, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, version := range versions {
		if err = queue.StopVersion(ctx, tx, version, "repository_changed"); err != nil {
			return err
		}
	}
	return nil
}

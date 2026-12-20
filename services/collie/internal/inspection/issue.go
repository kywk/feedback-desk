// Package inspection issues short-lived, read-only RD evidence before claim.
package inspection

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"collie/internal/analysisworker"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var denied = errors.New("inspection denied")

type Request struct {
	Ticket, Version, Policy, Repository, BaseCommit string
	RuleVersion                                     int64
	Paths                                           []string
}

func (q Request) valid(s source.Scope) bool {
	for _, v := range []string{s.Org, s.Workspace, s.User, q.Ticket, q.Version, q.Policy, q.Repository} {
		id, e := uuid.Parse(v)
		if e != nil || id.String() != v || id.Version() != 7 || id.Variant() != uuid.RFC4122 {
			return false
		}
	}
	if !oid.MatchString(q.BaseCommit) || q.RuleVersion < 1 || len(q.Paths) == 0 || len(q.Paths) > 64 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range q.Paths {
		if !safe(p) || seen[strings.ToLower(p)] {
			return false
		}
		seen[strings.ToLower(p)] = true
	}
	return true
}

// Pre-claim inspections have no RD lease. Require the current first RD route
// and explicit read capability in both the definition and its instruction.
const routeSQL = `select d.id::text,coalesce((select id::text from agent_instances where definition_id=d.id and a.kind='external' and revoked_at is null and credential_hash is not null order by id limit 1 for share),'') from role_routes rr
 join agent_definitions d on d.id=rr.definition_id and d.role=rr.role
 join instructions i on i.id=d.instruction_id and i.role=d.role
 join ai_providers a on a.id=d.provider_id
 join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 where rr.enabled and rr.role='rd' and rr.priority=(select min(priority) from role_routes where enabled and role='rd')
 and 'read'=any(d.capabilities) and 'read'=any(i.allowed_tools)
 and a.enabled and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and ((a.kind='managed' and c.kind='llm') or (a.kind='corgi' and c.kind='corgi')
 or (a.kind='external' and c.kind in ('mcp','bridge') and (a.endpoint_mode is null or a.endpoint_mode=c.kind)
 and exists(select from agent_instances where definition_id=d.id and revoked_at is null and credential_hash is not null for share)))
 for share of rr,a,g,c`

const currentSQL = `select t.binding_id::text,t.external_id,'i'||v.revision,r.locator,r.base_branch,r.mode,coalesce(r.grant_id::text,r.instance_id::text,''),r.row_version,b.writer_epoch,w.id::text
 from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join workflow_runs w on w.ticket_id=t.id and w.version_id=v.id
 join policies p on p.id=w.policy_id and p.enabled
 join source_bindings b on b.id=t.binding_id and b.kind='builtin'
 join repositories r on r.workspace_id=t.workspace_id and r.organization_id=t.organization_id
 where t.id=$1 and v.id=$2 and p.id=$3 and r.id=$4
 and t.instance_key='builtin' and v.source_revision='v'||v.revision
 and t.control='active' and t.closed_at is null and t.deleted_at is null and t.status not in ('closed','cancelled')
 and w.stopped_at is null and (
 ($6::text='' and exists(select from work_items j where j.run_id=w.id and j.writer_epoch=b.writer_epoch and j.state='pending' and j.attempts=0 and j.dedup_key='ticket:'||v.id||':'||j.stage
 and ((j.stage='analyze' and w.state='pending' and t.phase='intake')
 or (j.stage='analysis' and w.state='running' and t.phase='analysis'))
 for share))
 or (w.id::text=$6 and w.state in ('paused','running') and t.phase in ('repair','review')))
 and p.max_risk>=3 and not exists(select from policies where enabled and id<>p.id) and $5=(select max(version) from repository_rules where repo_id=r.id)
 and not exists(select from repository_rules where repo_id=r.id and version=$5 and action='read'
 and (effect<>'allow' or risk_floor>3))
 for share of t,w,p,b,r`

// Limit pre-claim grants to exact paths and recursive directory prefixes.
// More complex T18 patterns cannot independently authorize an inspection.
const patternsSQL = `select path_pattern from repository_rules x cross join ticket_versions v
 where x.repo_id=$1 and x.version=$2 and v.id=$3 and action='read' and effect='allow'
 and (coalesce(match_rules->>'sources','[]')='[]' or (match_rules->'sources') ? $4)
 and (coalesce(match_rules->>'modules','[]')='[]' or (match_rules->'modules') ?|
 (v.labels || array(select jsonb_array_elements_text(coalesce(v.snapshot->'modules','[]'))) ||
 array_remove(array[v.snapshot->>'module'],null)))
 and (coalesce(match_rules->>'keywords','[]')='[]' or exists(
 select from jsonb_array_elements_text(coalesce(nullif(match_rules->'keywords','null'::jsonb),'[]')) k
 where length(trim(k))>0 and strpos(lower(concat_ws(' ',v.title,v.description,array_to_string(v.labels,' '))),lower(k))>0))`

func permitted(paths, patterns []string) bool {
	for _, p := range paths {
		if !slices.ContainsFunc(patterns, func(pattern string) bool {
			return pattern == p || pattern == "**" || strings.HasSuffix(pattern, "/**") && strings.HasPrefix(p, strings.TrimSuffix(pattern, "**"))
		}) {
			return false
		}
	}
	return len(paths) > 0
}

func (q Request) proof(branch string) (string, string, error) {
	// No patch has been reviewed. Treat permission impact as possible and
	// require manual approval, even under an autonomous policy.
	raw, e := json.Marshal(analysisworker.Proof{
		Version: q.Version, Policy: q.Policy, Repository: q.Repository,
		Branch: branch, BaseCommit: q.BaseCommit, RuleVersion: q.RuleVersion,
		Paths: q.Paths, Risk: "R3", PermissionChange: true, Preauthorized: false,
	})
	return string(raw), fmt.Sprintf("sha256:%x", sha256.Sum256(raw)), e
}

func Issue(ctx context.Context, s source.Scope, q Request) (map[string]string, error) {
	if !q.valid(s) || s.Pool == nil {
		return nil, denied
	}
	id, e := uuid.NewV7()
	if e != nil {
		return nil, e
	}
	var digest string
	e = s.Within(ctx, func(tx pgx.Tx) error {
		var err error
		_, digest, err = inspect(ctx, tx, s, q, "", id.String(), "", "")
		return err
	})
	if e != nil {
		return nil, e
	}

	return map[string]string{id.String(): digest}, nil
}

// Revalidate runs in the caller's scoped transaction. The caller must separately
// validate the complete approval, lease, write permissions and execution state.
func Revalidate(ctx context.Context, tx pgx.Tx, s source.Scope, q Request, run, branch, evidenceID, pin string) (map[string]File, error) {
	if tx == nil || !q.valid(s) || run == "" || branch == "" || pin == "" || uuid.Validate(evidenceID) != nil {
		return nil, denied
	}
	files, _, err := inspect(ctx, tx, s, q, run, evidenceID, pin, branch)
	if err != nil {
		return nil, err
	}
	return files, nil
}

func inspect(ctx context.Context, tx pgx.Tx, s source.Scope, q Request, run, id, expected, branch string) (map[string]File, string, error) {
	m := mirror{Repository: q.Repository, Base: q.BaseCommit}
	var version, epoch int64
	var rev, definition, instance, workflow string
	files := map[string]File{}
	var ok bool
	if err := tx.QueryRow(ctx, `select true from workspaces where id=$1 and organization_id=$2 and current_setting('app.workspace_id')=id::text and state='active' for update`, s.Workspace, s.Org).Scan(&ok); err != nil {
		return nil, "", err
	}
	if err := tx.QueryRow(ctx, `select true from users where id=$1 and current_setting('app.user_id')=id::text and kind='service' and disabled_at is null for share`, s.User).Scan(&ok); err != nil {
		return nil, "", err
	}
	var binding, external string
	if err := tx.QueryRow(ctx, currentSQL, q.Ticket, q.Version, q.Policy, q.Repository, q.RuleVersion, run).Scan(&binding, &external, &rev, &m.Locator, &m.Branch, &m.Mode, &m.Authority, &version, &epoch, &workflow); err != nil {
		return nil, "", err
	}
	b, err := s.Access(ctx, tx, binding, external, "read")
	if err != nil || !b.Staff || b.Kind != "builtin" {
		return nil, "", denied
	}
	if err = tx.QueryRow(ctx, routeSQL).Scan(&definition, &instance); err != nil {
		return nil, "", err
	}
	rows, err := tx.Query(ctx, patternsSQL, q.Repository, q.RuleVersion, q.Version, binding)
	if err != nil {
		return nil, "", err
	}
	patterns, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || !permitted(q.Paths, patterns) {
		return nil, "", denied
	}

	if run != "" && branch != m.Branch {
		return nil, "", denied
	}
	dir, err := m.resolve(ctx, tx, instance)
	if err != nil {
		return nil, "", denied
	}
	raw, pin, err := q.proof(m.Branch)
	if err != nil {
		return nil, "", err
	}

	origin, _ := json.Marshal([]any{s.Org, s.Workspace, q.Ticket, workflow, binding, epoch, m, version, definition, instance, id, pin})
	stamp := fmt.Sprintf("sha256:%x", sha256.Sum256(origin))
	var expires time.Time
	if run != "" {
		if expected != pin {
			return nil, "", denied
		}
		err = tx.QueryRow(ctx, `select least(e.expires_at,o.expires_at) from evidence e join evidence o on o.ticket_id=e.ticket_id and o.revision=e.revision
 where e.id=$1 and e.ticket_id=$2 and e.kind='repository_inspection' and e.source_ref=$3 and e.digest=$4 and e.revision=$5
 and o.kind='repository_origin' and o.source_ref=$6 and o.digest=$7
 and e.visibility='internal' and o.visibility='internal' and e.object_id is null and o.object_id is null
 and least(e.expires_at,o.expires_at)>clock_timestamp() and e.expires_at is not null and o.expires_at is not null`, id, q.Ticket, raw, pin, rev, id, stamp).Scan(&expires)
		if err != nil {
			return nil, "", err
		}
	}
	if snapshot(dir, m.Branch, q.BaseCommit, q.Paths, files) != nil || ctx.Err() != nil {
		return nil, "", denied
	}
	if run != "" {
		if err := tx.QueryRow(ctx, `select clock_timestamp() < $1::timestamptz`, expires).Scan(&ok); err != nil || !ok {
			return nil, "", denied
		}
		return files, pin, nil
	}
	companion, err := uuid.NewV7()
	if err != nil {
		return nil, "", err
	}
	_, err = tx.Exec(ctx, `insert into evidence(id,organization_id,workspace_id,ticket_id,kind,source_ref,revision,digest,visibility,expires_at)
 values($1,$2,$3,$4,'repository_inspection',$5,$6,$7,'internal',clock_timestamp()+interval '30 minutes'),
 ($8,$2,$3,$4,'repository_origin',$9,$6,$10,'internal',clock_timestamp()+interval '30 minutes')`, id, s.Org, s.Workspace, q.Ticket, raw, rev, pin, companion.String(), id, stamp)
	return files, pin, err
}

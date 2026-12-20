package repository

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

type facts struct {
	binding, body, instance, definition string
	modules, suggested, tools           []string
	risk                                int64
}

// Use the same first enabled RD route and instance ordering as analysis.dispatch.
// Never skip an unavailable first choice to obtain broader permissions.
func current(ctx context.Context, tx pgx.Tx, r analysis.Run) (facts, error) {
	var f facts
	j := r.Job
	err := tx.QueryRow(ctx, `select b.id::text,lower(concat_ws(' ',v.title,v.description,array_to_string(v.labels,' '))),
 v.labels || array(select jsonb_array_elements_text(coalesce(v.snapshot->'modules','[]'))) ||
 array_remove(array[v.snapshot->>'module'],null),
 coalesce((select coalesce(a.findings#>'{pm,suggestedRepositories}',a.findings->'suggestedRepositories')
 from analyses a where a.run_id=w.id and a.route='technical_analysis' order by a.created_at desc,a.id desc limit 1),'[]'),p.max_risk
 from workflow_runs w join work_items j on j.run_id=w.id join tickets t on t.id=w.ticket_id join ticket_versions v on v.id=w.version_id and v.revision=t.current_revision
 join policies p on p.id=w.policy_id and p.enabled join source_bindings b on b.id=t.binding_id
 where w.id=$1 and t.id=$2 and v.id=$3 and p.id=$4 and w.state='running' and w.stopped_at is null
 and t.control='active' and t.closed_at is null and t.deleted_at is null and t.status not in ('closed','cancelled')
 and b.enabled_at is not null and not b.filters?'_deleted' and 'read'=any(b.allowed_actions)
 and (b.kind='builtin' or exists(select 1 from connection_grants g join connections c on c.id=g.connection_id
 where g.id=b.grant_id and g.revoked_at is null and b.allowed_actions<@g.actions and c.enabled and c.kind=b.kind
 and c.instance_key=t.instance_key and (c.private_workspace_id is null or c.private_workspace_id=b.workspace_id) for share))
 and 'i'||v.revision=$5 and p.version::text=$6 and v.source_revision=$7 and b.writer_epoch=$8
 and w.organization_id=$9 and w.workspace_id=$10
 and j.id=$11 and j.stage='analysis' and t.phase=j.stage and j.state='leased' and j.writer_epoch=b.writer_epoch
 and j.lease_token=$12 and j.lease_owner=$13 and j.lease_until>clock_timestamp() for share of w,t,p,b,j`,
		r.RunID, j.Ticket, j.Version, r.PolicyID, r.InputRevision, r.PolicyRevision, j.Revision, j.Epoch, r.Scope.OrganizationID, r.Scope.WorkspaceID, j.ID, j.Token, j.Owner).Scan(&f.binding, &f.body, &f.modules, &f.suggested, &f.risk)
	if err != nil {
		return f, err
	}
	return route(ctx, tx, f)
}

func route(ctx context.Context, tx pgx.Tx, f facts) (facts, error) {
	err := tx.QueryRow(ctx, `select d.id::text,coalesce((select id::text from agent_instances where definition_id=d.id and a.kind='external'
 and revoked_at is null and credential_hash is not null order by id limit 1 for share),''),
 array(select unnest(d.capabilities) intersect select unnest(i.allowed_tools))
 from role_routes rr join agent_definitions d on d.id=rr.definition_id and d.role=rr.role
 join instructions i on i.id=d.instruction_id and i.role=d.role join ai_providers a on a.id=d.provider_id
 join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 where (a.kind<>'external' or exists(select 1 from agent_instances where definition_id=d.id and revoked_at is null and credential_hash is not null))
 and rr.enabled and rr.role='rd' and rr.priority=(select min(priority) from role_routes where enabled and role='rd')
 and a.enabled and g.revoked_at is null and 'invoke'=any(g.actions) and c.enabled
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and ((a.kind='external' and c.kind in ('mcp','bridge') and (a.endpoint_mode is null or a.endpoint_mode=c.kind)) or (a.kind='managed' and c.kind='llm') or (a.kind='corgi' and c.kind='corgi'))
 for share of rr,a,g,c`).Scan(&f.definition, &f.instance, &f.tools)
	return f, err
}

func (f facts) matches(r analysis.Rule) bool {
	return (len(r.Sources) == 0 || slices.Contains(r.Sources, f.binding)) &&
		(len(r.Modules) == 0 || slices.ContainsFunc(r.Modules, func(m string) bool { return slices.Contains(f.modules, m) })) &&
		(len(r.Keywords) == 0 || slices.ContainsFunc(r.Keywords, func(k string) bool { return strings.Contains(f.body, strings.ToLower(k)) }))
}

// Permission describes policy scope, never a write approval.
type Permission struct {
	RuleVersion, RiskFloor int64
	BaseBranch             string
	patterns               []string
}

func (f facts) permission(v analysis.Repository, action string) (Permission, bool) {
	p := Permission{RuleVersion: v.RuleVersion, BaseBranch: v.Config.BaseBranch}
	if !slices.Contains(f.tools, action) || v.Config.Mode == "external" && (f.instance == "" || v.Config.InstanceID != f.instance) {
		return p, false
	}
	for _, r := range v.Config.Rules {
		if r.Action != action {
			continue
		}
		// R6 checks all rules of the action, even if a selector doesn't match.
		if r.Effect != "allow" || r.RiskFloor > f.risk {
			return Permission{}, false
		}
		if f.matches(r) {
			p.patterns = append(p.patterns, r.PathPattern)
			p.RiskFloor = max(p.RiskFloor, r.RiskFloor)
		}
	}
	return p, len(p.patterns) > 0
}

// Select returns only candidates readable on the current RD route.
func Select(ctx context.Context, tx pgx.Tx, run analysis.Run) ([]analysis.ID, error) {
	ids, _, err := candidates(ctx, tx, run, "", false)
	return ids, err
}

// AnalysisTools returns the R6 repository projection for the original task
// input. A lost target invalidates the entire request. Tool arguments still
// require Check before use.
func AnalysisTools(ctx context.Context, tx pgx.Tx, run analysis.Run, instance string, targets []analysis.ID) (map[string][]string, error) {
	_, all, err := candidates(ctx, tx, run, instance, true)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, agent.ErrDenied
	}
	out := make(map[string][]string, len(targets))
	for _, key := range targets {
		if len(all[key]) == 0 || out[key] != nil {
			return nil, agent.ErrDenied
		}
		out[key] = all[key]
	}
	return out, nil
}

func candidates(ctx context.Context, tx pgx.Tx, run analysis.Run, instance string, pinned bool) ([]analysis.ID, map[string][]string, error) {
	f, err := current(ctx, tx, run)
	if errors.Is(err, pgx.ErrNoRows) {
		return []analysis.ID{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if pinned && instance != f.instance {
		return nil, nil, agent.ErrDenied
	}
	tools := map[string][]string{}
	repos, err := load(ctx, tx, "")
	if err != nil {
		return nil, nil, err
	}
	ids := []analysis.ID{}
	scores := map[string]int{}
	for _, v := range repos {
		c, k := v.Config, v.RepositoryID
		if !valid(&c) {
			continue
		}
		if _, ok := f.permission(v, "read"); !ok {
			continue
		}
		if _, err = live(ctx, tx, c); errors.Is(err, invalid) {
			continue
		} else if err != nil {
			return nil, nil, err
		}
		tools[k] = []string{"read"}
		if _, ok := f.permission(v, "search"); ok {
			tools[k] = append(tools[k], "search")
		}
		ids = append(ids, k)
		// Suggestions and dependency edges only rank independently readable targets.
		if slices.Contains(f.suggested, k) || slices.Contains(f.suggested, c.Name) {
			scores[k] += 4
		}
		for _, hint := range append([]string{c.Purpose, c.BaseBranch}, c.Stack...) {
			if strings.Contains(f.body, strings.ToLower(hint)) {
				scores[k]++
			}
		}
		for _, dep := range c.Dependencies {
			scores[dep]++
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int { return cmp.Compare(scores[b], scores[a]) })
	return ids, tools, nil
}

// Check revalidates a concrete path for the actual route. For proposed changes
// it reports rule coverage only. Analysis executors must use read/search only.
func Check(ctx context.Context, tx pgx.Tx, run analysis.Run, repo, instance, action, file string) (Permission, error) {
	var zero Permission
	f, err := current(ctx, tx, run)
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, agent.ErrDenied
	}
	if err != nil {
		return zero, err
	}
	if instance != f.instance {
		return zero, agent.ErrDenied
	}
	return checkPath(ctx, tx, f, repo, action, file)
}

func checkPath(ctx context.Context, tx pgx.Tx, f facts, repo, action, file string) (Permission, error) {
	var zero Permission
	if !relative(file) || strings.ContainsAny(file, "*?[]") || slices.ContainsFunc(strings.Split(file, "/"), func(s string) bool { return strings.EqualFold(s, ".git") }) {
		return zero, agent.ErrDenied
	}
	rows, err := load(ctx, tx, repo)
	if err != nil {
		return zero, err
	}
	if len(rows) != 1 || rows[0].RepositoryID != repo {
		return zero, agent.ErrDenied
	}
	v := rows[0]
	c := v.Config
	if !valid(&c) {
		return zero, agent.ErrDenied
	}
	actions, err := live(ctx, tx, c)
	if errors.Is(err, invalid) {
		return zero, agent.ErrDenied
	}
	if err != nil {
		return zero, err
	}
	if c.Mode == "remote" && (action == "commit" && !slices.Contains(actions, "push") || action == "mr" && !slices.Contains(actions, "merge_request")) {
		return zero, agent.ErrDenied
	}
	if c.Mode == "local" && !local(c.Locator, file) {
		return zero, agent.ErrDenied
	}
	read, ok := f.permission(v, "read")
	if !ok || !covers(read.patterns, file) {
		return zero, agent.ErrDenied
	}
	p, ok := f.permission(v, action)
	if !ok || !covers(p.patterns, file) {
		return zero, agent.ErrDenied
	}
	p.RiskFloor = max(p.RiskFloor, read.RiskFloor)
	return p, nil
}

func covers(patterns []string, file string) bool {
	parts := strings.Split(file, "/")
	for _, pattern := range patterns {
		// Dynamic programming keeps repeated ** segments from exponential backtracking.
		reachable := make([]bool, len(parts)+1)
		reachable[0] = true
		for _, segment := range strings.Split(pattern, "/") {
			if segment == "**" {
				for i := range parts {
					reachable[i+1] = reachable[i+1] || reachable[i]
				}
				continue
			}
			segment = strings.NewReplacer("?", `\?`, "[", `\[`).Replace(segment)
			for i := len(parts) - 1; i >= 0; i-- {
				match, _ := path.Match(segment, parts[i])
				reachable[i+1] = reachable[i] && match
			}
			reachable[0] = false
		}
		if reachable[len(parts)] {
			return true
		}
	}
	return false
}

// Visible checks the original RD inputs for staff reads after the worker
// lease has ended. It cannot authorize dispatch, review or tool execution.
func Visible(ctx context.Context, tx pgx.Tx, task string, targets []analysis.Target) (bool, error) {
	var ids []string
	var active bool
	err := tx.QueryRow(ctx, `select array(select jsonb_array_elements_text(a.input->'repositories')),
 w.stopped_at is null and w.state not in ('cancelled','failed') and p.enabled
 and not exists(select from policies newer where newer.version>p.version)
 from agent_tasks a join work_items j on j.id=a.work_id join workflow_runs w on w.id=j.run_id
 join policies p on p.id=w.policy_id where a.id=$1 and a.role='rd' and a.state='completed'`, task).Scan(&ids, &active)
	if err != nil || !active || len(ids) == 0 {
		return false, err
	}
	for _, id := range ids {
		rows, err := load(ctx, tx, id)
		if err != nil {
			return false, err
		}
		if len(rows) != 1 || !valid(&rows[0].Config) {
			return false, nil
		}
		v := rows[0]
		if _, err = live(ctx, tx, v.Config); errors.Is(err, invalid) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		for _, rule := range v.Config.Rules {
			if rule.Action == "read" && rule.Effect == "deny" {
				return false, nil
			}
		}
		for _, target := range targets {
			if target.RepositoryID != id {
				continue
			}
			if target.RuleVersion != v.RuleVersion {
				return false, nil
			}
			for _, file := range target.AllowedPaths {
				if v.Config.Mode == "local" && !local(v.Config.Locator, file) {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

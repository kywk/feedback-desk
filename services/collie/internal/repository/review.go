package repository

import (
	"context"
	"errors"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

type pathCheck int

const (
	reviewRead pathCheck = iota
	reviewModify
	historyRead
)

// ReviewPaths replays the completed RD route against current grants. No worker lease is created.
func ReviewPaths(ctx context.Context, tx pgx.Tx, run, task string, target analysis.Target, branch string, modify bool) (bool, error) {
	check := reviewRead
	if modify {
		check = reviewModify
	}
	return reviewPaths(ctx, tx, run, task, target, branch, check)
}

// HistoryPaths verifies read access to a completed attempt's original input.
// Its result cannot authorize approval, execution or a new dispatch.
func HistoryPaths(ctx context.Context, tx pgx.Tx, run, task string, target analysis.Target, branch string) (bool, error) {
	return reviewPaths(ctx, tx, run, task, target, branch, historyRead)
}

func reviewPaths(ctx context.Context, tx pgx.Tx, run, task string, target analysis.Target, branch string, check pathCheck) (bool, error) {
	var f facts
	var definition, instance, version string
	var pinned agent.Route
	var reviewing bool
	const attempt = `select b.id::text,lower(concat_ws(' ',v.title,v.description,array_to_string(v.labels,' '))),
 v.labels || array(select jsonb_array_elements_text(coalesce(v.snapshot->'modules','[]'))) ||
 array_remove(array[v.snapshot->>'module'],null),p.max_risk,a.definition_id::text,coalesce(a.instance_id::text,''),v.id::text,a.dispatch_snapshot->'route',t.phase in ('approval','repair') and w.state='paused'
 from workflow_runs w join tickets t on t.id=w.ticket_id join ticket_versions v on v.id=w.version_id and v.ticket_id=t.id
 join policies p on p.id=w.policy_id join source_bindings b on b.id=t.binding_id
 join work_items j on j.run_id=w.id and j.stage='analysis' and j.writer_epoch=b.writer_epoch
 join agent_tasks q on q.work_id=j.id and q.input_version_id=v.id and q.policy_id=p.id
 join agent_attempts a on a.task_id=q.id and a.state='completed' and not a.trial and a.message_id=a.id::text and a.dispatch_snapshot ? 'route'
 where w.id=$1 and q.id=$2 and b.kind='builtin' and b.enabled_at is not null and not b.filters?'_deleted'
 and t.deleted_at is null
 and j.state='completed' and q.role='rd' and q.state='completed' and q.cancelled_at is null
 and a.lease_token=j.lease_token and a.number=(select max(number) from agent_attempts where task_id=q.id)
 and 'read'=any(b.allowed_actions) and q.input->'repositories' ? $3
`
	const active = ` and t.current_revision=v.revision and t.control='active' and t.closed_at is null and p.enabled
 and t.status not in ('closed','resolved','cancelled') and w.stopped_at is null
 and ((t.phase='analysis' and w.state='running') or (t.phase in ('approval','repair') and w.state='paused'))
`
	query := attempt
	if check != historyRead {
		query += active
	}
	err := tx.QueryRow(ctx, query+` order by a.number desc limit 1 for share of a,b,j,q,p,t,w`, run, task, target.RepositoryID).Scan(&f.binding, &f.body, &f.modules, &f.risk, &definition, &instance, &version, &pinned, &reviewing)
	if err == nil && check == historyRead {
		// The original input supplies rule selectors. The external binding
		// must still match the actual instance of this completed attempt.
		f.instance = instance
		return historyPaths(ctx, tx, f, target, branch)
	}
	if err == nil && reviewing {
		var r agent.Route
		r, f.allowed, err = agent.ReviewRepositoryRoute(ctx, tx, version, pinned)
		f.definition, f.instance, f.tools = r.Definition, r.Instance, r.Tools
	} else if err == nil {
		f, err = route(agent.WithRepositoryRoute(ctx, pinned), tx, f, version)
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, agent.ErrDenied) {
		return false, nil
	}
	if err != nil || definition != f.definition || instance != f.instance || len(target.AllowedPaths) == 0 {
		return false, err
	}
	modify := check == reviewModify
	action := "read"
	if modify {
		action = "modify"
	}
	for _, file := range target.AllowedPaths {
		p, err := checkPath(ctx, tx, f, target.RepositoryID, action, file)
		if errors.Is(err, agent.ErrDenied) {
			return false, nil
		}
		if err != nil || modify && p.RuleVersion != target.RuleVersion || p.BaseBranch != branch {
			return false, err
		}
	}
	return true, nil
}

// History uses the current workspace risk limit even after the original
// policy was superseded. No AI candidate, tool or dispatch is resolved.
func historyPaths(ctx context.Context, tx pgx.Tx, f facts, target analysis.Target, branch string) (bool, error) {
	if len(target.AllowedPaths) == 0 {
		return false, nil
	}
	err := tx.QueryRow(ctx, `select max_risk from policies order by version desc limit 1 for share`).Scan(&f.risk)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, file := range target.AllowedPaths {
		p, err := authorizePath(ctx, tx, target.RepositoryID, "read", file, f.repositoryPermission)
		if errors.Is(err, agent.ErrDenied) {
			return false, nil
		}
		if err != nil || p.BaseBranch != branch {
			return false, err
		}
	}
	return true, nil
}

package repository

import (
	"context"
	"errors"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

// ReviewPaths replays the completed RD route against current grants. No worker lease is created.
func ReviewPaths(ctx context.Context, tx pgx.Tx, run, task string, target analysis.Target, branch string, modify bool) (bool, error) {
	var f facts
	var definition, instance, version string
	var pinned agent.Route
	var reviewing bool
	err := tx.QueryRow(ctx, `select b.id::text,lower(concat_ws(' ',v.title,v.description,array_to_string(v.labels,' '))),
 v.labels || array(select jsonb_array_elements_text(coalesce(v.snapshot->'modules','[]'))) ||
 array_remove(array[v.snapshot->>'module'],null),p.max_risk,a.definition_id::text,coalesce(a.instance_id::text,''),v.id::text,a.dispatch_snapshot->'route',t.phase in ('approval','repair') and w.state='paused'
 from workflow_runs w join tickets t on t.id=w.ticket_id join ticket_versions v on v.id=w.version_id and v.ticket_id=t.id
 join policies p on p.id=w.policy_id join source_bindings b on b.id=t.binding_id
 join work_items j on j.run_id=w.id and j.stage='analysis' and j.writer_epoch=b.writer_epoch
 join agent_tasks q on q.work_id=j.id and q.input_version_id=v.id and q.policy_id=p.id
 join agent_attempts a on a.task_id=q.id and a.state='completed' and not a.trial and a.message_id=a.id::text and a.dispatch_snapshot ? 'route'
 where w.id=$1 and q.id=$2 and b.kind='builtin' and b.enabled_at is not null and not b.filters?'_deleted'
 and t.current_revision=v.revision and t.control='active' and t.deleted_at is null and t.closed_at is null
 and t.status not in ('closed','resolved','cancelled') and w.stopped_at is null and p.enabled
 and ((t.phase='analysis' and w.state='running') or (t.phase in ('approval','repair') and w.state='paused'))
 and j.state='completed' and q.role='rd' and q.state='completed' and q.cancelled_at is null
 and a.lease_token=j.lease_token and a.number=(select max(number) from agent_attempts where task_id=q.id)
 and 'read'=any(b.allowed_actions) and q.input->'repositories' ? $3
 order by a.number desc limit 1 for share of a,b,j,q,p,t,w`, run, task, target.RepositoryID).Scan(&f.binding, &f.body, &f.modules, &f.risk, &definition, &instance, &version, &pinned, &reviewing)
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

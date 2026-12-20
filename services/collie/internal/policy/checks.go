package policy

import (
	"context"
	"io/fs"
	"path"
	"slices"
	"strings"

	"collie/internal/agent"
	"collie/internal/analysis"
	"github.com/jackc/pgx/v5"
)

func lock(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task) error {
	var ok bool
	return tx.QueryRow(ctx, `select true from workflow_runs w join policies p on p.id=w.policy_id
 join ticket_versions v on v.id=w.version_id and v.ticket_id=w.ticket_id
 join work_items j on j.run_id=w.id join agent_tasks a on a.work_id=j.id
 join agent_attempts x on x.task_id=a.id and x.id=$15 and x.state='completed' and x.output=$16::jsonb
 and coalesce(x.instance_id::text,'')=$17 and a.input - 'attempt_ref' = $18::jsonb - 'attempt_ref'
 where w.id=$1 and w.organization_id=$2 and w.workspace_id=$3 and w.ticket_id=$4
 and w.state='running' and w.stopped_at is null and v.id=$5 and 'i'||v.revision=$6 and v.source_revision=$7
 and j.id=$8 and j.stage='analysis' and a.id=$9 and a.role='rd' and a.state='completed'
 and a.input_version_id=v.id and a.policy_id=p.id and a.cancelled_at is null
 and p.id=$10 and p.enabled and p.version::text=$11 and p.mode=$12 and p.auto_score=$13 and p.max_risk=$14
 for update of w for share of p`, r.RunID, r.Scope.OrganizationID, r.Scope.WorkspaceID, r.Job.Ticket, r.Job.Version, r.InputRevision, r.Job.Revision, r.Job.ID, t.Task, r.PolicyID, r.PolicyRevision, r.Policy.Mode, r.Policy.AutoScore, r.Policy.MaxRisk, t.Attempt, t.Result, t.Route.Instance, t.Input).Scan(&ok)
}

func (s Service) evidence(ctx context.Context, tx pgx.Tx, r analysis.Run, d *analysis.RD, refs []string) error {
	rows, err := tx.Query(ctx, `select e.id::text from evidence e
 where e.ticket_id=$1 and e.revision in ($2,$3) and e.id::text=any($4::text[])
 and (e.expires_at is null or e.expires_at>clock_timestamp())
 and (e.object_id is null or exists(select from objects o join ticket_attachments a on a.object_id=o.id
 where o.id=e.object_id and o.state='available' and a.ticket_id=$1 and a.withdrawn_at is null
 and (a.comment_id is null or exists(select from ticket_comments c where c.id=a.comment_id and c.deleted_at is null))))`, r.Job.Ticket, r.InputRevision, r.Job.Revision, refs)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	visible := map[string]bool{}
	for _, id := range ids {
		ok := true
		if s.Visible != nil {
			ok, err = s.Visible(ctx, tx, r, id)
			if err != nil {
				return err
			}
		}
		if ok {
			visible[id] = true
		}
	}
	if len(visible) != len(refs) {
		d.Gaps = append(d.Gaps, "evidence")
	}
	for name, f := range factors(&d.Assessment) {
		n := len(f.EvidenceRefs)
		f.EvidenceRefs = slices.DeleteFunc(f.EvidenceRefs, func(x string) bool { return !visible[x] })
		if n == 0 || n != len(f.EvidenceRefs) || f.Score == 0 {
			d.Gaps = append(d.Gaps, name)
		}
	}
	slices.Sort(d.Gaps)
	return nil
}

func (s Service) targets(ctx context.Context, tx pgx.Tx, r analysis.Run, t agent.Task, d *analysis.RD) ([]analysis.Target, bool, error) {
	if len(d.Repositories) == 0 || s.Select == nil {
		d.Repositories = []string{}
		d.Gaps = append(d.Gaps, "repositories")
		return nil, false, nil
	}
	selected, err := s.Select(ctx, tx, r)
	if err != nil {
		return nil, false, err
	}
	var targets []analysis.Target
	auto := true
	for i, id := range d.Repositories {
		if !slices.Contains(selected, id) {
			return nil, false, agent.ErrDenied
		}
		var version int64
		err = tx.QueryRow(ctx, `select (select max(version) from repository_rules where repo_id=r.id)
 from repositories r where id=$1 and organization_id=$2 and workspace_id=$3
 and (mode<>'external' or instance_id::text=$4) and (mode<>'remote' or exists(
 select from connection_grants g join connections c on c.id=g.connection_id
 where g.id=r.grant_id and g.revoked_at is null and c.enabled and 'read'=any(g.actions) for share))
 for share of r`, id, r.Scope.OrganizationID, r.Scope.WorkspaceID, t.Route.Instance).Scan(&version)
		if err != nil {
			return nil, false, err
		}
		var reads, paths []string
		var floor string
		var read, modify bool
		err = tx.QueryRow(ctx, `select coalesce(bool_and(effect='allow') filter(where action='read'),false),
 coalesce(bool_and(effect='allow') filter(where action='modify'),false),
 array_agg(path_pattern) filter(where action='read'),array_agg(path_pattern) filter(where action='modify'), 'R'||coalesce(max(risk_floor),0)
 from repository_rules where repo_id=$1 and version=$2 and action in ('read','modify')`, id, version).Scan(&read, &modify, &reads, &paths, &floor)
		if err != nil {
			return nil, false, err
		}
		if !read {
			return nil, false, agent.ErrDenied
		}
		d.Risk = max(d.Risk, floor)
		if s.Inspect == nil {
			continue
		}
		a, err := s.Inspect(ctx, tx, r, t, id, version)
		if err != nil {
			return nil, false, err
		}
		if !risk(a.Risk) {
			continue
		}
		d.Risk = max(d.Risk, a.Risk)
		if a.PermissionChange {
			d.Risk = max(d.Risk, "R3")
		}
		auto = auto && a.Preauthorized
		if !modify || !a.CanModify || strings.TrimSpace(a.BaseCommit) == "" || len(a.Paths) == 0 || !valid(a.Paths) {
			continue
		}
		for _, p := range a.Paths {
			if !covered(reads, p) || !covered(paths, p) {
				return nil, false, agent.ErrDenied
			}
		}
		targets = append(targets, analysis.Target{RepositoryID: id, BaseCommit: a.BaseCommit, AllowedPaths: a.Paths, RuleVersion: version, DeployOrder: int64(i)})
	}
	if len(targets) != len(d.Repositories) && d.Risk != "R0" && d.Risk != "R4" && r.Policy.Mode != "observe" && r.Policy.Mode != "collaborative" {
		d.Gaps = append(d.Gaps, "repository_scope")
	}
	return targets, auto, nil
}

// Match each path segment independently. A whole ** segment consumes zero
// or more directories. Keep reachable positions to avoid backtracking.
func covered(patterns []string, file string) bool {
	if !fs.ValidPath(file) || file == "." || strings.ContainsAny(file, "*?[]\\:\x00") {
		return false
	}
	parts := strings.Split(file, "/")
	for _, pattern := range patterns {
		if !fs.ValidPath(pattern) || strings.ContainsAny(pattern, "?[]\\:") {
			continue
		}
		reachable := make([]bool, len(parts)+1)
		reachable[0] = true
		for segment := range strings.SplitSeq(pattern, "/") {
			if segment == "**" {
				for i := range parts {
					reachable[i+1] = reachable[i+1] || reachable[i]
				}
				continue
			}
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

package resolution

import (
	"context"
	"encoding/json"
	"io/fs"
	"path"
	"strings"

	"collie/internal/platform"
	v "collie/internal/verification"
	"github.com/jackc/pgx/v5"
)

// Acceptance is immutable plan text. A plain criterion is one item, even
// when it contains punctuation. Shared plans require recipient approval.
func criteria(ctx context.Context, tx pgx.Tx, u v.Subject) ([]string, error) {
	var text string
	err := tx.QueryRow(ctx, `select p.acceptance from repair_plans p join workflow_runs owner on owner.id=p.run_id
 join workflow_runs w on w.id=$2 join policies l on l.id=w.policy_id and l.enabled
 where p.id=$1 and p.digest=$3 and w.version_id=$4 and w.state='running' and w.stopped_at is null
 and l.mode in ('controlled_repair','autonomous_repair') and p.risk<=l.max_risk
 and not exists(select from policies where version>l.version)
 and (owner.id=w.id or exists(select from evidence where ticket_id=w.ticket_id and revision=w.version_id::text
 and kind='verification.coverage' and visibility='internal' and source_ref=p.id::text and digest=$5 and expires_at>clock_timestamp()))
 for share of l`, u.PlanID, u.RunID, u.PlanDigest, u.VersionID, pin(u)).Scan(&text)
	if err != nil {
		return nil, v.ErrDenied
	}
	var list []string
	if json.Unmarshal([]byte(text), &list) != nil {
		list = []string{text}
	}
	if len(list) == 0 {
		return nil, v.ErrDenied
	}
	return list, nil
}

func rights(ctx context.Context, tx pgx.Tx, u v.Subject) (string, error) {
	rows, err := tx.Query(ctx, `select x.allowed_paths,
 array(select path_pattern from repository_rules where repo_id=r.id and version=x.rule_version and action='read' and effect='allow' and match_rules='{}'),
 r.id::text,r.row_version,g.id::text,g.row_version,c.row_version
 from repair_targets x join repositories r on r.id=x.repo_id
 join connection_grants g on g.id=r.grant_id join connections c on c.id=g.connection_id
 where x.plan_id=$1 and r.mode='remote' and c.kind in ('git','gitlab') and c.enabled and g.revoked_at is null and 'read'=any(g.actions)
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and x.rule_version=(select max(version) from repository_rules where repo_id=r.id)
 and not exists(select from repository_rules where repo_id=r.id and version=x.rule_version and action='read' and effect='deny')
 and exists(select from repair_approvals a join repair_plans p on p.id=x.plan_id join workflow_runs w on w.id=p.run_id
 where a.target_id=x.id and a.ticket_version_id=w.version_id and a.policy_id=w.policy_id and a.plan_digest=p.digest and a.decision='approve')
 order by x.id for share of r,g,c`, u.PlanID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var grants []any
	for rows.Next() {
		var files, patterns []string
		var repo, grant string
		var rv, gv, cv int64
		if err := rows.Scan(&files, &patterns, &repo, &rv, &grant, &gv, &cv); err != nil {
			return "", err
		}
		if len(files) == 0 {
			return "", v.ErrDenied
		}
		for _, file := range files {
			if !covered(patterns, file) {
				return "", v.ErrDenied
			}
		}
		grants = append(grants, []any{repo, rv, grant, gv, cv})
	}
	if rows.Err() != nil {
		return "", rows.Err()
	}
	var n int
	if err := tx.QueryRow(ctx, "select count(*) from repair_targets where plan_id=$1", u.PlanID).Scan(&n); err != nil {
		return "", err
	}
	if n == 0 || n != len(grants) {
		return "", v.ErrDenied
	}
	return pin(grants), nil
}

func (c Config) authorize(ctx context.Context, tx pgx.Tx, s platform.Scope, u v.Subject, _ []v.Target) (a v.Access, err error) {
	a.Conditions, err = criteria(ctx, tx, u)
	if err != nil {
		return
	}
	grants, err := rights(ctx, tx, u)
	if err != nil {
		return a, err
	}
	var binding string
	var configured bool
	err = tx.QueryRow(ctx, `select jsonb_build_array(b.id,b.row_version,l.row_version,ob.id,ob.row_version,ol.row_version,
 (select jsonb_agg(id order by id) from case_links where case_id=p.case_id and ticket_id in (w.ticket_id,o.ticket_id) and released_at is null))::text,
 e.whippet_grant_id is not null
 from repair_plans p join workflow_runs o on o.id=p.run_id join tickets ot on ot.id=o.ticket_id join source_bindings ob on ob.id=ot.binding_id
 join policies ol on ol.id=o.policy_id and ol.enabled
 join workflow_runs w on w.id=$2 join tickets t on t.id=w.ticket_id join source_bindings b on b.id=t.binding_id join policies l on l.id=w.policy_id
 join environments e on e.id=$3 where p.id=$1 for share of ol,l,b,ob,e`, u.PlanID, u.RunID, u.EnvironmentID).Scan(&binding, &configured)
	if err != nil {
		return
	}
	a.Binding = pin(binding, grants)
	if configured {
		if c.Published == nil || c.ValidateRuns == nil {
			return a, v.ErrDenied
		}
		a.Published, err = c.Published(ctx, tx, s, u)
	}
	return
}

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

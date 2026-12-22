package authority

import (
	"context"
	"slices"
	"strings"

	"collie/internal/agent"
	"github.com/jackc/pgx/v5"
)

func (l *snapshot) repositories(ctx context.Context, tx pgx.Tx, t agent.Task, in input, g agent.Grant, e agent.Event) error {
	repair := in.Role == "rd" && in.Stage == "repair"
	if repair && (!g.Approval || strings.TrimSpace(in.Approval) == "" || len(in.Repositories) == 0 || !slices.Contains([]string{"controlled_repair", "autonomous_repair"}, l.Mode)) {
		return agent.ErrDenied
	}
	if e.Action == "tool" && (!slices.Contains(t.Required, e.Tool) || !slices.Contains(g.Repositories[e.Repository], e.Tool) || !slices.Contains(t.Route.Tools, e.Tool)) {
		return agent.ErrDenied
	}
	var tools []string
	for _, cap := range t.Required {
		if !slices.Contains(l.Capabilities, cap) {
			return agent.ErrDenied
		}
		switch cap {
		case "text", "image", "structured":
			continue
		case "read", "search", "test":
		case "modify", "commit", "mr":
			if !repair {
				return agent.ErrDenied
			}
		case "command":
			if !slices.ContainsFunc(g.Commands, func(c string) bool { return strings.TrimSpace(c) != "" && slices.Contains(t.Route.Commands, c) }) {
				return agent.ErrDenied
			}
			if e.Action == "tool" && e.Tool == cap && (!slices.Contains(g.Commands, e.Command) || !slices.Contains(t.Route.Commands, e.Command)) {
				return agent.ErrDenied
			}
		default:
			return agent.ErrDenied
		}
		if !slices.Contains(t.Route.Tools, cap) || len(g.Repositories) == 0 {
			return agent.ErrDenied
		}
		tools = append(tools, cap)
	}
	if len(in.Repositories) > 0 && len(in.Repositories) != len(g.Repositories) {
		return agent.ErrDenied
	}
	l.Repos = map[string]string{}
	for id, allowed := range g.Repositories {
		if len(in.Repositories) > 0 && !slices.Contains(in.Repositories, id) {
			return agent.ErrDenied
		}
		var mode, grant, stamp string
		var version int
		err := tx.QueryRow(ctx, `select mode,coalesce(grant_id::text,''),row_version::text,
 coalesce((select max(version) from repository_rules where repo_id=r.id),0)
 from repositories r where id=$1 and (mode<>'external' or instance_id::text=$2) for share`, id, t.Route.Instance).Scan(&mode, &grant, &stamp, &version)
		if err != nil {
			return err
		}
		var actions []string
		if mode == "remote" {
			var remote string
			err = tx.QueryRow(ctx, `select g.actions,jsonb_build_array(g.row_version,c.id,c.row_version)::text
 from connection_grants g join connections c on c.id=g.connection_id where g.id=$1 and g.revoked_at is null and c.enabled and c.kind in ('git','gitlab') and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id) and 'read'=any(g.actions) for share`, grant).Scan(&actions, &remote)
			if err != nil {
				return err
			}
			stamp += "/" + remote
		}
		if repair {
			var target string
			err = tx.QueryRow(ctx, `select x.id::text from repair_targets x join repair_plans p on p.id=x.plan_id
 where p.run_id=$1 and x.repo_id=$2 and p.risk<=$3 and x.rule_version=$4 and cardinality(x.allowed_paths)>0
 and p.version=(select max(version) from repair_plans where run_id=p.run_id)
 and (select decision from repair_approvals where target_id=x.id and ticket_version_id=$5 and policy_id=$6 and plan_digest=p.digest order by created_at desc,id desc limit 1)='approve'`, l.Run, id, l.Risk, version, t.Version, t.Policy).Scan(&target)
			if err != nil {
				return err
			}
			stamp += "/" + target
		}
		for _, tool := range tools {
			if !slices.Contains(allowed, tool) || mode == "remote" && (tool == "mr" && !slices.Contains(actions, "merge_request") || tool == "commit" && !slices.Contains(actions, "push")) {
				return agent.ErrDenied
			}
			var rules string
			err = tx.QueryRow(ctx, `select array_agg(id order by id)::text from repository_rules
 where repo_id=$1 and version=$2 and action=$3
 having bool_and(effect='allow' and risk_floor<=$4)`, id, version, tool, l.Risk).Scan(&rules)
			if err != nil {
				return err
			}
			stamp += "/" + rules
		}
		l.Repos[id] = stamp
	}
	return nil
}

package repairworker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"collie/internal/agent"
	"collie/internal/agentadmin"
	"collie/internal/analysis"
	"collie/internal/platform"
	"collie/internal/repair"
	"github.com/jackc/pgx/v5"
)

// Only a deployment-pinned, local, non-linked checkout. Do not discover a
// parent repository, consult user configuration or fetch missing objects.
func base(ctx context.Context, t target) (string, error) {
	root := os.Getenv("COLLIE_REPOSITORY_ROOT")
	if !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || !strings.HasPrefix(t.Directory, root+"/") {
		return "", agent.ErrDenied
	}
	dir, err := filepath.EvalSymlinks(t.Directory)
	if err != nil || dir != t.Directory || !filepath.IsAbs(dir) {
		return "", agent.ErrDenied
	}
	git := filepath.Join(dir, ".git")
	if f, err := os.Lstat(git); err != nil || !f.IsDir() {
		return "", agent.ErrDenied
	}
	cmd := exec.CommandContext(ctx, "git", "--git-dir="+git, "show-ref", "--verify", "--hash", "--", "refs/heads/"+t.Branch)
	cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=", "GIT_OPTIONAL_LOCKS=0"}
	b, err := cmd.Output()
	return strings.TrimSpace(string(b)), err
}
func (w *worker) fetch(ctx context.Context, k repair.Key) (repair.Evidence, error) {
	var e repair.Evidence
	if k != w.cfg.Plan {
		return e, agent.ErrDenied
	}
	err := w.store.Queue.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select v.source_revision from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id where t.id=$1 and b.id=$2 and b.kind='builtin'`, k.Ticket, w.cfg.Binding).Scan(&e.Revision)
	})
	if err != nil {
		return e, err
	}
	e.Bases = map[string]string{}
	for id, t := range w.cfg.Targets {
		e.Bases[id], err = w.targetBase(ctx, id, t)
		if err != nil {
			return e, err
		}
	}
	e.Authorize = w.authorize
	if w.review != nil {
		w.latest.Store(&e)
	}
	return e, nil
}

func (w *worker) authorize(ctx context.Context, tx pgx.Tx, s platform.Scope, reviewer string, x repair.Execution) error {
	t, ok := w.cfg.Targets[x.Target.RepositoryID]
	if !ok || s != w.scope || x.ApprovalID != t.Approval || x.BaseBranch != t.Branch || x.PlanID != w.cfg.Plan.Plan || x.PlanDigest != w.cfg.Plan.Digest || x.RunID != w.cfg.Plan.Run || x.TicketID != w.cfg.Plan.Ticket {
		return agent.ErrDenied
	}
	mode, locator := "local", t.Directory
	if t.Locator != "" {
		mode, locator = "remote", t.Locator
		if !w.mirrorTarget(x.Target.RepositoryID, t) {
			return agent.ErrDenied
		}
	} else if w.review != nil {
		return agent.ErrDenied
	}
	var r analysis.Run
	r.Scope = s
	if r.Scope.UserID.Scan(reviewer) != nil {
		return agent.ErrDenied
	}
	r.Job.Ticket = x.TicketID
	r.Job.Version = x.VersionID
	r.RunID = x.RunID
	r.PolicyID = x.PolicyID
	err := tx.QueryRow(ctx, `select 'i'||v.revision from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision
 join source_bindings b on b.id=t.binding_id join repositories repo on repo.id=$1
 join users u on u.id=scope_id('app.user_id')
 where repo.mode=$11 and repo.locator=$2 and repo.base_branch=$3 and b.id=$4 and b.kind='builtin'
 and u.kind='service' and u.disabled_at is null and v.id=$5 and t.id=$6
 and (select count(*) from repair_targets where plan_id=$7)=$8
 and exists(select from policies a where a.id=$9 and a.enabled and not exists(select from policies newer where newer.version>a.version))
 and not exists(select from analyses n join assessments f on f.analysis_id=n.id
 join assessment_evidence l on l.assessment_id=f.id join evidence e on e.id=l.evidence_id
 where n.id=(select id from analyses where run_id=$10 and route='analysis' order by created_at desc,id desc limit 1)
 and (e.expires_at<=clock_timestamp() or e.ticket_id<>t.id or e.revision not in ('i'||v.revision,v.source_revision)
 or e.object_id is not null and not exists(select from objects obj join ticket_attachments h on h.object_id=obj.id
 where obj.id=e.object_id and obj.state='available' and obj.deleted_at is null and (obj.expires_at is null or obj.expires_at>clock_timestamp())
 and h.ticket_id=t.id and h.withdrawn_at is null and (h.comment_id is null or exists(select from ticket_comments m where m.id=h.comment_id and m.deleted_at is null for share)) for share)))
 for share of repo,b,u`, x.Target.RepositoryID, locator, t.Branch, w.cfg.Binding, x.VersionID, x.TicketID, x.PlanID, len(w.cfg.Targets), x.PolicyID, x.RunID, mode).Scan(&r.InputRevision)
	if err != nil {
		return err
	}
	probe := x.Target
	probe.BaseCommit = ""
	oid, allowed, err := w.cfg.Proofs.Reviews().Inspect(ctx, tx, r, probe)
	if err != nil {
		return err
	}
	if !allowed || oid != x.Target.BaseCommit {
		return agent.ErrDenied
	}
	if err := w.revalidate(ctx, tx, x); err != nil {
		return err
	}
	return w.destination(ctx, tx)
}

func (w *worker) destination(ctx context.Context, tx pgx.Tx) error {
	c := w.cfg
	role := "rd"
	if w.review != nil {
		role = "reviewer"
	}
	if err := agentadmin.CheckCatalog(ctx, tx, c.Definition, role); err != nil {
		return err
	}
	var ok bool
	return tx.QueryRow(ctx, `select true from agent_definitions d join ai_providers a on a.id=d.provider_id
 join connection_grants g on g.id=a.grant_id join connections c on c.id=g.connection_id
 join instructions i on i.id=d.instruction_id
 where d.id=$1 and d.role=$9 and d.target=$2 and a.id=$3 and a.row_version=$4 and a.kind=$10 and a.endpoint_mode='a2a_1.0' and a.enabled
 and ((a.kind='corgi' and c.kind='corgi' and a.parent_ref=$5 and g.resource_ref=a.parent_ref and a.subproject_ref=$11) or (a.kind='external' and c.kind='a2a' and c.auth_scheme=$12 and g.resource_ref=$11)) and c.enabled and c.endpoint=$6 and c.secret_id is not null and (c.private_workspace_id is null or c.private_workspace_id=d.workspace_id)
 and g.revoked_at is null and d.params->>'card_digest'=$13 and 'invoke'=any(g.actions)
 and i.id=$7 and i.version::text=$8 and i.role=d.role and (
 (d.role='rd' and 'read'=any(i.allowed_tools) and 'modify'=any(i.allowed_tools))
 or (d.role='reviewer' and cardinality(i.allowed_tools)=0 and cardinality(i.allowed_commands)=0 and cardinality(i.knowledge_refs)=0))
 for share of a,g,c`, c.Definition, c.Alias, c.Provider, c.Version, c.Parent, c.Origin, c.Instruction, c.InstructionRevision, role, c.Remote.Source, c.Remote.Scope, c.Remote.AuthScheme, c.Remote.Card).Scan(&ok)
}
func (w *worker) route(ctx context.Context, tx pgx.Tx, x repair.Execution) (repair.RD, error) {
	c := w.cfg
	t, ok := c.Targets[x.Target.RepositoryID]
	if !ok || t.Approval != x.ApprovalID {
		return repair.RD{}, agent.ErrDenied
	}
	if err := w.destination(ctx, tx); err != nil {
		return repair.RD{}, err
	}
	return repair.RD{Route: agent.Route{Definition: c.Definition, Source: c.Remote.Source, Protocol: "a2a_1.0"}, InstructionRevision: c.InstructionRevision, Summary: t.Summary, Currency: c.Currency, Tokens: c.Tokens, Cost: c.Cost, Deadline: c.Deadline}, nil
}

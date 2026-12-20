package repairworker

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	"collie/internal/git"
	"collie/internal/platform"
	"collie/internal/repair"
	"collie/internal/repairobjects"
	"collie/internal/review"
	"collie/internal/source"
	"github.com/jackc/pgx/v5"
)

// Deployment attestations are scoped to this plan, its approved targets and
// deadline. Principal IDs identify accounts across aliases and providers.
type projectGrant struct {
	repair.GitDestination
	Token, AuthorPrincipal, AuthorDefinition string
	Checks                                   []string
	Egress, ConditionalPush, IsolatedSession bool
}

func (w *worker) bindReview(scope source.Scope, root, path string) error {
	objects, err := repairobjects.New(scope, root)
	if err != nil {
		return err
	}
	c := w.cfg
	projects := make(map[string]git.Project)
	for id, t := range c.Targets {
		p := t.Delivery
		if p == nil || !valid(p.AuthorDefinition) || p.AuthorDefinition == c.Definition ||
			!segment.MatchString(c.ReviewerPrincipal) || !segment.MatchString(p.AuthorPrincipal) || p.AuthorPrincipal == c.ReviewerPrincipal ||
			!p.Egress || !p.ConditionalPush || !p.IsolatedSession || len(p.Checks) == 0 ||
			strings.TrimSpace(p.Token) == "" || strings.ContainsAny(p.Token, "\r\n") {
			return agent.ErrDenied
		}
		u, err := url.Parse(p.Origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || p.Origin != "https://"+u.Host ||
			!strings.Contains(p.ProjectPath, "/") || strings.TrimSuffix(t.Locator, ".git") != p.Origin+"/"+p.ProjectPath {
			return agent.ErrDenied
		}
		for _, part := range strings.Split(p.ProjectPath, "/") {
			if !segment.MatchString(part) {
				return agent.ErrDenied
			}
		}
		projects[id] = git.Project{GitDestination: p.GitDestination, Token: p.Token}
	}
	router, err := git.NewRouter(objects, projects)
	if err != nil {
		return err
	}
	w.review = &ReviewGates{objects: objects, Git: router, Reviewer: review.Reviewer{Authorize: w.member}, Authorize: w.grants, Base: c.reviewBase}
	// Revoking or replacing the deployment attestation fences the job on
	// the next evidence refresh. File I/O stays outside RLS transactions.
	w.store.Fetch = func(ctx context.Context, k repair.Key) (repair.Evidence, error) {
		if !private(path, false) {
			return repair.Evidence{}, agent.ErrDenied
		}
		b, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != w.revision {
			return repair.Evidence{}, agent.ErrDenied
		}
		return w.fetch(ctx, k)
	}
	return nil
}

func (c config) reviewBase(ctx context.Context, id, locator, branch string) (string, error) {
	t, ok := c.Targets[id]
	if !ok || !valid(id) || t.Locator != locator || t.Branch != branch {
		return "", agent.ErrDenied
	}
	return base(ctx, target{Directory: filepath.Join(os.Getenv("COLLIE_REPOSITORY_ROOT"), id), Branch: branch})
}

func (w *worker) grants(ctx context.Context, tx pgx.Tx, items []repair.Passed, route repair.RD) error {
	if route.Route.Definition != w.cfg.Definition || !time.Now().Before(w.cfg.Deadline) {
		return agent.ErrDenied
	}
	for _, x := range items {
		t := w.cfg.Targets[x.Target.RepositoryID]
		p := t.Delivery
		if p == nil || t.Approval != x.ApprovalID || !slices.Equal(p.Checks, x.Request.Checks) || !slices.Equal(p.Checks, x.Output.PassedChecks) {
			return agent.ErrDenied
		}
		var ok bool
		err := tx.QueryRow(ctx, `select true from repositories r join connection_grants g on g.id=r.grant_id
 join connections c on c.id=g.connection_id
 join role_routes rr on rr.definition_id=$8 and rr.role='reviewer' and rr.enabled
 join agent_attempts a on a.task_id=$1 join operation_receipts o on o.id=a.receipt_id
 where r.id=$2 and r.mode='remote' and r.locator=$3 and r.base_branch=$4
 and c.instance_key=$5 and c.enabled and c.kind in ('git','gitlab') and c.secret_id is not null
 and (c.private_workspace_id is null or c.private_workspace_id=r.workspace_id)
 and g.revoked_at is null and g.actions @> array['read','push','merge_request']
 and ((rtrim(c.endpoint,'/')=$6 and g.resource_ref in (r.locator,substring(r.locator from length($6)+2)))
 or (c.endpoint=r.locator and g.resource_ref=r.locator))
 and a.definition_id=$7 and a.state='completed' and a.context_ref<>'' and o.state='recorded'
 and o.action='agent.dispatch' and o.operation_key=a.id::text and o.target_ref=a.task_id::text
 and a.number=(select max(number) from agent_attempts where task_id=a.task_id)
 and not exists(select from role_routes ahead where ahead.enabled and ahead.role=rr.role and ahead.priority<rr.priority)
 for share of r,g,c,a,o,rr`, x.TaskID, x.Target.RepositoryID, t.Locator, t.Branch, p.Instance, p.Origin, p.AuthorDefinition, w.cfg.Definition).Scan(&ok)
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *worker) member(ctx context.Context, tx pgx.Tx, s platform.Scope, x repair.Passed, rd agent.Task, ai *agent.Task) (review.Policy, error) {
	p := w.cfg.Targets[x.Target.RepositoryID].Delivery
	c := w.cfg
	if s != w.scope || p == nil || ai == nil || rd.Route.Definition != p.AuthorDefinition || ai.Route.Definition != c.Definition ||
		ai.Route.Provider != c.Provider || ai.Route.ProviderVersion != c.Version || ai.Route.Target != c.Alias || ai.Route.Instruction != c.Instruction ||
		ai.Route.Source != "corgi" || ai.Route.Protocol != "a2a_1.0" || ai.Route.Instance != "" || ai.Context == rd.Context {
		return review.Policy{}, agent.ErrDenied
	}
	if err := w.destination(ctx, tx); err != nil {
		return review.Policy{}, err
	}
	return review.Policy{Author: p.AuthorPrincipal, Reviewer: c.ReviewerPrincipal, Checks: p.Checks}, nil
}

func (w *worker) preload(ctx context.Context) (review.Reviewer, error) {
	v := w.review.Reviewer
	v.Store, v.Job, v.Key = w.store, w.job, w.cfg.Plan
	e, err := w.store.Fetch(ctx, v.Key)
	if err != nil {
		return v, err
	}
	v.Evidence = e
	var items []repair.Passed
	err = w.store.Queue.Within(ctx, func(tx pgx.Tx) error {
		var err error
		items, err = w.store.CheckReview(ctx, tx, v.Key, e, w.job)
		if err != nil {
			return err
		}
		_, _, err = w.authorizeReview(ctx, tx, items)
		return err
	})
	if err != nil {
		return v, err
	}
	v.Objects, err = loadObjects(ctx, items, w.review.objects.Read)
	return v, err
}

func loadObjects(ctx context.Context, items []repair.Passed, read func(context.Context, repair.Execution, string) ([]byte, error)) (map[string][]byte, error) {
	objects := make(map[string][]byte)
	for _, p := range items {
		for _, obj := range []struct{ id, digest string }{{p.DiffID, p.Output.DiffDigest}, {p.ReportID, p.Output.ReportDigest}} {
			if obj.id == "" || objects[obj.id] != nil {
				return nil, repair.ErrStopped
			}
			b, err := read(ctx, p.Execution, obj.id)
			if err != nil || len(b) == 0 || fmt.Sprintf("sha256:%x", sha256.Sum256(b)) != obj.digest {
				return nil, repair.ErrStopped
			}
			objects[obj.id] = b
		}
	}
	return objects, nil
}

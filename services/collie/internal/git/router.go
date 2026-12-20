package git

import (
	"context"
	"crypto/x509"
	"reflect"

	"collie/internal/repair"
	"collie/internal/repairobjects"
)

type Project struct {
	repair.GitDestination
	Token string
	Roots *x509.CertPool
}

type Router struct {
	objects  *repairobjects.Store
	projects map[string]Project
}

var _ repair.GitRouter = (*Router)(nil)

func NewRouter(objects *repairobjects.Store, projects map[string]Project) (*Router, error) {
	if objects == nil || len(projects) == 0 {
		return nil, ErrStopped
	}
	r := &Router{objects, make(map[string]Project, len(projects))}
	for repo, p := range projects {
		if !id.MatchString(repo) || p.Instance == "" || p.ProjectID <= 0 || p.Token == "" {
			return nil, ErrStopped
		}
		for _, other := range r.projects {
			if other.Origin == p.Origin && (other.ProjectID == p.ProjectID || other.ProjectPath == p.ProjectPath) {
				return nil, ErrStopped
			}
		}
		if p.Roots != nil {
			p.Roots = p.Roots.Clone()
		}
		r.projects[repo] = p
	}
	return r, nil
}

func (r *Router) Destination(repo string) repair.GitDestination {
	return r.projects[repo].GitDestination
}

func (r *Router) Bind(s repair.GitSession) (repair.Git, error) {
	org, user, op, item, fresh := s.Target()
	repo := item.Target.RepositoryID
	p, ok := r.projects[repo]
	if !ok || !r.objects.InScope(org, item.WorkspaceID, user) {
		return nil, ErrStopped
	}
	b := Binding{OrganizationID: org, WorkspaceID: item.WorkspaceID, SubjectID: user, RepositoryID: repo, OperationID: op, Origin: p.Origin, ProjectID: p.ProjectID, ProjectPath: p.ProjectPath, BaseBranch: item.BaseBranch}
	gate := func(ctx context.Context, actual Binding, e repair.Execution, o repair.Output, l repair.Lookup, step Step) error {
		if actual != b || !reflect.DeepEqual(e, item.Execution) || !reflect.DeepEqual(o, item.Output) {
			return ErrStopped
		}
		return s.Check(ctx, l, string(step))
	}
	var snapshot func(context.Context) (Snapshot, error)
	if fresh {
		snapshot = func(ctx context.Context) (Snapshot, error) {
			commit, files, diff, err := r.objects.Snapshot(ctx, item)
			return Snapshot{Commit: commit, Files: files, Diff: diff}, err
		}
	}
	d, err := New(b, item.Execution, item.Output, p.Token, p.Roots, gate, snapshot)
	if err != nil {
		return nil, err
	}
	d.session = &s
	return d, nil
}

// Only a worker-bound session has an operation key and permission to act.
func (*Router) Prepare(context.Context, repair.Execution, repair.Output) (repair.Lookup, error) {
	return repair.Lookup{}, ErrStopped
}
func (*Router) Create(context.Context, repair.Lookup) (repair.Receipt, error) {
	return repair.Receipt{}, ErrStopped
}
func (*Router) Lookup(context.Context, repair.Lookup) (repair.Receipt, error) {
	return repair.Receipt{}, ErrStopped
}

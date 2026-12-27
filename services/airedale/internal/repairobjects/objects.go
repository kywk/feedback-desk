package repairobjects

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"sync"
	"unicode/utf8"

	"airedale/internal/platform"
	"airedale/internal/repairsandbox"
)

type binding struct {
	Scope                                   Scope
	Target                                  Target
	TaskID, AttemptID, PatchID, PatchDigest string
}
type patch struct {
	binding
	Patch []byte
}
type evidence struct {
	binding
	ID, Kind, Digest string
	Data             []byte
}
type execution struct {
	binding
	diffSealed, reportSealed bool
}

type store struct {
	scope     Scope
	dir       string
	authorize func(context.Context, repairsandbox.Execution) error
	mu        sync.Mutex
	resolved  map[string]*execution
}

// New binds a Worker to one provisioned scope. The callback checks live
// authority on every use, including reads from a previous process.
func New(s Scope, authorize func(context.Context, repairsandbox.Execution) error) (repairsandbox.Objects, error) {
	dir, e := location(s)
	if e != nil || authorize == nil {
		return nil, denied
	}
	return &store{scope: s, dir: dir, authorize: authorize, resolved: make(map[string]*execution)}, nil
}

func digest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func matches(t Target, x repairsandbox.Execution) bool {
	return t.RepositoryID == x.RepositoryID && t.BaseCommit == x.Target.BaseCommit && t.BaseCommit == x.Request.BaseCommit && slices.Equal(t.AllowedPaths, x.Target.AllowedPaths) && slices.Equal(t.AllowedPaths, x.Request.AllowedPaths)
}

func (s *store) check(ctx context.Context, x repairsandbox.Execution) (Target, error) {
	if x.WorkspaceID != s.scope.WorkspaceID || !uuid.MatchString(x.TaskID) || !uuid.MatchString(x.Request.AttemptID) || ctx.Err() != nil {
		return Target{}, denied
	}
	dir, e := location(s.scope)
	if e != nil || dir != s.dir {
		return Target{}, denied
	}
	targets, e := ordered(ctx, dir, s.scope)
	if e != nil {
		return Target{}, denied
	}
	for _, t := range targets {
		if matches(t, x) && s.authorize(ctx, x) == nil && ctx.Err() == nil {
			return t, nil
		}
	}
	return Target{}, denied
}

func (s *store) Authorize(ctx context.Context, x repairsandbox.Execution) error {
	t, e := s.check(ctx, x)
	if e != nil {
		return e
	}
	_, e = export(ctx, s.dir+"/"+t.RepositoryID, t)
	return e
}

func (s *store) attempt(x repairsandbox.Execution) (string, error) {
	dir, e := location(s.scope)
	if e != nil || dir != s.dir || x.WorkspaceID != s.scope.WorkspaceID {
		return "", denied
	}
	for _, id := range []string{x.RepositoryID, x.TaskID, x.Request.AttemptID} {
		if !uuid.MatchString(id) {
			return "", denied
		}
		dir += "/" + id
		if !directory(dir, 0700) {
			return "", denied
		}
	}
	return dir, nil
}

func (s *store) load(dir string, x repairsandbox.Execution, t Target, id string) (patch, error) {
	var p patch
	if !uuid.MatchString(id) || decode(dir+"/"+id+".json", &p) != nil ||
		p.Scope != s.scope || !same(p.Target, t) || p.TaskID != x.TaskID || p.AttemptID != x.Request.AttemptID || p.PatchID != id ||
		len(p.Patch) == 0 || len(p.Patch) > limit || !utf8.Valid(p.Patch) || digest(p.Patch) != p.PatchDigest ||
		x.Request.PatchDigest != "" && x.Request.PatchDigest != p.PatchDigest {
		return patch{}, denied
	}
	return p, nil
}

func (s *store) Resolve(ctx context.Context, x repairsandbox.Execution, refs []string) (repairsandbox.Input, error) {
	var zero repairsandbox.Input
	if len(refs) != 1 {
		return zero, denied
	}
	t, e := s.check(ctx, x)
	if e != nil {
		return zero, e
	}
	dir, e := s.attempt(x)
	if e != nil {
		return zero, e
	}
	p, e := s.load(dir, x, t, refs[0])
	if e != nil {
		return zero, e
	}
	repo := s.dir + "/" + t.RepositoryID
	commit, e := export(ctx, repo, t)
	if e != nil || ctx.Err() != nil {
		return zero, denied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.resolved[dir]; exists {
		return zero, denied
	}
	s.resolved[dir] = &execution{binding: p.binding}
	return repairsandbox.Input{Base: repo + "/base", Commit: commit, Patch: p.Patch, PatchDigest: p.PatchDigest}, nil
}

// Seal is a write-only reconciliation step. A lease may have expired after
// Resolve. Only the original execution may retain its quarantined output.
func (s *store) Seal(ctx context.Context, x repairsandbox.Execution, kind string, data []byte) (string, error) {
	if ctx.Err() != nil || (kind != "diff" && kind != "report") || len(data) == 0 || len(data) > limit {
		return "", denied
	}
	dir, e := s.attempt(x)
	if e != nil {
		return "", e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.resolved[dir]
	if run == nil || !matches(run.Target, x) || run.PatchDigest != x.Request.PatchDigest ||
		kind == "diff" && run.diffSealed || kind == "report" && run.reportSealed {
		return "", denied
	}
	id := platform.NewID().String()
	raw, e := json.Marshal(evidence{binding: run.binding, ID: id, Kind: kind, Digest: digest(data), Data: data})
	if e != nil || len(raw) > 2*limit {
		return "", denied
	}
	f, e := os.OpenFile(dir+"/"+id+".evidence", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0400)
	if e != nil {
		return "", denied
	}
	_, e = f.Write(raw)
	if e == nil {
		e = f.Sync()
	}
	if f.Close() != nil || e != nil || ctx.Err() != nil {
		return "", denied
	}
	if kind == "diff" {
		run.diffSealed = true
	} else {
		run.reportSealed = true
	}
	return id, nil
}

// Read works after a Worker restart. Recheck the original patch and the
// current export as well as the live flow authorization. The caller compares
// the returned bytes with the digest in the independently stored proof.
func (s *store) Read(ctx context.Context, x repairsandbox.Execution, id string) ([]byte, error) {
	if !uuid.MatchString(id) {
		return nil, denied
	}
	t, e := s.check(ctx, x)
	if e != nil {
		return nil, e
	}
	dir, e := s.attempt(x)
	if e != nil {
		return nil, e
	}
	if _, e = export(ctx, s.dir+"/"+t.RepositoryID, t); e != nil {
		return nil, e
	}
	var v evidence
	if decode(dir+"/"+id+".evidence", &v) != nil || v.ID != id || v.Scope != s.scope || !same(v.Target, t) || v.TaskID != x.TaskID || v.AttemptID != x.Request.AttemptID ||
		(v.Kind != "diff" && v.Kind != "report") || len(v.Data) == 0 || len(v.Data) > limit || v.Digest != digest(v.Data) {
		return nil, denied
	}
	p, e := s.load(dir, x, t, v.PatchID)
	if e != nil || p.PatchDigest != v.PatchDigest || ctx.Err() != nil {
		return nil, denied
	}
	return v.Data, nil
}

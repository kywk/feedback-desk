// Package repairobjects seals repair artifacts on a dedicated worker.
// Callers authorize execution or review before accessing these objects.
package repairobjects

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"collie/internal/objectstore"
	"collie/internal/repair"
	"collie/internal/repairsandbox"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const limit = 2 << 20

type Store struct {
	scope        source.Scope
	root, bucket string
	remote       *objectstore.Store
}

func valid(id string) bool {
	u, e := uuid.Parse(id)
	return e == nil && u.Version() == 7 && u.Variant() == uuid.RFC4122 && u.String() == id
}

func owned(path string, mode os.FileMode) bool {
	f, e := os.Lstat(path)
	return e == nil && f.Mode() == mode && f.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) && (f.IsDir() || f.Sys().(*syscall.Stat_t).Nlink == 1)
}

func New(scope source.Scope, root string) (*Store, error) {
	real, e := filepath.EvalSymlinks(root)
	if e != nil || !filepath.IsAbs(root) || real != root || !owned(root, os.ModeDir|0700) || scope.Pool == nil || !valid(scope.Org) || !valid(scope.Workspace) || !valid(scope.User) {
		return nil, repair.ErrStopped
	}
	remote, err := objectstore.Open(objectstore.Artifacts)
	if err != nil {
		return nil, repair.ErrStopped
	}
	bucket := "repair-local"
	if remote != nil {
		bucket = objectstore.Artifacts
	}
	return &Store{scope: scope, root: root, bucket: bucket, remote: remote}, nil
}

func read(ctx context.Context, path string) ([]byte, error) {
	if ctx.Err() != nil || !owned(path, 0400) {
		return nil, repair.ErrStopped
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || len(b) == 0 || len(b) > limit || ctx.Err() != nil {
		return nil, repair.ErrStopped
	}
	return b, nil
}

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

var oid = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

func (s *Store) accepts(x repair.Execution) bool {
	return x.WorkspaceID == s.scope.Workspace && valid(x.Target.RepositoryID) && valid(x.TaskID) && valid(x.RepairID) && valid(x.Request.AttemptID) && oid.MatchString(x.Target.BaseCommit) && x.Request.BaseCommit == x.Target.BaseCommit
}

// Binding is written by the trusted importer alongside the immutable patch.
// Attempts may reuse the same RD input, never another task's input.
func Binding(org string, x repair.Execution, refs []string, patch []byte) []byte {
	b, _ := json.Marshal([]any{org, x.WorkspaceID, x.Target.RepositoryID, x.Target.BaseCommit, x.RepairID, x.TaskID, refs, digest(patch)})
	return b
}

func (s *Store) Resolve(ctx context.Context, x repair.Execution, refs []string) (repairsandbox.Input, error) {
	var zero repairsandbox.Input
	if !s.accepts(x) || len(refs) == 0 {
		return zero, repair.ErrStopped
	}
	dir := filepath.Join(s.root, "input-"+x.TaskID)
	if !owned(dir, os.ModeDir|0500) {
		return zero, repair.ErrStopped
	}
	patch, e := read(ctx, dir+"/patch")
	if e != nil {
		return zero, e
	}
	binding, e := read(ctx, dir+"/binding")
	if e != nil || !bytes.Equal(binding, Binding(s.scope.Org, x, refs, patch)) {
		return zero, repair.ErrStopped
	}
	commit, e := read(ctx, dir+"/commit")
	if e != nil {
		return zero, e
	}
	return repairsandbox.Input{Base: dir + "/base", Commit: commit, Patch: patch, PatchDigest: digest(patch)}, nil
}

func (s *Store) key(x repair.Execution, kind string) string {
	return filepath.Join(s.scope.Org, x.WorkspaceID, x.Target.RepositoryID, x.Target.BaseCommit, x.RepairID, x.TaskID, x.Request.AttemptID, kind)
}

func (s *Store) Seal(ctx context.Context, x repair.Execution, kind string, b []byte) (string, error) {
	if !s.accepts(x) || ctx.Err() != nil || kind != "diff" && kind != "report" || len(b) == 0 || len(b) > limit {
		return "", repair.ErrStopped
	}
	u, e := uuid.NewV7()
	if e != nil {
		return "", e
	}
	id := u.String()
	if s.remote != nil {
		if s.remote.Put(ctx, s.key(x, kind), b, digest(b)) != nil {
			return "", repair.ErrStopped
		}
	} else {
		f, e := os.OpenFile(filepath.Join(s.root, id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0400)
		if e != nil {
			return "", e
		}
		if _, e = f.Write(b); e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil || closeErr != nil {
			return "", repair.ErrStopped
		}
	}
	// Never overwrite or unlink on ambiguous commit. Retain for reconciliation.
	e = s.scope.Within(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into objects(id,organization_id,workspace_id,bucket,object_key,digest,mime,filename,bytes,state)
 values($1,scope_id('app.organization_id'),scope_id('app.workspace_id'),$2,$3,$4,'text/plain',$5,$6,'available')`, id, s.bucket, s.key(x, kind), digest(b), kind, len(b))
		return err
	})
	if e != nil {
		return "", e
	}
	return id, nil
}

func (s *Store) Read(ctx context.Context, x repair.Execution, id string) ([]byte, error) {
	return s.readObject(ctx, x, id, "")
}

func (s *Store) readObject(ctx context.Context, x repair.Execution, id, expected string) ([]byte, error) {
	if !s.accepts(x) || !valid(id) || ctx.Err() != nil {
		return nil, repair.ErrStopped
	}
	var key, kind, want string
	var size int64
	e := s.scope.Within(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select object_key,filename,digest,bytes from objects
 where id=$1 and bucket=$2 and state='available' and deleted_at is null
 and (expires_at is null or expires_at>clock_timestamp())`, id, s.bucket).Scan(&key, &kind, &want, &size)
	})
	if e != nil || kind != "diff" && kind != "report" || expected != "" && kind != expected || key != s.key(x, kind) {
		return nil, repair.ErrStopped
	}
	if s.remote != nil {
		return s.remote.Read(ctx, key, size, want)
	}
	b, e := read(ctx, filepath.Join(s.root, id))
	if e != nil || int64(len(b)) != size || digest(b) != want {
		return nil, repair.ErrStopped
	}
	return b, nil
}

func (s *Store) InScope(org, workspace, user string) bool {
	return s.scope.Org == org && s.scope.Workspace == workspace && s.scope.User == user
}

var sourceFile = regexp.MustCompile(`^[a-z][a-z0-9_]*\.go$`)

// Snapshot reads the original immutable base and the supervisor's sealed
// diff. The Git builder verifies the full tree, parent and resulting diff.
func (s *Store) Snapshot(ctx context.Context, p repair.Passed) ([]byte, map[string][]byte, []byte, error) {
	fail := func() ([]byte, map[string][]byte, []byte, error) { return nil, nil, nil, repair.ErrStopped }
	x := p.Execution
	if !s.accepts(x) || p.Output.AttemptID != x.Request.AttemptID || p.Output.BaseCommit != x.Target.BaseCommit || p.Output.Status != "passed" || !p.Output.Reclaimed {
		return fail()
	}
	diff, err := s.readObject(ctx, x, p.DiffID, "diff")
	if err != nil || digest(diff) != p.Output.DiffDigest {
		return fail()
	}
	report, err := s.readObject(ctx, x, p.ReportID, "report")
	if err != nil || digest(report) != p.Output.ReportDigest {
		return fail()
	}
	dir := filepath.Join(s.root, "input-"+x.TaskID)
	for _, d := range []string{dir, dir + "/base", dir + "/base/src"} {
		if !owned(d, os.ModeDir|0500) {
			return fail()
		}
	}
	commit, err := read(ctx, dir+"/commit")
	if err != nil {
		return fail()
	}
	top, err := os.ReadDir(dir + "/base")
	if err != nil || len(top) != 1 || top[0].Name() != "src" {
		return fail()
	}
	entries, err := os.ReadDir(dir + "/base/src")
	if err != nil || len(entries) > 128 {
		return fail()
	}
	files := make(map[string][]byte, len(entries))
	size := 0
	for _, entry := range entries {
		if !sourceFile.MatchString(entry.Name()) {
			return fail()
		}
		name := "src/" + entry.Name()
		data, err := read(ctx, dir+"/base/"+name)
		size += len(data)
		if err != nil || size > limit {
			return fail()
		}
		files[name] = data
	}
	return commit, files, diff, nil
}

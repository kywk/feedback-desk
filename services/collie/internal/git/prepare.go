// Package git delivers one approved repair to one GitLab project.
package git

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"collie/internal/repair"
)

var ErrStopped = errors.New("git delivery stopped")
var (
	id      = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	oid     = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")
	digest  = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	source  = regexp.MustCompile("^src/[a-z][a-z0-9_]*[.]go$")
	segment = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9._-]*$")
)

type Binding struct {
	OrganizationID, WorkspaceID, SubjectID, RepositoryID, OperationID string
	Origin, ProjectPath, BaseBranch                                   string
	ProjectID                                                         int64
}
type Snapshot struct {
	Commit, Diff []byte
	Files        map[string][]byte // full base, keyed by src/<name>.go
}

// Gate must revalidate the binding and evidence at every step. Push must
// atomically consume the durable first-create grant for this exact lookup.
type Gate func(context.Context, Binding, repair.Execution, repair.Output, repair.Lookup, Step) error
type Step string

const (
	Commit Step = "commit"
	Push   Step = "push"
	MR     Step = "mr"
	Read   Step = "read"
)

type Delivery struct {
	b        Binding
	e        repair.Execution
	o        repair.Output
	token    string
	roots    *x509.CertPool
	gate     Gate
	session  *repair.GitSession
	snapshot func(context.Context) (Snapshot, error)
	mu       sync.Mutex
	prepared repair.Lookup
	pack     []byte
	used     bool
}

var _ repair.Git = (*Delivery)(nil)

func safeName(s string) bool {
	for _, p := range strings.Split(s, "/") {
		if !segment.MatchString(p) || strings.Contains(p, "..") || strings.HasSuffix(p, ".") || strings.HasSuffix(p, ".lock") {
			return false
		}
	}
	return true
}

func validScope(patterns []string) bool {
	partName := regexp.MustCompile("^[a-zA-Z0-9_.*-]+$")
	if len(patterns) == 0 {
		return false
	}
	for _, p := range patterns {
		parts := strings.Split(p, "/")
		if len(parts) > 64 {
			return false
		}
		for _, part := range parts {
			if !partName.MatchString(part) || part == "." || part == ".." || strings.EqualFold(part, ".git") || strings.Contains(part, "**") && part != "**" {
				return false
			}
		}
	}
	return true
}

// New binds a single operation to trusted worker configuration. For read-only
// recovery supply the original binding and evidence with a nil snapshot.
func New(b Binding, e repair.Execution, o repair.Output, token string, roots *x509.CertPool, gate Gate, snapshot func(context.Context) (Snapshot, error)) (*Delivery, error) {
	for _, v := range []string{b.OrganizationID, b.WorkspaceID, b.SubjectID, b.RepositoryID, b.OperationID, e.VersionID, e.TargetID, e.RepairID, e.PlanID, e.ApprovalID, o.AttemptID} {
		if !id.MatchString(v) {
			return nil, ErrStopped
		}
	}
	u, err := url.Parse(b.Origin)
	r := e.Request
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || b.Origin != "https://"+u.Host ||
		b.ProjectID <= 0 || !safeName(b.ProjectPath) || !strings.Contains(b.ProjectPath, "/") ||
		!safeName(b.BaseBranch) || strings.HasPrefix(b.BaseBranch, "repair/") ||
		b.WorkspaceID != e.WorkspaceID || b.RepositoryID != e.Target.RepositoryID ||
		b.BaseBranch != e.BaseBranch || strings.TrimSpace(token) == "" || gate == nil {
		return nil, ErrStopped
	}
	if !digest.MatchString(e.PlanDigest) || !digest.MatchString(o.DiffDigest) || !digest.MatchString(o.ReportDigest) ||
		!oid.MatchString(o.BaseCommit) || o.BaseCommit != e.Target.BaseCommit || o.BaseCommit != r.BaseCommit ||
		!slices.Contains([]string{"R1", "R2", "R3"}, e.Risk) || o.Status != "passed" || !o.Reclaimed ||
		o.Version != "1" || r.Version != "1" || r.AttemptID != o.AttemptID || len(o.ChangedPaths) == 0 ||
		len(r.Checks) == 0 || !slices.Equal(r.Checks, o.PassedChecks) ||
		!validScope(r.AllowedPaths) || !slices.Equal(r.AllowedPaths, e.Target.AllowedPaths) {
		return nil, ErrStopped
	}
	for i, name := range o.ChangedPaths {
		if !allowed(r.AllowedPaths, name) || i > 0 && name <= o.ChangedPaths[i-1] {
			return nil, ErrStopped
		}
	}
	e.Target.AllowedPaths = slices.Clone(e.Target.AllowedPaths)
	e.Request.AllowedPaths = slices.Clone(r.AllowedPaths)
	e.Request.Checks = slices.Clone(r.Checks)
	o.ChangedPaths = slices.Clone(o.ChangedPaths)
	o.PassedChecks = slices.Clone(o.PassedChecks)
	return &Delivery{b: b, e: e, o: o, token: token, roots: roots, gate: gate, snapshot: snapshot}, nil
}

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }
func (d *Delivery) intent(commit string) repair.Lookup {
	l := repair.Lookup{OperationID: d.b.OperationID, RepositoryID: d.b.RepositoryID, BaseBranch: d.b.BaseBranch, Branch: "repair/" + d.e.RepairID, BaseCommit: d.o.BaseCommit, Commit: commit}
	if d.session != nil {
		intent, err := d.session.Intent(l)
		if err != nil {
			return repair.Lookup{}
		}
		return intent
	}
	raw, _ := json.Marshal([]any{"R8/1", d.b, d.e.VersionID, d.e.PlanDigest, d.e.TargetID, d.e.Target, d.e.RepairID, d.e.ApprovalID, d.o, l})
	l.RequestDigest = hash(raw)
	return l
}

func (d *Delivery) check(ctx context.Context, l repair.Lookup, s Step) bool {
	return ctx.Err() == nil && d.gate(ctx, d.b, d.e, d.o, l, s) == nil && ctx.Err() == nil
}

func allowed(patterns []string, name string) bool {
	if !source.MatchString(name) || strings.HasSuffix(name, "_test.go") {
		return false
	}
	for _, p := range patterns {
		pos := [3]bool{true}
		for _, part := range strings.Split(p, "/") {
			if part == "**" {
				pos[1] = pos[1] || pos[0]
				pos[2] = pos[2] || pos[1]
				continue
			}
			a, _ := path.Match(part, "src")
			b, _ := path.Match(part, path.Base(name))
			pos = [3]bool{false, pos[0] && a, pos[1] && b}
		}
		if pos[2] {
			return true
		}
	}
	return false
}

func (d *Delivery) Prepare(ctx context.Context, e repair.Execution, o repair.Output) (repair.Lookup, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var zero repair.Lookup
	if d.used || d.snapshot == nil || !reflect.DeepEqual(e, d.e) || !reflect.DeepEqual(o, d.o) || !d.check(ctx, zero, Commit) {
		return zero, ErrStopped
	}
	if d.pack != nil {
		return d.prepared, nil
	}
	s, err := d.snapshot(ctx)
	if err != nil || len(s.Files) > 128 || len(s.Diff) > 2<<20 || len(s.Commit) > 2<<20 || hash(s.Diff) != o.DiffDigest {
		return zero, ErrStopped
	}
	dir, err := os.MkdirTemp("", "collie-git-")
	if err != nil {
		return zero, ErrStopped
	}
	l, pack, err := d.build(ctx, dir, s)
	if os.RemoveAll(dir) != nil || err != nil || ctx.Err() != nil {
		return zero, ErrStopped
	}
	d.prepared, d.pack = l, pack
	return l, nil
}

func run(ctx context.Context, dir string, in []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=", "GIT_AUTHOR_NAME=Collie", "GIT_COMMITTER_NAME=Collie", "GIT_AUTHOR_EMAIL=collie@example.invalid", "GIT_COMMITTER_EMAIL=collie@example.invalid"}
	cmd.Stdin = bytes.NewReader(in)
	return cmd.Output()
}

func (d *Delivery) build(ctx context.Context, dir string, s Snapshot) (repair.Lookup, []byte, error) {
	var zero repair.Lookup
	base := d.o.BaseCommit
	format := "sha1"
	if len(base) == 64 {
		format = "sha256"
	}
	git := func(in []byte, args ...string) string {
		raw, err := run(ctx, dir, in, args...)
		if err != nil {
			return ""
		}
		return strings.TrimSuffix(string(raw), "\n")
	}
	if _, err := run(ctx, dir, nil, "init", "--bare", "--template=", "--object-format="+format, "."); err != nil || git(s.Commit, "hash-object", "-w", "-t", "commit", "--stdin") != base {
		return zero, nil, ErrStopped
	}
	size := 0
	for name, content := range s.Files {
		size += len(content)
		if size > 2<<20 || !source.MatchString(name) {
			return zero, nil, ErrStopped
		}
		blob := git(content, "hash-object", "-w", "--stdin")
		if _, err := run(ctx, dir, nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+name); err != nil {
			return zero, nil, ErrStopped
		}
	}
	tree := git(nil, "write-tree")
	if !oid.MatchString(tree) || !bytes.HasPrefix(s.Commit, []byte("tree "+tree+"\n")) {
		return zero, nil, ErrStopped
	}
	if _, err := run(ctx, dir, s.Diff, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
		return zero, nil, ErrStopped
	}
	names := strings.Split(git(nil, "diff", "--cached", "--no-renames", "--name-only", base, "--"), "\n")
	if !slices.Equal(names, d.o.ChangedPaths) {
		return zero, nil, ErrStopped
	}

	for _, line := range strings.Split(git(nil, "ls-files", "--stage"), "\n") {
		if !strings.HasPrefix(line, "100644 ") {
			return zero, nil, ErrStopped
		}
	}
	next := git(nil, "write-tree")
	if !oid.MatchString(next) || next == tree || !d.check(ctx, zero, Commit) {
		return zero, nil, ErrStopped
	}
	commit := git(nil, "commit-tree", next, "-p", base, "-m", "Repair "+d.e.RepairID)
	diff, err := run(ctx, dir, nil, "diff", "--no-renames", "--full-index", base, commit, "--")
	if err != nil || !bytes.Equal(diff, s.Diff) || !oid.MatchString(commit) {
		return zero, nil, ErrStopped
	}
	// Stop traversal at the verified snapshot. Never load the original object store.
	if os.WriteFile(dir+"/shallow", []byte(base+"\n"), 0600) != nil {
		return zero, nil, ErrStopped
	}
	pack, err := run(ctx, dir, []byte(commit+"\n^"+base+"\n"), "pack-objects", "--stdout", "--revs")
	return d.intent(commit), pack, err
}

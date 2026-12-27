// Package repairsandbox connects an authorized worker to repair-runner.
package repairsandbox

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const limit = 2 << 20

var (
	denied = errors.New("repair sandbox: invalid or unconfirmed evidence")
	uuid7  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	oid    = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)
	source = regexp.MustCompile(`^src/[a-z][a-z0-9_]*\.go$`)
	checks = []string{"unit", "regression"}
)

// Input is resolved locally from the authenticated RD result. Base is a
// complete, private export containing only src/, never a checkout.
type Input struct {
	Base          string
	Commit, Patch []byte
	PatchDigest   string
}

type Objects interface {
	Authorize(context.Context, Execution) error
	Resolve(context.Context, Execution, []string) (Input, error)
	Seal(context.Context, Execution, string, []byte) (string, error)
	Read(context.Context, Execution, string) ([]byte, error)
}

type Adapter struct {
	root, binary, binaryDigest string
	objects                    Objects
	idle                       func(context.Context, string) bool
	invoke                     func(context.Context, *attempt, []byte) (Output, error)
	mu                         sync.Mutex
	active                     *attempt
}

type attempt struct {
	x             Execution
	dir, original string
	files         map[string][]byte
	tests         map[string]bool
	diff          []byte
	paths         []string
	cancel        context.CancelFunc
	done          chan struct{}
	out           Output
	err           error
	inspecting    bool
}

// The node supplies a canonical root. No path component may redirect scratch
// files through a symlink, even when the leaf itself has private permissions.
func privateRoot(root string) bool {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(root)
	return err == nil && resolved == root && directory(root, 0700)
}

func New(root, binary, binaryDigest string, objects Objects) (*Adapter, error) {
	if !trusted(binary, binaryDigest) || !privateRoot(root) || objects == nil {
		return nil, denied
	}
	a := &Adapter{root: root, binary: binary, binaryDigest: binaryDigest, objects: objects, idle: empty}
	a.invoke = a.process
	return a, nil
}
func trusted(binary, want string) bool {
	info, e := os.Lstat(binary)
	if e != nil || !filepath.IsAbs(binary) || !info.Mode().IsRegular() || info.Mode()&(os.ModeSetuid|os.ModeSetgid|0122) != 0100 || !sha.MatchString(want) {
		return false
	}
	b, e := os.ReadFile(binary)
	return e == nil && digest(b) == want
}

func digest(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func directory(p string, mode os.FileMode) bool {
	s, e := os.Lstat(p)
	return e == nil && s.Mode() == os.ModeDir|mode && s.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}
func read(p string) ([]byte, error) {
	s, e := os.Lstat(p)
	if e != nil || s.Mode() != 0400 || s.Size() > limit || s.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, denied
	}
	return os.ReadFile(p)
}
func base(dir string) (map[string][]byte, error) {
	if !directory(dir, 0500) || !directory(dir+"/src", 0500) {
		return nil, denied
	}
	top, e := os.ReadDir(dir)
	if e != nil || len(top) != 1 || top[0].Name() != "src" {
		return nil, denied
	}
	entries, e := os.ReadDir(dir + "/src")
	if e != nil || len(entries) > 128 {
		return nil, denied
	}
	m := map[string][]byte{}
	size := 0
	for _, entry := range entries {
		name := "src/" + entry.Name()
		if !source.MatchString(name) {
			return nil, denied
		}
		b, e := read(dir + "/" + name)
		size += len(b)
		if e != nil || size > limit {
			return nil, denied
		}
		m[name] = b
	}
	return m, nil
}

func unique(ss []string) bool {
	seen := map[string]bool{}
	for _, s := range ss {
		if strings.TrimSpace(s) == "" || seen[s] || !utf8.ValidString(s) {
			return false
		}
		seen[s] = true
	}
	return len(ss) > 0
}

func (a *Adapter) stage(ctx context.Context, x Execution, refs []string) (string, []string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	r := x.Request
	ctx, cancel := context.WithDeadline(ctx, r.Deadline)
	defer cancel()
	remaining := time.Until(r.Deadline)
	if a.active != nil || !privateRoot(a.root) || ctx.Err() != nil || strings.TrimSpace(x.WorkspaceID) == "" || strings.TrimSpace(x.RepositoryID) == "" || strings.TrimSpace(x.TaskID) == "" || !unique(refs) || !slices.Contains([]string{"R1", "R2", "R3"}, x.Risk) ||
		r.Version != "1" || !uuid7.MatchString(r.AttemptID) || !oid.MatchString(r.BaseCommit) || r.BaseCommit != x.Target.BaseCommit ||
		!slices.Equal(r.AllowedPaths, x.Target.AllowedPaths) || !unique(r.AllowedPaths) || r.Network != "none" || r.Number < 1 || r.Number > 3 ||
		remaining <= 0 || remaining > 30*time.Minute || r.Deadline.Location() != time.UTC || r.PatchDigest != "" || r.Checks != nil {
		return "", nil, denied
	}
	for _, name := range r.AllowedPaths {
		if !source.MatchString(name) || strings.HasSuffix(name, "_test.go") {
			return "", nil, denied
		}
	}
	if a.objects.Authorize(ctx, x) != nil {
		return "", nil, denied
	}
	input, e := a.objects.Resolve(ctx, x, slices.Clone(refs))
	if e != nil || !filepath.IsAbs(input.Base) || len(input.Commit) == 0 || len(input.Commit) > limit || len(input.Patch) == 0 || len(input.Patch) > limit || !utf8.Valid(input.Patch) || bytes.Contains(input.Patch, []byte("GIT binary patch")) || digest(input.Patch) != input.PatchDigest {
		return "", nil, denied
	}
	files, e := base(input.Base)
	if e != nil {
		return "", nil, denied
	}
	x.Request.AllowedPaths = slices.Clone(r.AllowedPaths)
	x.Target.AllowedPaths = slices.Clone(x.Target.AllowedPaths)
	x.Request.PatchDigest = input.PatchDigest
	x.Request.Checks = slices.Clone(checks)
	data, e := json.Marshal(x.Request)
	if e != nil || len(data) > 65536 {
		return "", nil, denied
	}
	t := &attempt{x: x, dir: a.root + "/" + r.AttemptID, original: input.Base, files: files, tests: map[string]bool{}}
	for _, sub := range []string{"", "/base", "/base/src", "/out"} {
		if os.Mkdir(t.dir+sub, 0700) != nil {
			return "", nil, denied
		}
	}
	for name, b := range files {
		if os.WriteFile(t.dir+"/base/"+name, b, 0400) != nil {
			return "", nil, denied
		}
	}
	files["commit"] = bytes.Clone(input.Commit)
	files["patch"] = bytes.Clone(input.Patch)
	if os.WriteFile(t.dir+"/commit", input.Commit, 0400) != nil || os.WriteFile(t.dir+"/patch", input.Patch, 0400) != nil ||
		os.Chmod(t.dir+"/base/src", 0500) != nil || os.Chmod(t.dir+"/base", 0500) != nil || !t.prepare(ctx) || ctx.Err() != nil {
		return "", nil, denied
	}
	a.active = t
	return input.PatchDigest, slices.Clone(checks), nil
}

func (t *attempt) intact() bool {
	if !directory(t.dir, 0700) || !directory(t.dir+"/out", 0700) {
		return false
	}
	for _, d := range []string{t.original, t.dir + "/base"} {
		m, e := base(d)
		if e != nil {
			return false
		}
		for _, n := range []string{"commit", "patch"} {
			b, e := read(t.dir + "/" + n)
			if e != nil {
				return false
			}
			m[n] = b
		}
		if !reflect.DeepEqual(m, t.files) {
			return false
		}
	}
	return true
}

// Reconstruct the Git tree and expected canonical diff independently. Never
// check out or execute a patch on the host.
func (t *attempt) prepare(ctx context.Context) (ok bool) {
	dir, e := os.MkdirTemp(t.dir, "index-")
	if e != nil {
		return false
	}
	defer func() {
		if os.RemoveAll(dir) != nil {
			ok = false
		}
	}()
	git := func(in []byte, args ...string) []byte {
		cmd := exec.CommandContext(ctx, "/usr/bin/git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL="}
		cmd.Stdin = bytes.NewReader(in)
		b, e := cmd.Output()
		if e != nil {
			return nil
		}
		if b == nil {
			return []byte{}
		}
		return b
	}
	format := "sha1"
	if len(t.x.Request.BaseCommit) == 64 {
		format = "sha256"
	}
	if len(git(nil, "init", "--bare", "--template=", "--object-format="+format, ".")) == 0 ||
		string(git(t.files["commit"], "hash-object", "-t", "commit", "--stdin")) != t.x.Request.BaseCommit+"\n" {
		return false
	}
	for name, b := range t.files {
		if !strings.HasPrefix(name, "src/") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") {
			f, e := parser.ParseFile(token.NewFileSet(), name, b, parser.SkipObjectResolution)
			if e != nil || f.Name.Name != "src" {
				return false
			}
			for _, decl := range f.Decls {
				if fn, yes := decl.(*ast.FuncDecl); yes && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
					if fn.Name.Name == "TestMain" || t.tests[fn.Name.Name] {
						return false
					}
					t.tests[fn.Name.Name] = true
				}
			}
		}
		blob := strings.TrimSpace(string(git(b, "hash-object", "-w", "--stdin")))
		if !oid.MatchString(blob) {
			return false
		}
		// update-index and apply are silent on success.
		if git(nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+name) == nil {
			return false
		}
	}
	tree := strings.TrimSpace(string(git(nil, "write-tree")))
	if !oid.MatchString(tree) || !bytes.HasPrefix(t.files["commit"], []byte("tree "+tree+"\n")) ||
		git(t.files["patch"], "apply", "--cached", "--whitespace=nowarn", "-") == nil {
		return false
	}
	names := git(nil, "diff", "--cached", "--no-renames", "--name-only", tree, "--")
	t.paths = strings.Split(strings.TrimSuffix(string(names), "\n"), "\n")
	for _, name := range t.paths {
		if t.files[name] == nil || !slices.Contains(t.x.Request.AllowedPaths, name) || !product(name, git(nil, "show", ":"+name)) {
			return false
		}
	}
	index := git(nil, "ls-files", "--stage")
	if len(index) == 0 {
		return false
	}
	for line := range bytes.Lines(index) {
		if !bytes.HasPrefix(line, []byte("100644 ")) {
			return false
		}
	}
	t.diff = git(nil, "diff", "--cached", "--no-renames", "--full-index", tree, "--")
	return len(t.diff) > 0 && len(t.diff) <= limit && t.tests["TestRegression"] && len(t.tests) > 1
}

// Only pure function declarations can enter the fixed test harness.
func product(name string, b []byte) bool {
	if bytes.Contains(b, []byte("//go:")) || bytes.Contains(b, []byte("+build")) {
		return false
	}
	f, err := parser.ParseFile(token.NewFileSet(), name, b, parser.SkipObjectResolution)
	if err != nil || f.Name.Name != "src" || len(f.Decls) == 0 {
		return false
	}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Body == nil || fn.Recv != nil || types.Universe.Lookup(fn.Name.Name) != nil || fn.Name.Name == "init" || strings.HasPrefix(fn.Name.Name, "Test") {
			return false
		}
	}
	return true
}

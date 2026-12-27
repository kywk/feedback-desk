package main

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

const limit = 2 << 20

type snapshot struct {
	files map[string][]byte
	paths []string
	diff  []byte
	tests []string
}

func directory(p string, mode os.FileMode) bool {
	s, e := os.Lstat(p)
	return e == nil && s.Mode() == os.ModeDir|mode && s.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}
func input(p string) []byte {
	s, e := os.Lstat(p)
	if e != nil || !s.Mode().IsRegular() || s.Mode().Perm()&0333 != 0 || s.Size() > limit || s.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil
	}
	return b
}
func validPatterns(patterns []string) bool {
	for _, p := range patterns {
		parts := strings.Split(p, "/")
		if len(parts) > 64 {
			return false
		}
		for _, part := range parts {
			if !match(`^[A-Za-z0-9_.*-]+$`, part) || part == "." || part == ".." || strings.EqualFold(part, ".git") || (strings.Contains(part, "**") && part != "**") {
				return false
			}
		}
	}
	return true
}

// This profile accepts exactly two components, src/<file>.
func allowed(patterns []string, name string) bool {
	if strings.HasSuffix(name, "_test.go") {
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

func prepare(ctx context.Context, tmp, dir string, r Request) (snapshot, bool) {
	s := snapshot{files: map[string][]byte{}}
	patch, commit := input(dir+"/patch"), input(dir+"/commit")
	if len(commit) == 0 || !directory(dir+"/base", 0500) || !directory(dir+"/base/src", 0500) || len(patch) == 0 || digest(patch) != r.PatchDigest || bytes.Contains(patch, []byte("GIT binary patch")) || !utf8.Valid(patch) {
		return s, false
	}
	git := func(data []byte, args ...string) ([]byte, bool) {
		cmd := exec.CommandContext(ctx, "/usr/bin/git", args...)
		cmd.Dir = tmp
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + tmp, "TMPDIR=" + tmp, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=", "GIT_NO_REPLACE_OBJECTS=1"}
		cmd.Stdin = bytes.NewReader(data)
		b, e := cmd.Output()
		return b, e == nil
	}
	format := "sha1"
	if len(r.BaseCommit) == 64 {
		format = "sha256"
	}
	if _, ok := git(nil, "init", "--bare", "--template=", "--object-format="+format, "."); !ok {
		return s, false
	}
	oid, ok := git(commit, "hash-object", "-t", "commit", "--stdin")
	if !ok || string(oid) != r.BaseCommit+"\n" {
		return s, false
	}
	top, e := os.ReadDir(dir + "/base")
	if e != nil || len(top) != 1 {
		return s, false
	}
	entries, e := os.ReadDir(dir + "/base/src")
	if e != nil || len(entries) > 128 {
		return s, false
	}
	size := 0
	for _, entry := range entries {
		if !sourceName(entry.Name()) {
			return s, false
		}
		b := input(dir + "/base/src/" + entry.Name())
		size += len(b)
		if b == nil || size > limit {
			return s, false
		}
		blob, ok := git(b, "hash-object", "-w", "--stdin")
		if !ok {
			return s, false
		}
		if _, ok = git(nil, "update-index", "--add", "--cacheinfo", "100644,"+strings.TrimSpace(string(blob))+",src/"+entry.Name()); !ok {
			return s, false
		}
	}
	tree, ok := git(nil, "write-tree")
	if !ok || !bytes.HasPrefix(commit, append([]byte("tree "), tree...)) {
		return s, false
	}
	if _, ok = git(patch, "apply", "--cached", "--whitespace=nowarn", "-"); !ok {
		return s, false
	}
	base := strings.TrimSpace(string(tree))
	names, ok := git(nil, "diff", "--cached", "--no-renames", "--name-only", base, "--")
	if !ok || len(names) == 0 {
		return s, false
	}
	s.paths = strings.Split(strings.TrimSuffix(string(names), "\n"), "\n")
	for _, name := range s.paths {
		if !sourceName(path.Base(name)) || name != "src/"+path.Base(name) || !allowed(r.AllowedPaths, name) {
			return s, false
		}
	}
	s.diff, ok = git(nil, "diff", "--cached", "--no-renames", "--full-index", base, "--")
	if !ok || len(s.diff) == 0 || len(s.diff) > limit {
		return s, false
	}
	index, ok := git(nil, "ls-files", "--stage")
	if !ok || bytes.Count(index, []byte("\n")) > 128 {
		return s, false
	}
	size = 0
	for _, line := range strings.Split(strings.TrimSuffix(string(index), "\n"), "\n") {
		f := strings.Fields(line)
		if len(f) != 4 || f[0] != "100644" || f[2] != "0" || !sourceName(path.Base(f[3])) || f[3] != "src/"+path.Base(f[3]) {
			return s, false
		}
		b, ok := git(nil, "cat-file", "blob", f[1])
		size += len(b)
		if !ok || size > limit || !s.validate(f[3], b) {
			return s, false
		}
		s.files[f[3]] = b
	}
	return s, slices.Contains(s.tests, "TestRegression") && len(s.tests) > 1 && unique(s.tests)
}

func sourceName(name string) bool { return match(`^[a-z][a-z0-9_]*\.go$`, name) }

// Limit candidate code to pure Go functions. No init hooks, process control,
// compiler directives, mutable package globals or access to the test harness.
func (s *snapshot) validate(name string, b []byte) bool {
	f, e := parser.ParseFile(token.NewFileSet(), name, b, parser.SkipObjectResolution)
	if e != nil || f.Name.Name != "src" {
		return false
	}
	if strings.HasSuffix(name, "_test.go") {
		for _, decl := range f.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") {
				if fn.Name.Name == "TestMain" {
					return false
				}
				s.tests = append(s.tests, fn.Name.Name)
			}
		}
		return true
	}
	if bytes.Contains(b, []byte("//go:")) || bytes.Contains(b, []byte("+build")) {
		return false
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || types.Universe.Lookup(fn.Name.Name) != nil || fn.Name.Name == "init" || strings.HasPrefix(fn.Name.Name, "Test") {
			return false
		}
	}
	return true
}

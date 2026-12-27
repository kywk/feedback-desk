// Package repairobjects reads node-provisioned Git exports and archives
// sandbox evidence. Paths never come from the model or a remote checkout.
package repairobjects

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"
)

type Scope struct{ OrganizationID, WorkspaceID, TicketID, InputRevision string }
type Target struct {
	RepositoryID, Branch, BaseCommit string
	AllowedPaths                     []string
	DeployOrder                      int
}
type manifest struct {
	Scope   Scope
	Targets []Target
}

const limit = 2 << 20

var (
	denied   = errors.New("repair objects: unavailable or invalid binding")
	uuid     = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	oid      = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")
	branch   = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$")
	fileName = regexp.MustCompile(`^src/[a-z][a-z0-9_]*\.go$`)
)

func validBranch(name string) bool {
	if !branch.MatchString(name) || name == "HEAD" || strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func directory(path string, perm os.FileMode) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode() == os.ModeDir|perm && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func location(s Scope) (string, error) {
	root := os.Getenv("AIREDALE_REPAIR_OBJECTS")
	if !filepath.IsAbs(root) || root == "/" || filepath.Clean(root) != root || !directory(root, 0700) ||
		!uuid.MatchString(s.OrganizationID) || !uuid.MatchString(s.WorkspaceID) || !uuid.MatchString(s.TicketID) || strings.TrimSpace(s.InputRevision) == "" || !utf8.ValidString(s.InputRevision) {
		return "", denied
	}
	resolved, e := filepath.EvalSymlinks(root)
	if e != nil || resolved != root {
		return "", denied
	}
	for _, id := range []string{s.OrganizationID, s.WorkspaceID, s.TicketID, fmt.Sprintf("%x", sha256.Sum256([]byte(s.InputRevision)))} {
		root = filepath.Join(root, id)
		if !directory(root, 0700) {
			return "", denied
		}
	}
	return root, nil
}

func read(path string, maxSize int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0400 || info.Size() > maxSize {
		return nil, denied
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Nlink != 1 || stat.Uid != uint32(os.Geteuid()) {
		return nil, denied
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, denied
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, denied
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil || int64(len(b)) != info.Size() {
		return nil, denied
	}
	return b, nil
}

func decode(path string, v any) error {
	b, e := read(path, 2*limit)
	if e != nil || !utf8.Valid(b) {
		return denied
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return denied
	}
	return nil
}

// Git object IDs include the type and size header. SHA-1 is used only for
// matching repositories using Git's original object format.
func gitID(kind string, data []byte, width int) []byte {
	h := sha256.New()
	if width == 40 {
		h = sha1.New()
	}
	fmt.Fprintf(h, "%s %d%c", kind, len(data), 0)
	h.Write(data)
	return h.Sum(nil)
}

// The complete export is a single src tree. Recompute it without invoking
// Git or reading repository configuration inside a Worker transaction.
func export(ctx context.Context, dir string, t Target) ([]byte, error) {
	if !directory(dir, 0700) || !directory(dir+"/base", 0500) || !directory(dir+"/base/src", 0500) {
		return nil, denied
	}
	commit, e := read(dir+"/commit", limit)
	width := len(t.BaseCommit)
	if e != nil || fmt.Sprintf("%x", gitID("commit", commit, width)) != t.BaseCommit {
		return nil, denied
	}
	top, e := os.ReadDir(dir + "/base")
	if e != nil || len(top) != 1 || top[0].Name() != "src" {
		return nil, denied
	}
	entries, e := os.ReadDir(dir + "/base/src")
	if e != nil || len(entries) > 128 || len(t.AllowedPaths) == 0 {
		return nil, denied
	}
	var tree bytes.Buffer
	remaining := int64(limit)
	available := map[string]bool{}
	for _, entry := range entries {
		name := "src/" + entry.Name()
		if ctx.Err() != nil || !fileName.MatchString(name) {
			return nil, denied
		}
		data, e := read(dir+"/base/"+name, remaining)
		if e != nil {
			return nil, denied
		}
		remaining -= int64(len(data))
		fmt.Fprintf(&tree, "100644 %s%c", entry.Name(), 0)
		tree.Write(gitID("blob", data, width))
		available[name] = !strings.HasSuffix(name, "_test.go")
	}
	for _, name := range t.AllowedPaths {
		if !available[name] {
			return nil, denied
		}
		delete(available, name)
	}
	root := append([]byte("40000 src\x00"), gitID("tree", tree.Bytes(), width)...)
	if !bytes.HasPrefix(commit, fmt.Appendf(nil, "tree %x\n", gitID("tree", root, width))) {
		return nil, denied
	}
	return commit, nil
}

// Targets re-observes every provisioned base in deployment order.
func Targets(ctx context.Context, s Scope) ([]Target, error) {
	dir, e := location(s)
	if e != nil {
		return nil, e
	}
	order, e := ordered(ctx, dir, s)
	if e != nil {
		return nil, e
	}
	for _, t := range order {
		if _, err := export(ctx, dir+"/"+t.RepositoryID, t); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func ordered(ctx context.Context, dir string, s Scope) ([]Target, error) {
	var m manifest
	if ctx.Err() != nil || decode(dir+"/targets.json", &m) != nil || m.Scope != s || len(m.Targets) == 0 {
		return nil, denied
	}
	order := make([]Target, len(m.Targets))
	seen := map[string]bool{}
	for _, t := range m.Targets {
		if !uuid.MatchString(t.RepositoryID) || seen[t.RepositoryID] || !validBranch(t.Branch) || !oid.MatchString(t.BaseCommit) || t.DeployOrder < 1 || t.DeployOrder > len(order) || order[t.DeployOrder-1].RepositoryID != "" {
			return nil, denied
		}
		seen[t.RepositoryID] = true
		order[t.DeployOrder-1] = t
	}
	return order, nil
}

func same(a, b Target) bool {
	return a.RepositoryID == b.RepositoryID && a.Branch == b.Branch && a.BaseCommit == b.BaseCommit && a.DeployOrder == b.DeployOrder && slices.Equal(a.AllowedPaths, b.AllowedPaths)
}

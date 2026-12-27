package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

func run(ctx context.Context, dir string, in []byte, args ...string) ([]byte, error) {
	return runDated(ctx, dir, in, "", args...)
}

func runDated(ctx context.Context, dir string, in []byte, operationID string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + dir, "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_ALLOW_PROTOCOL=", "GIT_AUTHOR_NAME=Airedale", "GIT_COMMITTER_NAME=Airedale", "GIT_AUTHOR_EMAIL=airedale@example.invalid", "GIT_COMMITTER_EMAIL=airedale@example.invalid"}
	// UUIDv7 fixes both Git timestamps across retries.
	if operationID != "" {
		millis, _ := strconv.ParseUint(strings.ReplaceAll(operationID[:13], "-", ""), 16, 48)
		date := fmt.Sprintf("@%d +0000", millis/1000)
		cmd.Env = append(cmd.Env, "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
	}
	cmd.Stdin = bytes.NewReader(in)
	return cmd.Output()
}

func (d *Delivery) build(ctx context.Context, dir string, s snapshotData) (Intent, []byte, error) {
	var zero Intent
	base := d.i.Target.BaseCommit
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
	if _, err := run(ctx, dir, s.Patch, "apply", "--cached", "--whitespace=nowarn", "-"); err != nil {
		return zero, nil, ErrStopped
	}
	names := strings.Split(git(nil, "diff", "--cached", "--no-renames", "--name-only", base, "--"), "\n")
	if !slices.Equal(names, d.i.ChangedPaths) {
		return zero, nil, ErrStopped
	}

	for _, line := range strings.Split(git(nil, "ls-files", "--stage"), "\n") {
		if !strings.HasPrefix(line, "100644 ") {
			return zero, nil, ErrStopped
		}
	}
	next := git(nil, "write-tree")
	if !oid.MatchString(next) || next == tree || !d.check(ctx, "read") {
		return zero, nil, ErrStopped
	}
	raw, err := runDated(ctx, dir, nil, d.i.OperationID, "commit-tree", next, "-p", base, "-m", "Repair "+d.i.OperationID)
	commit := strings.TrimSpace(string(raw))
	if err != nil || !oid.MatchString(commit) {
		return zero, nil, ErrStopped
	}
	diff, err := run(ctx, dir, nil, "diff", "--no-renames", "--full-index", base, commit, "--")
	if err != nil || !bytes.Equal(diff, s.Diff) {
		return zero, nil, ErrStopped
	}
	// Stop traversal at the verified snapshot. Never load the original object store.
	if os.WriteFile(dir+"/shallow", []byte(base+"\n"), 0600) != nil {
		return zero, nil, ErrStopped
	}
	pack, err := run(ctx, dir, []byte(commit+"\n^"+base+"\n"), "pack-objects", "--stdout", "--revs")
	return d.intent(commit), pack, err
}

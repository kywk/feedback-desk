package repairworker

import (
	"bytes"
	"context"
	"crypto/sha1"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"collie/internal/repair"
	"collie/internal/repairobjects"
	"collie/internal/source"
	"github.com/google/uuid"
)

func testSandbox(t *testing.T, scope source.Scope) {
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	must(e)
	must(os.Chmod(root, 0700))
	t.Cleanup(func() {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
			if e == nil && d.IsDir() {
				return os.Chmod(p, 0700)
			}
			return e
		})
	})
	bin, e := os.ReadFile(os.Getenv("T20_RUNNER"))
	must(e)
	must(os.WriteFile(root+"/repair-runner", bin, 0500))
	a, e := NewSandbox(scope, root)
	must(e)
	objects, e := repairobjects.New(scope, root)
	must(e)
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	x := repair.Execution{WorkspaceID: scope.Workspace, TaskID: id(), RepairID: id(), Risk: "R2"}
	x.Target.RepositoryID = id()
	x.Target.AllowedPaths = []string{"src/f.go"}
	dir := root + "/input-" + x.TaskID
	must(os.MkdirAll(dir+"/base/src", 0700))
	blob := func(kind string, b []byte) []byte {
		h := sha1.New()
		fmt.Fprintf(h, "%s %d%c", kind, len(b), 0)
		h.Write(b)
		return h.Sum(nil)
	}
	var tree []byte
	for _, f := range []struct{ name, body string }{
		{"f.go", "package src\nfunc F() int { return 0 }\n"},
		{"f_test.go", "package src\nimport \"testing\"\nfunc TestUnit(t *testing.T){if F()!=1{t.Fatal()}}\nfunc TestRegression(t *testing.T){if F()==0{t.Fatal()}}\n"},
	} {
		must(os.WriteFile(dir+"/base/src/"+f.name, []byte(f.body), 0400))
		tree = append(tree, []byte("100644 "+f.name+"\x00")...)
		tree = append(tree, blob("blob", []byte(f.body))...)
	}
	top := blob("tree", append([]byte("40000 src\x00"), blob("tree", tree)...))
	commit := fmt.Appendf(nil, "tree %x\nauthor Synthetic <test@example.invalid> 0 +0000\ncommitter Synthetic <test@example.invalid> 0 +0000\n\nfixture\n", top)
	x.Target.BaseCommit = fmt.Sprintf("%x", blob("commit", commit))
	patch := []byte("diff --git a/src/f.go b/src/f.go\n--- a/src/f.go\n+++ b/src/f.go\n@@ -1,2 +1,2 @@\n package src\n-func F() int { return 0 }\n+func F() int { return 1 }\n")
	refs := []string{"first", "second"}
	must(os.WriteFile(dir+"/commit", commit, 0400))
	must(os.WriteFile(dir+"/patch", patch, 0400))
	must(os.WriteFile(dir+"/binding", repairobjects.Binding(scope.Org, x, refs, patch), 0400))
	for _, d := range []string{"/base/src", "/base", ""} {
		must(os.Chmod(dir+d, 0500))
	}
	for i, status := range []string{"passed", "cancelled"} {
		x.Request = repair.Request{Version: "1", Number: i + 1, AttemptID: id(), BaseCommit: x.Target.BaseCommit, AllowedPaths: x.Target.AllowedPaths, Network: "none", Deadline: time.Now().UTC().Add(time.Minute)}
		if _, _, e := a.Stage(t.Context(), x, refs[:1]); e == nil {
			t.Fatal("partial references")
		}
		x.Request.PatchDigest, x.Request.Checks, e = a.Stage(t.Context(), x, refs)
		must(e)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		if status == "cancelled" {
			go func() {
				for ctx.Err() == nil {
					b, err := exec.CommandContext(ctx, "/usr/local/bin/docker", "--host=unix:///var/run/docker.sock", "--config="+root, "ps", "-q", "--filter", "ancestor=sha256:d1bc0f00c05a24cd683dedbfc646002be4721ad993f09ea3f3188e55c2bfe319").Output()
					if err == nil && len(b) > 0 {
						cancel()
						return
					}
					time.Sleep(100 * time.Millisecond)
				}
			}()
		}
		out, e := a.Run(ctx, x.Request)
		cancel()
		proof, inspectErr := a.Inspect(t.Context(), x)
		must(e)
		must(inspectErr)
		if out.Status != status || !proof.Reclaimed || !proof.OriginalIntact {
			t.Fatal(status, out.Status)
		}
		if status == "cancelled" {
			if proof.DiffID != "" || proof.ReportID != "" {
				t.Fatal("cancelled archive")
			}
			continue
		}
		for key, want := range map[string][]byte{proof.DiffID: proof.Diff, proof.ReportID: proof.Report} {
			b, e := objects.Read(t.Context(), x, key)
			must(e)
			if len(b) == 0 || !bytes.Equal(b, want) {
				t.Fatal("readback")
			}
			other := x
			other.Request.AttemptID = id()
			if _, e = objects.Read(t.Context(), other, key); e == nil {
				t.Fatal("cross-attempt read")
			}
			must(os.Chmod(root+"/"+key, 0600))
			must(os.WriteFile(root+"/"+key, []byte("changed"), 0600))
			must(os.Chmod(root+"/"+key, 0400))
			if _, e = objects.Read(t.Context(), x, key); e == nil {
				t.Fatal("modified archive")
			}
		}
	}
}

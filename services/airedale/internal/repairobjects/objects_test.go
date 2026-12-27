package repairobjects

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"airedale/internal/platform"
	"airedale/internal/repairsandbox"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, e := json.Marshal(v)
	must(t, e)
	if _, e = os.Lstat(path); e == nil {
		must(t, os.Remove(path))
	}
	must(t, os.WriteFile(path, data, 0400))
}
func newID() string { return platform.NewID().String() }

type fixture struct {
	manifest
	dir, attempt string
	x            repairsandbox.Execution
	p            patch
}

func provision(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	must(t, os.Chmod(root, 0700))
	t.Setenv("AIREDALE_REPAIR_OBJECTS", root)
	s := Scope{newID(), newID(), newID(), "revision/一"}
	dir := fmt.Sprintf("%s/%s/%s/%s/%x", root, s.OrganizationID, s.WorkspaceID, s.TicketID, sha256.Sum256([]byte(s.InputRevision)))
	first := Target{newID(), "main", "36ee070f5fae2a8bf2e10ead1f1c3def1114cfe0", []string{"src/add.go"}, 1}
	second := Target{newID(), "release/next", "6e1a862d7b40269fa099f76d8a5cf1f77be1444643b34daeb907fddb4ac93053", []string{"src/add.go"}, 2}
	m := manifest{s, []Target{second, first}}
	for target, tree := range map[*Target]string{&first: "34cedc5c9825a1d66f970fe8f3d5cf7c59d61950", &second: "be7534efc4ebf9cd202765c3d0675638b1d61213a9ffdb515a901abe91323377"} {
		base := dir + "/" + target.RepositoryID + "/base"
		must(t, os.MkdirAll(base+"/src", 0700))
		t.Cleanup(func() { os.Chmod(base, 0700); os.Chmod(base+"/src", 0700) })
		must(t, os.WriteFile(base+"/src/add.go", []byte("package src\nfunc Add() int { return 0 }\n"), 0400))
		must(t, os.WriteFile(base+"/src/add_test.go", []byte("package src\nimport \"testing\"\nfunc TestUnit(t *testing.T){}\nfunc TestRegression(t *testing.T){}\n"), 0400))
		must(t, os.Chmod(base+"/src", 0500))
		must(t, os.Chmod(base, 0500))
		must(t, os.WriteFile(dir+"/"+target.RepositoryID+"/commit", []byte("tree "+tree+"\nauthor QA <qa@example.invalid> 0 +0000\ncommitter QA <qa@example.invalid> 0 +0000\n\nfixture\n"), 0400))
	}
	writeJSON(t, dir+"/targets.json", m)
	x := repairsandbox.Execution{WorkspaceID: s.WorkspaceID, RepositoryID: first.RepositoryID, TaskID: newID(), Target: repairsandbox.Target{BaseCommit: first.BaseCommit, AllowedPaths: first.AllowedPaths}, Request: repairsandbox.Request{AttemptID: newID(), BaseCommit: first.BaseCommit, AllowedPaths: first.AllowedPaths}}
	data := []byte("--- a/src/add.go\n+++ b/src/add.go\n@@ -1,2 +1,2 @@\n package src\n-func Add() int { return 0 }\n+func Add() int { return 1 }\n")
	p := patch{binding{s, first, x.TaskID, x.Request.AttemptID, newID(), digest(data)}, data}
	attempt := dir + "/" + first.RepositoryID + "/" + x.TaskID + "/" + x.Request.AttemptID
	must(t, os.MkdirAll(attempt, 0700))
	writeJSON(t, attempt+"/"+p.PatchID+".json", p)
	return fixture{m, dir, attempt, x, p}
}

func allow(context.Context, repairsandbox.Execution) error { return nil }

func TestTargets(t *testing.T) {
	f := provision(t)
	ctx := t.Context()
	got, e := Targets(ctx, f.Scope)
	must(t, e)
	if len(got) != 2 || !same(got[0], f.Targets[1]) || !same(got[1], f.Targets[0]) {
		t.Fatal(got)
	}
	for _, change := range []func(*Target){
		func(v *Target) { v.DeployOrder = 1 },
		func(v *Target) { v.DeployOrder = 3 },
		func(v *Target) { v.RepositoryID = f.x.RepositoryID },
		func(v *Target) { v.BaseCommit = f.x.Target.BaseCommit },
		func(v *Target) { v.Branch = "../main" },
		func(v *Target) { v.AllowedPaths = []string{"src/add_test.go"} },
		func(v *Target) { v.AllowedPaths = []string{"src/add.go", "src/add.go"} },
	} {
		bad := f.Targets[0]
		change(&bad)
		writeJSON(t, f.dir+"/targets.json", manifest{f.Scope, []Target{bad, f.Targets[1]}})
		if _, e = Targets(ctx, f.Scope); e == nil {
			t.Fatal(bad)
		}
	}
	writeJSON(t, f.dir+"/targets.json", f.manifest)
	name := f.dir + "/" + f.x.RepositoryID + "/base/src/add.go"
	must(t, os.Chmod(name, 0600))
	must(t, os.WriteFile(name, []byte("package src\n"), 0600))
	must(t, os.Chmod(name, 0400))
	if _, e = Targets(ctx, f.Scope); e == nil {
		t.Fatal("changed tree")
	}
}

func TestEvidenceAfterRestart(t *testing.T) {
	for _, status := range []string{"pass", "fail"} {
		t.Run(status, func(t *testing.T) {
			ctx := t.Context()
			f := provision(t)
			o, e := New(f.Scope, allow)
			must(t, e)
			x := f.x
			in, e := o.Resolve(ctx, x, []string{f.p.PatchID})
			must(t, e)
			if !bytes.Equal(in.Patch, f.p.Patch) || in.PatchDigest != f.p.PatchDigest {
				t.Fatal("patch")
			}
			x.Request.PatchDigest = in.PatchDigest
			report := []byte("unit TestUnit " + status + "\nunit " + status + "\n")
			if status == "pass" {
				report = append(report, []byte("regression TestRegression pass\nregression pass\n")...)
			}
			diffID, e := o.Seal(ctx, x, "diff", in.Patch)
			must(t, e)
			reportID, e := o.Seal(ctx, x, "report", report)
			must(t, e)
			if diffID == reportID {
				t.Fatal("ID reuse")
			}
			reader, e := New(f.Scope, allow)
			must(t, e)
			for id, want := range map[string][]byte{diffID: in.Patch, reportID: report} {
				data, e := reader.Read(ctx, f.x, id)
				must(t, e)
				if !bytes.Equal(data, want) {
					t.Fatal(id)
				}
			}
			path := f.attempt + "/" + reportID + ".evidence"
			var v evidence
			must(t, decode(path, &v))
			v.Data = []byte("changed")
			writeJSON(t, path, v)
			if _, e = reader.Read(ctx, x, reportID); e == nil {
				t.Fatal("tampered report")
			}
			f.p.PatchID = newID()
			writeJSON(t, f.attempt+"/"+v.PatchID+".json", f.p)
			if _, e = reader.Read(ctx, f.x, diffID); e == nil {
				t.Fatal("rebound patch")
			}
		})
	}
}

func TestRevocationAndBinding(t *testing.T) {
	ctx := t.Context()
	f := provision(t)
	var revoked error
	o, e := New(f.Scope, func(context.Context, repairsandbox.Execution) error { return revoked })
	must(t, e)
	for _, refs := range [][]string{nil, {"../commit"}, {newID()}, {f.p.PatchID, newID()}} {
		if _, e = o.Resolve(ctx, f.x, refs); e == nil {
			t.Fatal(refs)
		}
	}
	path := f.attempt + "/" + f.p.PatchID + ".json"
	for _, change := range []func(*patch){
		func(p *patch) { p.Scope.InputRevision = "old" },
		func(p *patch) { p.TaskID = newID() },
		func(p *patch) { p.AttemptID = newID() },
		func(p *patch) { p.Target = f.Targets[0] },
		func(p *patch) { p.Patch = []byte("changed") },
	} {
		p := f.p
		change(&p)
		writeJSON(t, path, p)
		if _, e = o.Resolve(ctx, f.x, []string{f.p.PatchID}); e == nil {
			t.Fatal("wrong binding")
		}
	}
	writeJSON(t, path, f.p)
	x := f.x
	in, e := o.Resolve(ctx, x, []string{f.p.PatchID})
	must(t, e)
	x.Request.PatchDigest = in.PatchDigest
	revoked = denied
	if o.Authorize(ctx, x) == nil {
		t.Fatal("revoked")
	}
	id, e := o.Seal(ctx, x, "diff", in.Patch)
	must(t, e)
	if _, e = o.Read(ctx, x, id); e == nil {
		t.Fatal("revoked read")
	}
	revoked = nil
	x.WorkspaceID = newID()
	if _, e = o.Read(ctx, x, id); e == nil {
		t.Fatal("cross workspace")
	}
	if _, e = o.Seal(ctx, x, "report", in.Patch); e == nil {
		t.Fatal("cross workspace seal")
	}
}

func TestPrivateRoot(t *testing.T) {
	f := provision(t)
	ctx := t.Context()
	if _, e := New(f.Scope, nil); e == nil {
		t.Fatal("missing authorization")
	}
	name := f.dir + "/targets.json"
	must(t, os.Link(name, name+".link"))
	if _, e := Targets(ctx, f.Scope); e == nil {
		t.Fatal("hard link")
	}
	must(t, os.Remove(name))
	must(t, os.Symlink(name+".link", name))
	if _, e := Targets(ctx, f.Scope); e == nil {
		t.Fatal("symbolic link")
	}
	t.Setenv("AIREDALE_REPAIR_OBJECTS", "")
	if _, e := New(f.Scope, allow); e == nil {
		t.Fatal("unconfigured")
	}
}

func TestSingleSealAndLiveTarget(t *testing.T) {
	f := provision(t)
	ctx := t.Context()
	o, e := New(f.Scope, allow)
	must(t, e)
	x := f.x
	must(t, o.Authorize(ctx, x))
	in, e := o.Resolve(ctx, x, []string{f.p.PatchID})
	must(t, e)
	x.Request.PatchDigest = in.PatchDigest
	ids := make(chan string, 2)
	for range 2 {
		go func() {
			id, _ := o.Seal(ctx, x, "diff", in.Patch)
			ids <- id
		}()
	}
	a, b := <-ids, <-ids
	if (a == "") == (b == "") {
		t.Fatal("expected exactly one successful seal")
	}
	id := a + b
	f.Targets[1].Branch = "stale"
	writeJSON(t, f.dir+"/targets.json", f.manifest)
	if _, e = o.Read(ctx, x, id); e == nil {
		t.Fatal("branch changed")
	}
	f.Scope.TicketID = newID()
	writeJSON(t, f.dir+"/targets.json", f.manifest)
	if o.Authorize(ctx, x) == nil {
		t.Fatal("wrong ticket manifest")
	}
}

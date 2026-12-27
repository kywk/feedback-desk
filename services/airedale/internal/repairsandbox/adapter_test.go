package repairsandbox

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"

	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func (m *memory) Authorize(context.Context, Execution) error { return m.auth }

type memory struct {
	auth error
	Input
	archived map[string][]byte
	corrupt  bool
}

func (m *memory) Resolve(_ context.Context, _ Execution, refs []string) (Input, error) {
	if len(refs) != 1 || refs[0] != "patch" {
		return Input{}, denied
	}
	return m.Input, nil
}
func (m *memory) Seal(_ context.Context, _ Execution, kind string, b []byte) (string, error) {
	id := "01900000-0000-7000-8000-000000000001"
	if kind == "report" {
		id = "01900000-0000-7000-8000-000000000002"
	}
	m.archived[id] = b
	return id, nil
}
func (m *memory) Read(_ context.Context, _ Execution, id string) ([]byte, error) {
	if m.corrupt {
		return nil, nil
	}
	return m.archived[id], nil
}
func object(kind string, b []byte) []byte {
	h := sha1.New()
	fmt.Fprintf(h, "%s %d%c", kind, len(b), 0)
	h.Write(b)
	return h.Sum(nil)
}
func fixture(t *testing.T, bin, body string) (*Adapter, Execution, *memory) {
	t.Helper()
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	root := t.TempDir()
	must(os.Chmod(root, 0700))
	dir := t.TempDir()
	must(os.Mkdir(dir+"/src", 0700))
	before := "package src\nfunc Filter(x int) int { return 0 }\n"
	suite := `package src
import ("testing";"net";"os")
func TestUnit(t *testing.T){
 ifaces,e:=net.Interfaces()
 if e!=nil||len(ifaces)!=1||ifaces[0].Name!="lo"||os.Getuid()!=65534||Filter(0)!=0{t.Fatal()}
}
func TestRegression(t *testing.T){if Filter(2)!=2{t.Fatal()}}
`
	var tree []byte
	for _, f := range []struct{ name, b string }{{"filter.go", before}, {"filter_test.go", suite}} {
		must(os.WriteFile(dir+"/src/"+f.name, []byte(f.b), 0400))
		tree = append(tree, []byte("100644 "+f.name+"\x00")...)
		tree = append(tree, object("blob", []byte(f.b))...)
	}
	must(os.Chmod(dir+"/src", 0500))
	must(os.Chmod(dir, 0500))
	top := object("tree", append([]byte("40000 src\x00"), object("tree", tree)...))
	commit := fmt.Appendf(nil, "tree %x\nauthor Synthetic <test@example.invalid> 0 +0000\ncommitter Synthetic <test@example.invalid> 0 +0000\n\nfixture\n", top)
	patch := []byte("diff --git a/src/filter.go b/src/filter.go\n--- a/src/filter.go\n+++ b/src/filter.go\n@@ -1,2 +1,2 @@\n package src\n-func Filter(x int) int { return 0 }\n+func Filter(x int) int { " + body + " }\n")
	m := &memory{Input: Input{dir, commit, patch, digest(patch)}, archived: map[string][]byte{}}
	b, e := os.ReadFile(bin)
	must(e)
	a, e := New(root, bin, digest(b), m)
	must(e)
	a.idle = func(context.Context, string) bool { return false }
	a.invoke = func(context.Context, *attempt, []byte) (Output, error) {
		t.Fatal("unexpected launch")
		return Output{}, denied
	}
	x := Execution{WorkspaceID: "workspace", RepositoryID: "repo", TaskID: "task", Risk: "R2", Request: Request{Version: "1", AttemptID: "01900000-0000-7000-8000-000000000012", Number: 1, BaseCommit: fmt.Sprintf("%x", object("commit", commit)), AllowedPaths: []string{"src/filter.go"}, Deadline: time.Now().UTC().Add(2 * time.Minute), Network: "none"}}
	x.Target.BaseCommit = x.Request.BaseCommit
	x.Target.AllowedPaths = x.Request.AllowedPaths
	t.Cleanup(func() {
		for _, p := range []string{dir, dir + "/src", root + "/" + x.Request.AttemptID + "/base", root + "/" + x.Request.AttemptID + "/base/src", root + "/" + x.Request.AttemptID + "/out/evidence"} {
			os.Chmod(p, 0700)
		}
	})
	return a, x, m
}
func stage(t *testing.T, a *Adapter, x Execution) Execution {
	t.Helper()
	var e error
	x.Request.PatchDigest, x.Request.Checks, e = a.stage(t.Context(), x, []string{"patch"})
	if e != nil {
		t.Fatal(e)
	}
	return x
}
func TestDenied(t *testing.T) {
	a, x, m := fixture(t, "/usr/bin/git", "return x")
	for i, kind := range []string{"risk", "path", "test", "digest", "base", "ref"} {
		y := x
		refs := []string{"patch"}
		switch kind {
		case "risk":
			y.Risk = "R4"
		case "path":
			y.Target.AllowedPaths = []string{"src/other.go"}
			y.Request.AllowedPaths = y.Target.AllowedPaths
		case "test":
			y.Target.AllowedPaths = []string{"src/filter_test.go"}
			y.Request.AllowedPaths = y.Target.AllowedPaths
		case "digest":
			m.PatchDigest = digest(nil)
		case "base":
			y.Target.BaseCommit = strings.Repeat("a", 40)
			y.Request.BaseCommit = y.Target.BaseCommit
		case "ref":
			refs = []string{"other"}
		}
		y.Request.AttemptID = fmt.Sprintf("01900000-0000-7000-8000-%012x", i+1)
		t.Cleanup(func() {
			dir := a.root + "/" + y.Request.AttemptID
			os.Chmod(dir+"/base", 0700)
			os.Chmod(dir+"/base/src", 0700)
		})
		if _, _, e := a.stage(t.Context(), y, refs); e == nil {
			t.Fatal(kind)
		}
		m.PatchDigest = digest(m.Patch)
	}
	x = stage(t, a, x)
	forged := x.Request
	forged.Network = "bridge"
	if _, e := a.run(t.Context(), forged); e == nil {
		t.Fatal("changed request")
	}
	if _, e := a.inspect(t.Context(), x); e != nil {
		t.Fatal(e)
	}
	if _, e := a.run(t.Context(), x.Request); e == nil {
		t.Fatal("abandoned attempt")
	}
}
func TestStrict(t *testing.T) {
	a, x, _ := fixture(t, "/usr/bin/git", "return x")
	r := stage(t, a, x).Request
	o := Output{Version: "1", AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "blocked", ChangedPaths: []string{}, PassedChecks: []string{}, Reclaimed: true}
	b, _ := json.Marshal(o)
	if _, e := a.active.decode(b); e != nil {
		t.Fatal(e)
	}
	s := string(b)
	for _, bad := range []string{s + s, s[:len(s)-1], s + "\xff", `{"version":"1",` + s[1:], `{"extra":true,` + s[1:], `{"reportDigest":"",` + s[1:], strings.Replace(s, "version", "Version", 1), strings.Replace(s, `"elapsedMs":0,`, "", 1), strings.Replace(s, ":0", ":null", 1), strings.Replace(s, "true", "false", 1), strings.Replace(s, r.AttemptID, "wrong", 1)} {
		if _, e := a.active.decode([]byte(bad)); e == nil {
			t.Fatal(bad)
		}
	}
}

func TestEvidence(t *testing.T) {
	a, x, m := fixture(t, "/usr/bin/git", "return x")
	x = stage(t, a, x)
	run := a.active
	dir := run.dir + "/out/evidence"
	report := []byte("unit TestUnit pass\nunit pass\nregression TestRegression pass\nregression pass\n")
	run.out = Output{Status: "passed", PassedChecks: checks, DiffDigest: digest(run.diff), ReportDigest: digest(report)}
	if os.Mkdir(dir, 0700) != nil || os.WriteFile(dir+"/diff", run.diff, 0400) != nil || os.WriteFile(dir+"/report", report, 0400) != nil || os.Chmod(dir, 0500) != nil {
		t.Fatal("fixture")
	}
	if run.reportOK([]byte("unit pass\nregression pass\n")) {
		t.Fatal("missing tests")
	}
	m.corrupt = true
	if _, e := a.archive(t.Context(), run, Proof{}); e == nil {
		t.Fatal("wrong object")
	}
	m.corrupt = false
	if os.Chmod(dir+"/report", 0600) != nil || os.WriteFile(dir+"/report", []byte("changed"), 0600) != nil || os.Chmod(dir+"/report", 0400) != nil {
		t.Fatal("tamper")
	}
	if _, e := a.archive(t.Context(), run, Proof{}); e == nil {
		t.Fatal("changed report")
	}
	run.out = Output{}
	original := m.Base + "/src/filter.go"
	if os.Chmod(original, 0600) != nil || os.WriteFile(original, []byte("drift"), 0600) != nil || os.Chmod(original, 0400) != nil {
		t.Fatal("drift fixture")
	}
	if _, e := a.inspect(t.Context(), x); e == nil {
		t.Fatal("changed original")
	}
}

func TestStopResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var a attempt
		deadline := time.Now().Add(4 * time.Second)
		a.x.Request.Deadline = deadline
		expired, stop := context.WithDeadline(t.Context(), deadline)
		defer stop()
		early, cancel := context.WithDeadline(t.Context(), deadline)
		cancel()
		time.Sleep(5 * time.Second) // Both results arrive after cleanup.
		synctest.Wait()
		for _, tc := range []struct {
			ctx          context.Context
			status, want string
			reclaimed    bool
		}{
			{expired, "cancelled", "timed_out", true},
			{early, "timed_out", "cancelled", true},
			{expired, "cancelled", "", false},
			{expired, "blocked", "", true},
		} {
			b, err := json.Marshal(Output{Status: tc.status, Reclaimed: tc.reclaimed, ChangedPaths: []string{}, PassedChecks: []string{}})
			if err != nil {
				t.Fatal(err)
			}
			o, err := a.result(tc.ctx, b)
			if o.Status != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("%s after %v: got %q, %v, want %q", tc.status, tc.ctx.Err(), o.Status, err, tc.want)
			}
		}
	})
}

func TestWorkerEvidence(t *testing.T) {
	for _, status := range []string{"failed", "passed", "unavailable", "unreclaimed"} {
		t.Run(status, func(t *testing.T) {
			a, x, m := fixture(t, "/usr/bin/git", "return x")
			probes := 0
			a.idle = func(context.Context, string) bool {
				probes++
				return status != "unavailable" && (probes == 1 || status != "unreclaimed")
			}
			a.invoke = func(ctx context.Context, run *attempt, b []byte) (Output, error) {
				if status == "unavailable" {
					t.Fatal("ran without isolation")
				}
				var r Request
				if json.Unmarshal(b, &r) != nil || r.Network != "none" || r.PatchDigest != m.PatchDigest {
					t.Fatal("request")
				}
				dir := run.dir + "/out/evidence"
				result, passed, state := "pass", checks, "passed"
				if status == "failed" {
					result, passed, state = "fail", checks[:1], "failed"
				}
				report := fmt.Appendf(nil, "unit TestUnit pass\nunit pass\nregression TestRegression %s\nregression %s\n", result, result)
				if os.Mkdir(dir, 0700) != nil || os.WriteFile(dir+"/diff", run.diff, 0400) != nil || os.WriteFile(dir+"/report", report, 0400) != nil || os.Chmod(dir, 0500) != nil {
					t.Fatal("fixture")
				}
				data, err := json.Marshal(Output{Version: r.Version, AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, ChangedPaths: run.paths, Reclaimed: true, Status: state, PassedChecks: passed, DiffDigest: digest(run.diff), ReportDigest: digest(report)})
				if err != nil {
					t.Fatal(err)
				}
				return run.result(ctx, data)
			}
			out, p, err := a.Execute(t.Context(), x, []string{"patch"})
			if status == "unavailable" || status == "unreclaimed" {
				if err == nil || a.active == nil || len(m.archived) != 0 || out.Status == "passed" {
					t.Fatal("not fenced")
				}
				return
			}
			if err != nil || out.Status != status || p.TestFailed != (status == "failed") || !p.Reclaimed || len(p.Diff) == 0 || len(p.Report) == 0 || !bytes.Equal(m.archived[p.DiffID], p.Diff) || !bytes.Equal(m.archived[p.ReportID], p.Report) {
				t.Fatal("evidence lost", err)
			}
		})
	}
}

func TestRefuseBeforeLaunch(t *testing.T) {
	for _, kind := range []string{"revoked", "binary", "network", "budget", "scope", "weakening", "hook"} {
		t.Run(kind, func(t *testing.T) {
			a, x, m := fixture(t, "/usr/bin/git", "return x")
			switch kind {
			case "revoked":
				x = stage(t, a, x)
				m.auth = denied
				if _, err := a.run(t.Context(), x.Request); err == nil {
					t.Fatal("revoked")
				}
				return
			case "binary":
				a.binaryDigest = digest(nil)
			case "network":
				x.Request.Network = "bridge"
			case "budget":
				x.Request.Number = 4
			case "scope":
				x.Request.AllowedPaths = []string{"src/filter.go", "src/extra.go"}
			case "weakening":
				m.Patch = []byte("diff --git a/src/filter_test.go b/src/filter_test.go\n--- a/src/filter_test.go\n+++ b/src/filter_test.go\n@@ -6,2 +6,2 @@\n }\n-func TestRegression(t *testing.T){if Filter(2)!=2{t.Fatal()}}\n+func TestRegression(t *testing.T){}\n")
				m.PatchDigest = digest(m.Patch)
			case "hook":
				m.Patch = bytes.Replace(m.Patch, []byte("return x }"), []byte("return x };func init(){}"), 1)
				m.PatchDigest = digest(m.Patch)
			}
			if _, _, err := a.Execute(t.Context(), x, []string{"patch"}); err == nil {
				t.Fatal("accepted")
			}
			if kind != "binary" && a.active != nil {
				t.Fatal("reached launch")
			}
		})
	}
}

func TestRootChanged(t *testing.T) {
	a, x, _ := fixture(t, "/usr/bin/git", "return x")
	alias := t.TempDir() + "/alias"
	if err := os.Symlink(a.root, alias); err != nil {
		t.Fatal(err)
	}
	if privateRoot(alias) || privateRoot(a.root+"/.") {
		t.Fatal("noncanonical root")
	}
	if err := os.Chmod(a.root, 0755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Execute(t.Context(), x, []string{"patch"}); err == nil {
		t.Fatal("shared root")
	}
	if entries, err := os.ReadDir(a.root); err != nil || len(entries) != 0 {
		t.Fatal("staged under shared root")
	}
}

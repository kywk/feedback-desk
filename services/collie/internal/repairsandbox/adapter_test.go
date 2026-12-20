package repairsandbox

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"collie/internal/repair"
)

type memory struct {
	Input
	archived map[string][]byte
	corrupt  bool
}

func (m *memory) Resolve(_ context.Context, _ repair.Execution, refs []string) (Input, error) {
	if len(refs) != 1 || refs[0] != "patch" {
		return Input{}, denied
	}
	return m.Input, nil
}
func (m *memory) Seal(_ context.Context, _ repair.Execution, kind string, b []byte) (string, error) {
	id := "01900000-0000-7000-8000-000000000001"
	if kind == "report" {
		id = "01900000-0000-7000-8000-000000000002"
	}
	m.archived[id] = b
	return id, nil
}
func (m *memory) Read(_ context.Context, _ repair.Execution, id string) ([]byte, error) {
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
func fixture(t *testing.T, bin, body string) (*Adapter, repair.Execution, *memory) {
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
	a, e := New(root, bin, m)
	must(e)
	x := repair.Execution{Risk: "R2", Request: repair.Request{Version: "1", AttemptID: "01900000-0000-7000-8000-000000000012", Number: 1, BaseCommit: fmt.Sprintf("%x", object("commit", commit)), AllowedPaths: []string{"src/filter.go"}, Deadline: time.Now().UTC().Add(2 * time.Minute), Network: "none"}}
	x.Target.BaseCommit = x.Request.BaseCommit
	x.Target.AllowedPaths = x.Request.AllowedPaths
	t.Cleanup(func() {
		for _, p := range []string{dir, dir + "/src", root + "/" + x.Request.AttemptID + "/base", root + "/" + x.Request.AttemptID + "/base/src", root + "/" + x.Request.AttemptID + "/out/evidence"} {
			os.Chmod(p, 0700)
		}
	})
	return a, x, m
}
func stage(t *testing.T, a *Adapter, x repair.Execution) repair.Execution {
	t.Helper()
	var e error
	x.Request.PatchDigest, x.Request.Checks, e = a.Stage(t.Context(), x, []string{"patch"})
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
		if _, _, e := a.Stage(t.Context(), y, refs); e == nil {
			t.Fatal(kind)
		}
		m.PatchDigest = digest(m.Patch)
	}
	x = stage(t, a, x)
	forged := x.Request
	forged.Network = "bridge"
	if _, e := a.Run(t.Context(), forged); e == nil {
		t.Fatal("changed request")
	}
	if _, e := a.Inspect(t.Context(), x); e != nil {
		t.Fatal(e)
	}
	if _, e := a.Run(t.Context(), x.Request); e == nil {
		t.Fatal("abandoned attempt")
	}
}
func TestStrict(t *testing.T) {
	a, x, _ := fixture(t, "/usr/bin/git", "return x")
	r := stage(t, a, x).Request
	o := repair.Output{Version: "1", AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "blocked", ChangedPaths: []string{}, PassedChecks: []string{}, Reclaimed: true}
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

func dockerIDs(t *testing.T, filter string) string {
	t.Helper()
	cmd := exec.Command("/usr/local/bin/docker", "--host=unix:///var/run/docker.sock", "--config="+t.TempDir(), "ps", "-q", "--no-trunc", "--filter", filter)
	if strings.HasPrefix(filter, "id=") {
		cmd.Args = append(cmd.Args, "--all")
	}
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	b, e := cmd.Output()
	if e != nil {
		t.Fatal(e)
	}
	return strings.TrimSpace(string(b))
}

func TestLive(t *testing.T) {
	if os.Getenv("LIVE") != "1" {
		t.Skip("local Docker only")
	}
	bin := t.TempDir() + "/repair-runner"
	if b, e := exec.Command("go", "build", "-o", bin, "../../../../runtimes/repair-runner").CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	for _, tc := range []struct{ status, body string }{{"passed", "return x"}, {"failed", "return x*2"}, {"cancelled", "for {}"}, {"timed_out", "for {}"}, {"blocked", "return x }; func TestInjected() {"}} {
		t.Run(tc.status, func(t *testing.T) {
			a, x, m := fixture(t, bin, tc.body)
			if tc.status == "timed_out" {
				x.Request.Deadline = time.Now().UTC().Add(4 * time.Second)
			}
			x = stage(t, a, x)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var o repair.Output
			var err error
			done := make(chan struct{})
			go func() { defer close(done); o, err = a.Run(ctx, x.Request) }()
			var id string
			if tc.status == "cancelled" {
				for start := time.Now(); time.Since(start) < 15*time.Second; time.Sleep(150 * time.Millisecond) {
					select {
					case <-done:
						t.Fatal("early exit", o, err)
					default:
					}
					id = dockerIDs(t, "ancestor="+image)
					if id != "" {
						break
					}
				}
				cancel()
			}
			<-done
			if err != nil || o.Status != tc.status {
				t.Fatal(o, err)
			}
			p, e := a.Inspect(t.Context(), x)
			if e != nil || !p.Reclaimed || !p.OriginalIntact {
				t.Fatal(e)
			}
			if tc.status == "cancelled" && (len(id) != 64 || dockerIDs(t, "id="+id) != "") {
				t.Fatal("container cleanup")
			}
			if tc.status == "passed" || tc.status == "failed" {
				if !bytes.Equal(p.Diff, m.archived[p.DiffID]) || digest(p.Report) != o.ReportDigest || p.TestFailed != (tc.status == "failed") {
					t.Fatal("archive")
				}
			} else if len(m.archived) != 0 {
				t.Fatal("unexpected archive")
			}
			t.Log(o.Status, o.ElapsedMS, o.PassedChecks, o.DiffDigest, o.ReportDigest, p.Reclaimed)
		})
	}
}

func TestEvidence(t *testing.T) {
	a, x, m := fixture(t, "/usr/bin/git", "return x")
	x = stage(t, a, x)
	run := a.active
	dir := run.dir + "/out/evidence"
	report := []byte("unit TestUnit pass\nunit pass\nregression TestRegression pass\nregression pass\n")
	run.out = repair.Output{Status: "passed", PassedChecks: checks, DiffDigest: digest(run.diff), ReportDigest: digest(report)}
	if os.Mkdir(dir, 0700) != nil || os.WriteFile(dir+"/diff", run.diff, 0400) != nil || os.WriteFile(dir+"/report", report, 0400) != nil || os.Chmod(dir, 0500) != nil {
		t.Fatal("fixture")
	}
	if run.reportOK([]byte("unit pass\nregression pass\n")) {
		t.Fatal("missing tests")
	}
	m.corrupt = true
	if _, e := a.archive(t.Context(), run, repair.Proof{}); e == nil {
		t.Fatal("wrong object")
	}
	m.corrupt = false
	if os.Chmod(dir+"/report", 0600) != nil || os.WriteFile(dir+"/report", []byte("changed"), 0600) != nil || os.Chmod(dir+"/report", 0400) != nil {
		t.Fatal("tamper")
	}
	if _, e := a.archive(t.Context(), run, repair.Proof{}); e == nil {
		t.Fatal("changed report")
	}
	run.out = repair.Output{}
	original := m.Base + "/src/filter.go"
	if os.Chmod(original, 0600) != nil || os.WriteFile(original, []byte("drift"), 0600) != nil || os.Chmod(original, 0400) != nil {
		t.Fatal("drift fixture")
	}
	if _, e := a.Inspect(t.Context(), x); e == nil {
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
			b, err := json.Marshal(repair.Output{Status: tc.status, Reclaimed: tc.reclaimed, ChangedPaths: []string{}, PassedChecks: []string{}})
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

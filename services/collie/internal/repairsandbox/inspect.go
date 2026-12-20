package repairsandbox

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"regexp"
	"strings"

	"collie/internal/repair"
)

var sha = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

func (a *Adapter) Inspect(ctx context.Context, x repair.Execution) (repair.Proof, error) {
	a.mu.Lock()
	t := a.active
	if t == nil || t.inspecting || !reflect.DeepEqual(x, t.x) {
		a.mu.Unlock()
		return repair.Proof{}, denied
	}
	t.inspecting = true
	a.mu.Unlock()
	confirmed := t.done == nil
	defer func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		// Keep this adapter fenced if a process or resource may still exist.
		if confirmed {
			a.active = nil
		}
	}()
	if t.done != nil {
		t.cancel()
		select {
		case <-ctx.Done():
			return repair.Proof{}, denied
		case <-t.done:
		}
		confirmed = empty(ctx, t.dir) && t.err == nil && t.out.Reclaimed
		if !confirmed {
			return repair.Proof{}, denied
		}
	}
	if !t.intact() || ctx.Err() != nil {
		return repair.Proof{}, denied
	}
	r := x.Request
	proof := repair.Proof{Attempt: r.AttemptID, Base: r.BaseCommit, Patch: r.PatchDigest, OriginalIntact: true, Reclaimed: true, NoSideEffects: true, ChecksIntact: true, Changed: []string{}, Passed: []string{}}
	o := t.out
	if o.Status != "passed" && o.Status != "failed" {
		return proof, nil
	}
	return a.archive(ctx, t, proof)
}

func (a *Adapter) archive(ctx context.Context, t *attempt, proof repair.Proof) (repair.Proof, error) {
	x, o := t.x, t.out
	dir := t.dir + "/out/evidence"
	if !directory(dir, 0500) {
		return repair.Proof{}, denied
	}
	entries, e := os.ReadDir(dir)
	if e != nil || len(entries) != 2 {
		return repair.Proof{}, denied
	}
	diff, e := read(dir + "/diff")
	if e != nil || !bytes.Equal(diff, t.diff) || digest(diff) != o.DiffDigest {
		return repair.Proof{}, denied
	}
	report, e := read(dir + "/report")
	if e != nil || digest(report) != o.ReportDigest || !t.reportOK(report) {
		return repair.Proof{}, denied
	}
	seal := func(kind string, data []byte) string {
		id, e := a.objects.Seal(ctx, x, kind, bytes.Clone(data))
		if e != nil || !uuid7.MatchString(id) {
			return ""
		}
		b, e := a.objects.Read(ctx, x, id)
		if e != nil || !bytes.Equal(b, data) {
			return ""
		}
		return id
	}
	proof.DiffID = seal("diff", diff)
	if proof.DiffID == "" {
		return repair.Proof{}, denied
	}
	proof.ReportID = seal("report", report)
	if proof.ReportID == "" || proof.DiffID == proof.ReportID || ctx.Err() != nil {
		return repair.Proof{}, denied
	}
	proof.Diff, proof.Report = diff, report
	proof.Changed, proof.Passed = t.paths, o.PassedChecks
	proof.TestFailed = o.Status == "failed"
	return proof, nil
}

// Verify every named test and its group summary against the immutable suite.
func (t *attempt) reportOK(b []byte) bool {
	seen := map[string]bool{}
	group := 0
	failed := false
	for len(b) > 0 {
		line, rest, ok := bytes.Cut(b, []byte("\n"))
		if !ok || group >= len(checks) {
			return false
		}
		b = rest
		f := strings.Split(string(line), " ")
		if len(f) < 2 || len(f) > 3 || f[0] != checks[group] {
			return false
		}
		result := f[len(f)-1]
		if result != "pass" && result != "fail" {
			return false
		}
		if len(f) == 3 {
			name := f[1]
			if !t.tests[name] || seen[name] || (group == 1) != (name == "TestRegression") {
				return false
			}
			seen[name] = true
			failed = failed || result == "fail"
			continue
		}
		if failed {
			return result == "fail" && len(b) == 0 && t.out.Status == "failed" && len(t.out.PassedChecks) == group
		}
		if result != "pass" || len(seen) != len(t.tests)-1+group {
			return false
		}
		group++
	}
	return group == len(checks) && t.out.Status == "passed"
}

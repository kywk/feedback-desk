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
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"airedale/internal/repairobjects"
	"airedale/internal/repairsandbox"
)

var ErrStopped = errors.New("git delivery stopped")
var (
	id      = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	oid     = regexp.MustCompile("^([0-9a-f]{40}|[0-9a-f]{64})$")
	digest  = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
	source  = regexp.MustCompile("^src/[a-z][a-z0-9_]*[.]go$")
	segment = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9._-]*$")
)

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

type Input struct {
	Scope                                  repairobjects.Scope
	Target                                 repairobjects.Target
	OperationID, PlanID, TaskID, AttemptID string
	PatchID, DiffID, ReportID              string
	DiffDigest, ReportDigest, Locator      string
	ChangedPaths, PassedChecks             []string
}

type Intent struct{ Branch, HeadCommit, RequestDigest string }

// Gate checks live authority. The caller must durably consume the first
// push and MR grants before dispatch, including across worker restarts.
type Gate func(context.Context, string) error
type Delivery struct {
	i      Input
	b      project
	roots  *x509.CertPool
	gate   Gate
	l      Intent
	mu     sync.Mutex
	pack   []byte
	mrUsed bool
}

type snapshotData struct {
	repairsandbox.Input
	Diff  []byte
	Files map[string][]byte
}

type Observation struct {
	MergedCommit, DeployedCommit, EnvironmentID string
	DeployedAt                                  time.Time
}

func (d *Delivery) check(ctx context.Context, step string) bool {
	return ctx.Err() == nil && d.gate(ctx, step) == nil && ctx.Err() == nil
}

// Recheck operator configuration and sealed evidence after remote preflight.
// A changed credential or trust root requires a new authorized session.
func (d *Delivery) beforeWrite(ctx context.Context, step string) bool {
	current := Delivery{i: d.i}
	if !current.configure() || current.b != d.b || (d.roots != nil && !d.roots.Equal(current.roots)) {
		return false
	}
	if _, err := d.snapshot(ctx); err != nil {
		return false
	}
	return d.check(ctx, step)
}

func (d *Delivery) intent(commit string) Intent {
	l := Intent{Branch: "repair/" + d.i.OperationID, HeadCommit: commit}
	b := d.b
	b.Token, b.CAFile = "", ""
	raw, _ := json.Marshal([]any{"airedale/git/v1", d.i, b, l})
	l.RequestDigest = hash(raw)
	return l
}

func Prepare(ctx context.Context, i Input, g Gate) (*Delivery, Intent, error) {
	if g == nil || ctx.Err() != nil || g(ctx, "commit") != nil {
		return nil, Intent{}, ErrStopped
	}
	d, e := rebuild(ctx, i, g)
	if e != nil || !d.base(ctx) {
		return nil, Intent{}, ErrStopped
	}
	return d, d.l, nil
}

// Resume reconstructs the exact approved commit without assuming that
// the target is still at base after a human merge. No remote writes.
func Resume(ctx context.Context, i Input, l Intent, g Gate) (*Delivery, error) {
	d, e := rebuild(ctx, i, g)
	if e != nil || d.l != l {
		return nil, ErrStopped
	}
	return d, nil
}

func rebuild(ctx context.Context, i Input, g Gate) (*Delivery, error) {
	for _, v := range []string{i.OperationID, i.PlanID, i.TaskID, i.AttemptID, i.PatchID, i.DiffID, i.ReportID} {
		if !id.MatchString(v) {
			return nil, ErrStopped
		}
	}
	if g == nil || i.DiffID == i.ReportID ||
		!digest.MatchString(i.DiffDigest) || !digest.MatchString(i.ReportDigest) || len(i.ChangedPaths) == 0 ||
		!slices.Equal(i.PassedChecks, []string{"unit", "regression"}) || strings.HasPrefix(i.Target.Branch, "repair/") {
		return nil, ErrStopped
	}
	i.Target.AllowedPaths = slices.Clone(i.Target.AllowedPaths)
	i.ChangedPaths = slices.Clone(i.ChangedPaths)
	i.PassedChecks = slices.Clone(i.PassedChecks)
	for n, name := range i.ChangedPaths {
		if !slices.Contains(i.Target.AllowedPaths, name) || n > 0 && name <= i.ChangedPaths[n-1] {
			return nil, ErrStopped
		}
	}
	d := &Delivery{i: i, gate: g}
	if !d.check(ctx, "read") || !d.configure() {
		return nil, ErrStopped
	}
	s, e := d.snapshot(ctx)
	if e != nil {
		return nil, ErrStopped
	}
	dir, e := os.MkdirTemp("", "airedale-git-")
	if e != nil {
		return nil, ErrStopped
	}
	d.l, d.pack, e = d.build(ctx, dir, s)
	if os.RemoveAll(dir) != nil || e != nil || !d.check(ctx, "read") {
		return nil, ErrStopped
	}
	return d, nil
}

func (d *Delivery) snapshot(ctx context.Context) (snapshotData, error) {
	i := d.i
	t := i.Target
	targets, e := repairobjects.Targets(ctx, i.Scope)
	if e != nil || t.DeployOrder < 1 || t.DeployOrder > len(targets) || !reflect.DeepEqual(t, targets[t.DeployOrder-1]) {
		return snapshotData{}, ErrStopped
	}
	store, e := repairobjects.New(i.Scope, func(ctx context.Context, _ repairsandbox.Execution) error { return d.gate(ctx, "read") })
	if e != nil {
		return snapshotData{}, ErrStopped
	}
	x := repairsandbox.Execution{WorkspaceID: i.Scope.WorkspaceID, RepositoryID: t.RepositoryID, TaskID: i.TaskID, Target: repairsandbox.Target{BaseCommit: t.BaseCommit, AllowedPaths: t.AllowedPaths}, Request: repairsandbox.Request{AttemptID: i.AttemptID, BaseCommit: t.BaseCommit, AllowedPaths: t.AllowedPaths}}
	input, e := store.Resolve(ctx, x, []string{i.PatchID})
	if e != nil {
		return snapshotData{}, ErrStopped
	}
	x.Request.PatchDigest = input.PatchDigest
	diff, e := store.Read(ctx, x, i.DiffID)
	if e != nil || hash(diff) != i.DiffDigest {
		return snapshotData{}, ErrStopped
	}
	report, e := store.Read(ctx, x, i.ReportID)
	if e != nil || hash(report) != i.ReportDigest || !passedReport(report) {
		return snapshotData{}, ErrStopped
	}
	files := map[string][]byte{}
	entries, e := os.ReadDir(input.Base + "/src")
	if e != nil || len(entries) > 128 {
		return snapshotData{}, ErrStopped
	}
	remaining := 2 << 20
	for _, entry := range entries {
		name := "src/" + entry.Name()
		if !source.MatchString(name) || !entry.Type().IsRegular() {
			return snapshotData{}, ErrStopped
		}
		data, e := os.ReadFile(input.Base + "/" + name)
		remaining -= len(data)
		if e != nil || remaining < 0 {
			return snapshotData{}, ErrStopped
		}
		files[name] = data
	}
	return snapshotData{input, diff, files}, nil
}

func passedReport(report []byte) bool {
	units, ok := bytes.CutSuffix(report, []byte("unit pass\nregression TestRegression pass\nregression pass\n"))
	if !ok || len(units) == 0 {
		return false
	}
	seen := map[string]bool{}
	for line := range bytes.Lines(units) {
		parts := strings.Split(string(line), " ")
		if len(parts) != 3 || parts[0] != "unit" || !strings.HasPrefix(parts[1], "Test") || parts[1] == "TestRegression" || seen[parts[1]] || parts[2] != "pass\n" {
			return false
		}
		seen[parts[1]] = true
	}
	return true
}

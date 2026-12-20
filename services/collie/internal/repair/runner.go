package repair

import (
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

var oid = regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$")
var digest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var checkID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]*$")

func unique(a []string) bool {
	seen := map[string]bool{}
	for _, v := range a {
		if strings.TrimSpace(v) == "" || seen[v] {
			return false
		}
		seen[v] = true
	}
	return a != nil
}
func paths(a []string) bool {
	if !unique(a) || len(a) == 0 {
		return false
	}
	for _, v := range a {
		if path.Clean(v) != v || v == "." || v == ".." || strings.HasPrefix(v, "../") || path.IsAbs(v) || strings.ContainsAny(v, "\\:\x00\r\n") {
			return false
		}
		for _, part := range strings.Split(v, "/") {
			if strings.EqualFold(part, ".git") {
				return false
			}
		}
	}
	return true
}

// Sandbox supplies trusted supervisor evidence, never model assertions.
// Stage verifies immutable patch bytes against refs, checks physical paths,
// rejects test/config weakening and provisions the attempt's private inputs.
// Inspect independently authenticates cleanup and reads sealed objects.
type Sandbox interface {
	Stage(context.Context, Execution, []string) (string, []string, error)
	Inspect(context.Context, Execution) (Proof, error)
}
type Proof struct {
	Attempt, Base, Patch, DiffID, ReportID                             string
	Diff, Report                                                       []byte
	Changed, Passed                                                    []string
	Reclaimed, OriginalIntact, NoSideEffects, ChecksIntact, TestFailed bool
}

func hash(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }

func verify(r Request, o Output, p Proof) bool {
	if o.Version != r.Version || o.AttemptID != r.AttemptID || o.BaseCommit != r.BaseCommit || o.ElapsedMS < 0 ||
		!o.Reclaimed || !p.Reclaimed || !p.OriginalIntact || !p.NoSideEffects || !p.ChecksIntact ||
		p.Attempt != r.AttemptID || p.Base != r.BaseCommit || p.Patch != r.PatchDigest ||
		!unique(o.ChangedPaths) || !unique(o.PassedChecks) || !slices.Equal(o.ChangedPaths, p.Changed) || !slices.Equal(o.PassedChecks, p.Passed) {
		return false
	}
	if o.Status != "passed" && o.Status != "failed" {
		return slices.Contains([]string{"blocked", "cancelled", "timed_out"}, o.Status) && len(o.ChangedPaths)+len(o.PassedChecks) == 0 && o.DiffDigest == "" && o.ReportDigest == "" && p.DiffID == "" && p.ReportID == ""
	}
	if len(p.Diff) == 0 || len(p.Report) == 0 || p.DiffID == "" || p.ReportID == "" || p.DiffID == p.ReportID ||
		hash(p.Diff) != o.DiffDigest || hash(p.Report) != o.ReportDigest || !paths(o.ChangedPaths) {
		return false
	}
	for _, v := range o.ChangedPaths {
		if !slices.Contains(r.AllowedPaths, v) {
			return false
		}
	}
	if o.Status == "passed" {
		return !p.TestFailed && slices.Equal(o.PassedChecks, r.Checks)
	}
	if !p.TestFailed || len(o.PassedChecks) >= len(r.Checks) {
		return false
	}
	for _, v := range o.PassedChecks {
		if !slices.Contains(r.Checks, v) {
			return false
		}
	}
	return true
}

func deadline(first time.Time, g group, remaining time.Time) time.Time {
	minutes := g.Minutes
	if g.Mode == "autonomous_repair" {
		minutes = min(minutes, 30)
	}
	end := first.Add(time.Duration(minutes) * time.Minute)
	if remaining.Before(end) {
		return remaining
	}
	return end
}

func (s Store) run(ctx context.Context, x Execution) (Output, Proof, error) {
	r := x.Request
	r.Checks = slices.Clone(r.Checks)
	r.AllowedPaths = slices.Clone(r.AllowedPaths)
	c, cancel := context.WithDeadline(ctx, r.Deadline)
	defer cancel()
	out, err := s.Runner.Run(c, r)
	cleanup, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	p, inspectErr := s.Sandbox.Inspect(cleanup, x)
	if err != nil || inspectErr != nil || c.Err() != nil || !verify(x.Request, out, p) {
		return Output{}, Proof{}, ErrStopped
	}
	return out, p, nil
}

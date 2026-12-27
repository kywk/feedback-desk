package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type Request struct {
	Version      string    `json:"version"`
	AttemptID    string    `json:"attemptId"`
	Number       int       `json:"number"`
	BaseCommit   string    `json:"baseCommit"`
	AllowedPaths []string  `json:"allowedPaths"`
	PatchDigest  string    `json:"patchDigest"`
	Checks       []string  `json:"checks"`
	Deadline     time.Time `json:"deadline"`
	Network      string    `json:"network"`
}
type Output struct {
	Version      string   `json:"version"`
	AttemptID    string   `json:"attemptId"`
	BaseCommit   string   `json:"baseCommit"`
	Status       string   `json:"status"`
	ChangedPaths []string `json:"changedPaths"`
	DiffDigest   string   `json:"diffDigest,omitempty"`
	ReportDigest string   `json:"reportDigest,omitempty"`
	PassedChecks []string `json:"passedChecks"`
	ElapsedMS    int64    `json:"elapsedMs"`
	Reclaimed    bool     `json:"reclaimed"`
}

func digest(b []byte) string       { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
func match(pattern, s string) bool { return regexp.MustCompile(pattern).MatchString(s) }
func unique(list []string) bool {
	seen := map[string]bool{}
	for _, s := range list {
		if s == "" || seen[s] {
			return false
		}
		seen[s] = true
	}
	return len(list) > 0
}
func decode(in io.Reader) (Request, bool) {
	var r Request
	b, e := io.ReadAll(io.LimitReader(in, 65537))
	if e != nil || len(b) > 65536 || !utf8.Valid(b) || json.Unmarshal(b, &r) != nil {
		return r, false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, _ := d.Token(); t != json.Delim('{') {
		return r, false
	}
	fields := map[string]bool{}
	for d.More() {
		k, _ := d.Token()
		var v json.RawMessage
		if fields[k.(string)] || d.Decode(&v) != nil || string(v) == "null" {
			return r, false
		}
		fields[k.(string)] = true
		if k == "deadline" && !match(`^"[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z"$`, string(v)) {
			return r, false
		}
	}
	for _, k := range strings.Fields("version attemptId number baseCommit allowedPaths patchDigest checks deadline network") {
		if !fields[k] {
			return r, false
		}
	}
	return r, len(fields) == 9 && r.Version == "1" && match("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$", r.AttemptID) &&
		match("^([0-9a-f]{40}|[0-9a-f]{64})$", r.BaseCommit) && match("^sha256:[0-9a-f]{64}$", r.PatchDigest) && unique(r.AllowedPaths) && unique(r.Checks)
}

// The node supplies a canonical root. No path component may redirect scratch
// files through a symlink, even when the leaf itself has private permissions.
func privateRoot(root string) bool {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return false
	}
	resolved, err := filepath.EvalSymlinks(root)
	return err == nil && resolved == root && directory(root, 0700)
}

func scratch(attempt string) (string, error) {
	if !privateRoot(attempt) {
		return "", os.ErrPermission
	}
	return os.MkdirTemp(attempt, "repair-")
}

func run(parent context.Context, root string, r Request) (out Output) {
	start := time.Now()
	out = Output{Version: r.Version, AttemptID: r.AttemptID, BaseCommit: r.BaseCommit, Status: "blocked", ChangedPaths: []string{}, PassedChecks: []string{}, Reclaimed: true}
	ctx, cancel := context.WithDeadline(parent, r.Deadline)
	defer cancel()
	defer func() {
		now := time.Now()
		out.ElapsedMS = now.Sub(start).Milliseconds()
		err := ctx.Err()
		// The supervisor's deadline SIGTERM may beat our local timer.
		expired := err == context.DeadlineExceeded || !now.Before(r.Deadline)
		if expired || err != nil || !out.Reclaimed {
			out.Status = "blocked"
			if expired {
				out.Status = "timed_out"
			} else if err == context.Canceled {
				out.Status = "cancelled"
			}
			out.ChangedPaths = []string{}
			out.PassedChecks = []string{}
			out.DiffDigest = ""
			out.ReportDigest = ""
		}
	}()
	if r.Number < 1 || r.Number > 3 || r.Deadline.Sub(start) > 30*time.Minute || ctx.Err() != nil || r.Network != "none" || !slices.Equal(r.Checks, []string{"unit", "regression"}) || !validPatterns(r.AllowedPaths) {
		return
	}
	attempt := root + "/" + r.AttemptID
	if !privateRoot(root) || !directory(attempt, 0700) || !directory(attempt+"/out", 0700) {
		return
	}
	archive := attempt + "/out/"
	entries, e := os.ReadDir(archive)
	if e != nil || len(entries) != 0 || os.Mkdir(archive+"evidence", 0700) != nil {
		return
	}
	tmp, e := scratch(attempt)
	if e != nil {
		return
	}
	defer func() {
		err := os.RemoveAll(tmp)
		_, stat := os.Lstat(tmp)
		out.Reclaimed = out.Reclaimed && err == nil && os.IsNotExist(stat)
	}()
	candidate, ok := prepare(ctx, tmp, attempt, r)
	if !ok {
		return
	}
	report, passed, reclaimed := sandbox(ctx, tmp, candidate)
	out.Reclaimed = reclaimed
	if report == nil || ctx.Err() != nil || !reclaimed {
		return
	}
	if os.WriteFile(archive+"evidence/diff", candidate.diff, 0400) != nil || os.WriteFile(archive+"evidence/report", report, 0400) != nil || os.Chmod(archive+"evidence", 0500) != nil {
		return
	}
	out.Status = "failed"
	if len(passed) == len(r.Checks) {
		out.Status = "passed"
	}
	out.ChangedPaths = candidate.paths
	out.PassedChecks = passed
	out.DiffDigest = digest(candidate.diff)
	out.ReportDigest = digest(report)
	return
}
func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	r, ok := decode(os.Stdin)
	if !ok || len(os.Args) != 2 {
		os.Exit(2)
	}
	if json.NewEncoder(os.Stdout).Encode(run(ctx, os.Args[1], r)) != nil {
		os.Exit(1)
	}
}

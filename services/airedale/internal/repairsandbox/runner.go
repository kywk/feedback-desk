package repairsandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"syscall"
	"time"
	"unicode/utf8"
)

const image = "sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e"

// A dedicated node is required. Never remove a resource by image or name.
func empty(ctx context.Context, dir string) bool {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "/usr/local/bin/docker", "--host=unix:///var/run/docker.sock", "--config="+dir, "ps", "-aq", "--no-trunc", "--filter", "ancestor="+image)
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}
	b, e := cmd.Output()
	return e == nil && len(b) == 0
}

func (a *Adapter) run(ctx context.Context, r Request) (Output, error) {
	a.mu.Lock()
	t := a.active
	if t == nil || t.done != nil || t.inspecting || !reflect.DeepEqual(r, t.x.Request) {
		a.mu.Unlock()
		return Output{}, denied
	}
	c, cancel := context.WithDeadline(ctx, r.Deadline)
	t.cancel = cancel
	t.done = make(chan struct{})
	a.mu.Unlock()
	defer close(t.done)
	defer cancel()
	t.out, t.err = a.launch(c, t)
	o := t.out
	o.PassedChecks = slices.Clone(o.PassedChecks)
	o.ChangedPaths = slices.Clone(o.ChangedPaths)
	return o, t.err
}

type bounded struct{ data bytes.Buffer }

func (b *bounded) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 65536 {
		return 0, denied
	}
	return b.data.Write(p)
}

func (a *Adapter) launch(ctx context.Context, t *attempt) (Output, error) {
	r := t.x.Request
	b, e := json.Marshal(r)
	entries, err := os.ReadDir(t.dir + "/out")
	if e != nil || err != nil || len(entries) != 0 || !privateRoot(a.root) || !t.intact() || !trusted(a.binary, a.binaryDigest) || a.objects.Authorize(ctx, t.x) != nil || !a.idle(ctx, t.dir) || ctx.Err() != nil {
		return Output{}, denied
	}
	return a.invoke(ctx, t, b)
}

func (a *Adapter) process(ctx context.Context, t *attempt, b []byte) (Output, error) {
	cmd := exec.CommandContext(ctx, a.binary, a.root)
	cmd.Dir = t.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + t.dir}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewReader(b)
	var buf bounded
	cmd.Stdout = &buf
	// Leave time for the runner's bounded Docker create and cleanup.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 30 * time.Second
	if cmd.Start() != nil {
		return Output{}, denied
	}
	err := cmd.Wait()
	if syscall.Kill(-cmd.Process.Pid, 0) != syscall.ESRCH {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return Output{}, denied
	}
	// CommandContext returns the context error even after graceful exit.
	if !cmd.ProcessState.Success() || err != nil && err != ctx.Err() {
		return Output{}, denied
	}
	return t.result(ctx, buf.data.Bytes())
}

func (t *attempt) result(ctx context.Context, data []byte) (Output, error) {
	o, err := t.decode(data)
	if err != nil {
		return Output{}, denied
	}
	// SIGTERM carries no reason. The supervisor context retains the first
	// stop cause even if runner cleanup crosses the request deadline.
	cause := ctx.Err()
	expired := !time.Now().Before(t.x.Request.Deadline)
	if o.Status == "cancelled" || o.Status == "timed_out" {
		if cause == context.Canceled {
			o.Status = "cancelled"
		} else if cause == context.DeadlineExceeded || expired {
			o.Status = "timed_out"
		}
	} else if cause != nil || expired {
		return Output{}, denied
	}
	return o, nil
}

func (t *attempt) decode(b []byte) (Output, error) {
	var o Output
	r := t.x.Request
	if !utf8.Valid(b) || json.Unmarshal(b, &o) != nil || o.Version != r.Version || o.AttemptID != r.AttemptID || o.BaseCommit != r.BaseCommit ||
		!o.Reclaimed || o.ElapsedMS < 0 || o.ChangedPaths == nil || o.PassedChecks == nil {
		return Output{}, denied
	}
	// Check exact keys including omissions. Unmarshal alone folds case,
	// accepts null and silently merges repeated keys.
	canonical, _ := json.Marshal(o)
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil {
		return Output{}, denied
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return Output{}, denied
	}
	for d.More() {
		key, _ := d.Token()
		name, ok := key.(string)
		var v json.RawMessage
		if !ok || fields[name] == nil || d.Decode(&v) != nil || bytes.Equal(v, []byte("null")) {
			return Output{}, denied
		}
		delete(fields, name)
	}
	if len(fields) != 0 {
		return Output{}, denied
	}
	switch o.Status {
	case "passed", "failed":
		n := len(o.PassedChecks)
		if !slices.Equal(o.ChangedPaths, t.paths) || n > len(checks) || !slices.Equal(o.PassedChecks, checks[:n]) || (o.Status == "passed") != (n == len(checks)) ||
			o.DiffDigest != digest(t.diff) || !sha.MatchString(o.ReportDigest) {
			return Output{}, denied
		}
	case "blocked", "cancelled", "timed_out":
		if len(o.ChangedPaths)+len(o.PassedChecks) != 0 || o.DiffDigest != "" || o.ReportDigest != "" {
			return Output{}, denied
		}
	default:
		return Output{}, denied
	}
	return o, nil
}

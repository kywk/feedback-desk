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

	"collie/internal/repair"
)

const image = "sha256:d1bc0f00c05a24cd683dedbfc646002be4721ad993f09ea3f3188e55c2bfe319"

// A dedicated node is required. Never remove a resource by image or name.
func empty(ctx context.Context, dir string) bool {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, "/usr/local/bin/docker", "--host=unix:///var/run/docker.sock", "--config="+dir, "ps", "-aq", "--no-trunc", "--filter", "ancestor="+image)
	cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
	b, e := cmd.Output()
	return e == nil && len(b) == 0
}

func (a *Adapter) Run(ctx context.Context, r repair.Request) (repair.Output, error) {
	a.mu.Lock()
	t := a.active
	if t == nil || t.done != nil || t.inspecting || !reflect.DeepEqual(r, t.x.Request) {
		a.mu.Unlock()
		return repair.Output{}, denied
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

func (a *Adapter) launch(ctx context.Context, t *attempt) (repair.Output, error) {
	r := t.x.Request
	b, e := json.Marshal(r)
	entries, err := os.ReadDir(t.dir + "/out")
	if e != nil || err != nil || len(entries) != 0 || !t.intact() || !empty(ctx, t.dir) {
		return repair.Output{}, denied
	}
	cmd := exec.CommandContext(ctx, a.binary, a.root)
	cmd.Dir = t.dir
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewReader(b)
	var buf bounded
	cmd.Stdout = &buf
	// Leave time for the runner's bounded Docker create and cleanup.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 30 * time.Second
	if cmd.Start() != nil {
		return repair.Output{}, denied
	}
	err = cmd.Wait()
	if syscall.Kill(-cmd.Process.Pid, 0) != syscall.ESRCH {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return repair.Output{}, denied
	}
	// CommandContext returns the context error even after graceful exit.
	if !cmd.ProcessState.Success() || err != nil && err != ctx.Err() {
		return repair.Output{}, denied
	}
	return t.result(ctx, buf.data.Bytes())
}

func (t *attempt) result(ctx context.Context, data []byte) (repair.Output, error) {
	o, err := t.decode(data)
	if err != nil {
		return repair.Output{}, denied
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
		return repair.Output{}, denied
	}
	return o, nil
}

func (t *attempt) decode(b []byte) (repair.Output, error) {
	var o repair.Output
	r := t.x.Request
	if !utf8.Valid(b) || json.Unmarshal(b, &o) != nil || o.Version != r.Version || o.AttemptID != r.AttemptID || o.BaseCommit != r.BaseCommit ||
		!o.Reclaimed || o.ElapsedMS < 0 || o.ChangedPaths == nil || o.PassedChecks == nil {
		return repair.Output{}, denied
	}
	// Check exact keys including omissions. Unmarshal alone folds case,
	// accepts null and silently merges repeated keys.
	canonical, _ := json.Marshal(o)
	var fields map[string]json.RawMessage
	if json.Unmarshal(canonical, &fields) != nil {
		return repair.Output{}, denied
	}
	d := json.NewDecoder(bytes.NewReader(b))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return repair.Output{}, denied
	}
	for d.More() {
		key, _ := d.Token()
		name, ok := key.(string)
		var v json.RawMessage
		if !ok || fields[name] == nil || d.Decode(&v) != nil || bytes.Equal(v, []byte("null")) {
			return repair.Output{}, denied
		}
		delete(fields, name)
	}
	if len(fields) != 0 {
		return repair.Output{}, denied
	}
	switch o.Status {
	case "passed", "failed":
		n := len(o.PassedChecks)
		if !slices.Equal(o.ChangedPaths, t.paths) || n > len(checks) || !slices.Equal(o.PassedChecks, checks[:n]) || (o.Status == "passed") != (n == len(checks)) ||
			o.DiffDigest != digest(t.diff) || !sha.MatchString(o.ReportDigest) {
			return repair.Output{}, denied
		}
	case "blocked", "cancelled", "timed_out":
		if len(o.ChangedPaths)+len(o.PassedChecks) != 0 || o.DiffDigest != "" || o.ReportDigest != "" {
			return repair.Output{}, denied
		}
	default:
		return repair.Output{}, denied
	}
	return o, nil
}

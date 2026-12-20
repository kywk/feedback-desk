// Command agent-bridge pulls one job at a time. The local executable must
// itself be a trusted isolation runner. No command comes from the network.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

type object = map[string]any
type client struct {
	endpoint, credential, runner, journal string
	interval                              time.Duration
}

var stopped = errors.New("stop")
var unavailable = errors.New("unavailable")

func key() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func (c client) post(ctx context.Context, path string, payload any) ([]byte, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.endpoint+path, bytes.NewReader(b))
	if err != nil {
		return nil, unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.credential != "" {
		req.Header.Set("Authorization", "Bearer "+c.credential)
	}
	h := http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := h.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 && res.StatusCode < 500 {
		return nil, stopped
	}
	if res.StatusCode != 200 {
		return nil, unavailable
	}
	return io.ReadAll(io.LimitReader(res.Body, 3<<20))
}
func (c client) call(ctx context.Context, name string, args object, out any) error {
	b, err := c.post(ctx, "", object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": name, "arguments": args}})
	if err != nil {
		return err
	}
	var msg struct {
		Result struct{ StructuredContent json.RawMessage }
	}
	if json.Unmarshal(b, &msg) != nil || json.Unmarshal(msg.Result.StructuredContent, out) != nil {
		return unavailable
	}
	return nil
}

type claim struct {
	AttemptID           string
	LeaseToken          int64
	ExpiresAt, Deadline time.Time
	Input               json.RawMessage
	Tools               []string
	InstructionID       string
}

func (c client) once(ctx context.Context) error {
	var list struct {
		TaskIDs []string
		Cursor  string
	}
	if err := c.call(ctx, "task_list", object{"cursor": ""}, &list); err != nil || len(list.TaskIDs) == 0 {
		return err
	}
	var a claim
	if err := c.call(ctx, "task_claim", object{"taskId": list.TaskIDs[0], "operationKey": key()}, &a); err != nil {
		return err
	}
	if a.AttemptID == "" || a.LeaseToken < 1 || a.ExpiresAt.After(a.Deadline) || !time.Now().Before(a.ExpiresAt) {
		return stopped
	}
	return c.execute(ctx, a)
}

type bounded struct{ data bytes.Buffer }

func (b *bounded) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 900<<10 {
		return 0, stopped
	}
	return b.data.Write(p)
}

func (c client) execute(ctx context.Context, a claim) error {
	// Never expose the credential or server environment to the runner.
	data, _ := json.Marshal(object{"input": a.Input, "tools": a.Tools, "instructionId": a.InstructionID, "deadline": a.Deadline})
	cmd := exec.Command(c.runner)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdin = bytes.NewReader(data)
	var buf bounded
	cmd.Stdout = &buf
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return stopped
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	beat := object{"attemptId": a.AttemptID, "leaseToken": a.LeaseToken}
	var runErr error
	var reaped bool
loop:
	for time.Now().Before(a.ExpiresAt) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
			break loop
		case <-time.After(time.Until(a.ExpiresAt)):
			break loop
		case runErr = <-done:
			reaped = true
			break loop
		case <-ticker.C:
			var ack struct {
				Decision  string
				ExpiresAt time.Time
			}
			req, cancel := context.WithDeadline(ctx, a.ExpiresAt)
			err := c.call(req, "task_heartbeat", beat, &ack)
			cancel()
			if errors.Is(err, stopped) || !time.Now().Before(a.ExpiresAt) {
				break loop
			}
			if err != nil {
				continue
			}
			if ack.Decision != "continue" || ack.ExpiresAt.After(a.Deadline) {
				break loop
			}
			a.ExpiresAt = ack.ExpiresAt
		}
	}
	// Stop any descendants even if the direct child has exited.
	killErr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if !reaped {
		runErr = <-done
	}
	if killErr != nil && killErr != syscall.ESRCH {
		return stopped
	}
	if reaped && runErr == nil && ctx.Err() == nil && time.Now().Before(a.ExpiresAt) && json.Valid(buf.data.Bytes()) {
		req, cancel := context.WithDeadline(ctx, a.ExpiresAt)
		defer cancel()
		var receipt struct{ ReceiptID, State string }
		err := c.call(req, "task_submit", object{"attemptId": a.AttemptID, "leaseToken": a.LeaseToken, "operationKey": key(), "result": json.RawMessage(buf.data.Bytes())}, &receipt)
		if err == nil && receipt.ReceiptID != "" && receipt.State == "validating" {
			return nil
		}
	}
	// Never retry an ambiguous submission. Journal cleanup independently.
	stop, release := key(), key()
	// Keep local process evidence after the delivery journal is acknowledged.
	record, _ := json.Marshal(object{"attemptId": a.AttemptID, "leaseToken": a.LeaseToken, "stopRef": stop, "releaseRef": release, "pid": cmd.Process.Pid, "exitCode": cmd.ProcessState.ExitCode(), "waitStatus": cmd.ProcessState.String(), "reapedAt": time.Now().UTC(), "groupAbsent": killErr == syscall.ESRCH})
	if err := writeNew(c.journal+"."+release, record); err != nil {
		return err
	}
	b, _ := json.Marshal(object{"attemptId": a.AttemptID, "leaseToken": a.LeaseToken, "stopRef": stop, "releaseRef": release, "exitCode": cmd.ProcessState.ExitCode()})
	if err := writeNew(c.journal, b); err != nil {
		return err
	}
	return stopped
}
func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}
func (c client) flush(ctx context.Context) error {
	b, err := os.ReadFile(c.journal)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = c.post(ctx, "/report", json.RawMessage(b)); err != nil {
		return err
	}
	return os.Remove(c.journal)
}
func main() {
	endpoint := flag.String("endpoint", "", "HTTPS /bridge endpoint")
	file := flag.String("credential", "", "private credential file")
	runner := flag.String("runner", "", "absolute path to isolated runner")
	pair := flag.Bool("pair", false, "read pairing code from stdin and exit")
	flag.Parse()
	u, err := url.Parse(*endpoint)
	if err != nil {
		log.Fatal("invalid endpoint")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Host == "" || u.User != nil || u.Path != "/bridge" || u.RawQuery != "" || u.Fragment != "" || !(u.Scheme == "https" || u.Scheme == "http" && ip.IsLoopback()) || *file == "" {
		log.Fatal("invalid configuration")
	}
	c := client{endpoint: *endpoint, runner: *runner, journal: *file + ".pending", interval: 30 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *pair {
		code, err := io.ReadAll(io.LimitReader(os.Stdin, 128))
		var out struct{ Credential string }
		if _, statErr := os.Lstat(*file); !os.IsNotExist(statErr) || err != nil || c.call(ctx, "task_pair", object{"code": string(bytes.TrimSpace(code))}, &out) != nil || len(out.Credential) != 64 || writeNew(*file, []byte(out.Credential)) != nil {
			log.Fatal("pairing failed")
		}
		return
	}
	b, err := os.ReadFile(*file)
	info, statErr := os.Lstat(*file)
	if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || err != nil || len(b) != 64 || *runner == "" || (*runner)[0] != '/' {
		log.Fatal("invalid credential or runner")
	}
	c.credential = string(b)
	for ctx.Err() == nil {
		if c.flush(ctx) == nil {
			err := c.once(ctx)
			if err != nil && !errors.Is(err, stopped) && !errors.Is(err, unavailable) {
				log.Fatal("bridge failed")
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
	}
}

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
	"regexp"
	"syscall"
	"time"
)

const (
	claimsPath   = "/api/v1/agents/claims"
	exchangePath = "/api/v1/agent-pairings/exchange"
	cleanupPath  = "/api/v1/agents/cleanup"
)

var instanceID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
var receiptID = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var releaseID = regexp.MustCompile("^[0-9a-f]{32}$")
var credentialPattern = regexp.MustCompile("^[0-9a-f]{64}$")

type object = map[string]any
type client struct {
	endpoint, credential, runner, journal string
	interval                              time.Duration
}

var stopped = errors.New("stop")
var unavailable = errors.New("unavailable")

func key() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func (c client) post(ctx context.Context, path, operationKey string, payload any) ([]byte, error) {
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
	if operationKey != "" {
		req.Header.Set("Idempotency-Key", operationKey)
	}
	if path != exchangePath && c.credential != "" {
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
	want := http.StatusOK
	if path == cleanupPath {
		want = http.StatusAccepted
	}
	if res.StatusCode != want {
		return nil, unavailable
	}
	return io.ReadAll(io.LimitReader(res.Body, 3<<20))
}
func (c client) call(ctx context.Context, name string, args object, out any) error {
	b, err := c.post(ctx, claimsPath, "", object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": name, "arguments": args}})
	if err != nil {
		return err
	}
	var msg struct {
		JSONRPC string
		ID      int
		Error   json.RawMessage
		Result  struct {
			StructuredContent json.RawMessage
			IsError           bool
		}
	}
	if json.Unmarshal(b, &msg) != nil || msg.JSONRPC != "2.0" || msg.ID != 1 || msg.Error != nil || msg.Result.IsError {
		return stopped
	}
	if len(msg.Result.StructuredContent) == 0 || msg.Result.StructuredContent[0] != '{' || json.Unmarshal(msg.Result.StructuredContent, out) != nil {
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
	var input struct {
		Policy      string `json:"policy_revision"`
		Task        string `json:"task_ref"`
		Attempt     string `json:"attempt_ref"`
		Role        string `json:"role"`
		Instruction string `json:"instruction_revision"`
	}
	if json.Unmarshal(a.Input, &input) != nil || input.Task != list.TaskIDs[0] || input.Attempt != a.AttemptID || input.Role != "pm" ||
		input.Policy != "synthetic_pm" || input.Instruction != a.InstructionID || a.InstructionID == "" ||
		a.Tools == nil || len(a.Tools) != 0 || !instanceID.MatchString(a.AttemptID) ||
		a.LeaseToken < 1 || a.ExpiresAt.After(a.Deadline) || !time.Now().Before(a.ExpiresAt) {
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
	// Persist observations before submitting. A crash or lost ACK leaves only
	// cleanup to replay, never the result or the runner invocation.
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
	if reaped && runErr == nil && ctx.Err() == nil && time.Now().Before(a.ExpiresAt) && json.Valid(buf.data.Bytes()) {
		req, cancel := context.WithDeadline(ctx, a.ExpiresAt)
		defer cancel()
		var receipt struct{ ReceiptID, State string }
		err := c.call(req, "task_submit", object{"attemptId": a.AttemptID, "leaseToken": a.LeaseToken, "operationKey": key(), "result": json.RawMessage(buf.data.Bytes())}, &receipt)
		if err == nil && receiptID.MatchString(receipt.ReceiptID) && receipt.State == "validating" {
			return os.Remove(c.journal)
		}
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
	var pending struct{ ReleaseRef string }
	if json.Unmarshal(b, &pending) != nil || !releaseID.MatchString(pending.ReleaseRef) {
		return stopped
	}
	reply, err := c.post(ctx, cleanupPath, pending.ReleaseRef, json.RawMessage(b))
	if err != nil {
		return err
	}
	var receipt struct{ ReceiptID, State string }
	if json.Unmarshal(reply, &receipt) != nil || !receiptID.MatchString(receipt.ReceiptID) || receipt.State != "reconciling" {
		return unavailable
	}
	return os.Remove(c.journal)
}
func (c client) exchange(ctx context.Context, instance, code string) (string, error) {
	if !instanceID.MatchString(instance) || code == "" {
		return "", stopped
	}
	b, err := c.post(ctx, exchangePath, key(), object{"instanceRef": instance, "code": code})
	if err != nil {
		return "", err
	}
	var out struct{ Credential string }
	if json.Unmarshal(b, &out) != nil || !credentialPattern.MatchString(out.Credential) {
		return "", stopped
	}
	return out.Credential, nil
}

func bridgeOrigin(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", stopped
	}
	ip := net.ParseIP(u.Hostname())
	if u.Hostname() == "" || u.User != nil || endpoint != u.Scheme+"://"+u.Host+claimsPath || !(u.Scheme == "https" || u.Scheme == "http" && ip.IsLoopback()) {
		return "", stopped
	}
	return u.Scheme + "://" + u.Host, nil
}

func main() {
	endpoint := flag.String("endpoint", "", "HTTPS /api/v1/agents/claims endpoint")
	file := flag.String("credential", "", "private credential file")
	runner := flag.String("runner", "", "absolute path to isolated runner")
	pair := flag.Bool("pair", false, "read pairing code from stdin and exit")
	instance := flag.String("instance-ref", "", "paired instance UUID for -pair")
	flag.Parse()
	origin, err := bridgeOrigin(*endpoint)
	if err != nil || *file == "" {
		log.Fatal("invalid configuration")
	}
	c := client{endpoint: origin, runner: *runner, journal: *file + ".pending", interval: 20 * time.Second}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if *pair {
		code, err := io.ReadAll(io.LimitReader(os.Stdin, 129))
		if _, statErr := os.Lstat(*file); !os.IsNotExist(statErr) || err != nil || len(code) > 128 {
			log.Fatal("pairing failed")
		}
		credential, err := c.exchange(ctx, *instance, string(bytes.TrimSpace(code)))
		if err != nil || writeNew(*file, []byte(credential)) != nil {
			log.Fatal("pairing failed")
		}
		return
	}
	b, err := os.ReadFile(*file)
	info, statErr := os.Lstat(*file)
	if statErr != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || err != nil || !credentialPattern.Match(b) || *runner == "" || (*runner)[0] != '/' {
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

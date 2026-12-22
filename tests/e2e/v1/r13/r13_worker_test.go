package main

import (
	"context"

	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/whippet/corgi/internal/scheduler/outbound"
	corgi "github.com/whippet/corgi/sdks/go"
)

var lostCancel = errors.New("injected response loss")

type dropCancel struct{ accepted bool }

func (d *dropCancel) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	resp.Body.Close()
	d.accepted = true
	return nil, lostCancel
}

// The outbound adapter owns the slot until it reaps its executor and releases it.
func observeStop(t *testing.T, client *corgi.Client, a corgi.Agent, req outbound.A2ARequestPayload, agent string) map[string]any {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	slot, err := os.CreateTemp(t.TempDir(), "slot")
	must(err)
	defer slot.Close()
	must(syscall.Flock(int(slot.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	probe, err := os.Open(slot.Name())
	must(err)
	defer probe.Close()
	acquire := func() error { return syscall.Flock(int(probe.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

	// A pipe-bound synthetic executor acknowledges the exact attempt, then blocks.
	cmd := exec.CommandContext(ctx, "/bin/cat")
	cmd.Env = []string{}
	in, err := cmd.StdinPipe()
	must(err)
	out, err := cmd.StdoutPipe()
	must(err)
	must(cmd.Start())
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	ping := func() {
		_, err := io.WriteString(in, req.AttemptID)
		must(err)
		buf := make([]byte, len(req.AttemptID))
		_, err = io.ReadFull(out, buf)
		must(err)
		if string(buf) != req.AttemptID {
			t.Fatal("wrong executor")
		}
	}
	ping()
	fault := &dropCancel{}
	faulty := *client
	faulty.HTTPClient = &http.Client{Transport: fault}
	_, err = faulty.CancelTask(ctx, a, req.TaskID)
	if !fault.accepted || !errors.Is(err, lostCancel) {
		t.Fatalf("cancel fault not reached: %v", err)
	}
	task, err := client.GetTask(ctx, a, req.TaskID)
	must(err)
	state := task["status"].(map[string]any)["state"]
	if task["id"] != req.TaskID || state != "TASK_STATE_CANCELED" {
		t.Fatalf("unexpected state %v", state)
	}
	ping()
	if !errors.Is(acquire(), syscall.EWOULDBLOCK) {
		t.Fatal("slot free during execution")
	}
	report := map[string]any{"task": req.TaskID, "attempt": req.AttemptID, "agent": agent, "message": "mm-1",
		"stopSource": "synthetic-adapter", "recoveredAfterReplyLoss": true, "cancelHTTP": 200, "cancelReplyDropped": true, "state": state,
		"aliveWithSlotAtCancel": time.Now().UTC()}
	must(cmd.Process.Signal(syscall.SIGTERM))
	err = cmd.Wait()
	if err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatal("expected SIGTERM exit")
	}
	if !errors.Is(acquire(), syscall.EWOULDBLOCK) {
		t.Fatal("exit must precede slot release")
	}
	report["executorSIGTERMWithSlotHeld"] = time.Now().UTC()
	must(slot.Close())
	must(acquire())
	report["adapterSlotReacquired"] = time.Now().UTC()
	must(probe.Close())
	return report
}

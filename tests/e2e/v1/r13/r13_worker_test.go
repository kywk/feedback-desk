package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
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
func observeStop(t *testing.T, client *corgi.Client, a corgi.Agent, req outbound.A2ARequestPayload, agent string, ws *websocket.Conn, adapter func(string) bool) map[string]any {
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
	if adapter != nil {
		adapter("cancel")
	} else {
		fault := &dropCancel{}
		faulty := *client
		faulty.HTTPClient = &http.Client{Transport: fault}
		_, err = faulty.CancelTask(ctx, a, req.TaskID)
		if !fault.accepted || !errors.Is(err, lostCancel) {
			t.Fatalf("cancel fault not reached: %v", err)
		}
	}
	var frame outbound.Frame
	must(wsjson.Read(ctx, ws, &frame))
	var notice outbound.A2ARequestPayload
	must(json.Unmarshal(frame.Payload, &notice))
	if frame.FrameType != outbound.FrameA2ARequest || notice.Operation != "cancel" || notice.ProjectID != req.ProjectID || notice.TaskID != req.TaskID || notice.AttemptID != req.AttemptID {
		t.Fatal("missing matching gateway cancellation")
	}
	phases := map[string]bool{}
	proof := map[string]any{"projectId": notice.ProjectID, "taskId": notice.TaskID, "attemptId": notice.AttemptID}
	verify := func(phase string) {
		t.Helper()
		if adapter != nil {
			phases[phase] = adapter(phase)
			return
		}
		direct, err := client.GetTask(ctx, a, req.TaskID)
		must(err)
		recovered, err := client.GetTaskByMessageID(ctx, a, "mm-1")
		must(err)
		for _, task := range []corgi.Object{direct, recovered} {
			md, _ := task["metadata"].(map[string]any)
			stop, _ := md[corgi.StopURI].(map[string]any)
			status, _ := task["status"].(map[string]any)
			if task["id"] != req.TaskID || status["state"] != "TASK_STATE_CANCELED" || stop["taskId"] != req.TaskID || stop["attemptId"] != req.AttemptID || stop["nodeId"] != agent {
				t.Fatalf("wrong %s execution", phase)
			}
			for _, key := range []string{"stoppedAtMs", "releasedAtMs"} {
				if stop[key] != proof[key] {
					t.Fatalf("unexpected %s at %s", key, phase)
				}
			}
			phases[phase] = corgi.ConfirmedStop(task, req.TaskID, req.AttemptID, agent)
			if phases[phase] != (phase == "released") {
				t.Fatalf("wrong confirmation at %s", phase)
			}
		}
	}
	submit := func(phase string) {
		t.Helper()
		b, err := json.Marshal(proof)
		must(err)
		must(wsjson.Write(ctx, ws, outbound.Frame{FrameType: outbound.FrameStop, CorrelationID: req.AttemptID, Payload: b}))
		var reply outbound.Frame
		must(wsjson.Read(ctx, ws, &reply))
		if reply.FrameType != outbound.FrameAck {
			t.Fatalf("stop rejected at %s", phase)
		}
		verify(phase)
	}
	verify("pending")
	ping()
	if !errors.Is(acquire(), syscall.EWOULDBLOCK) {
		t.Fatal("slot free during execution")
	}
	report := map[string]any{"task": req.TaskID, "attempt": req.AttemptID, "agent": agent,
		"stopSource": "synthetic-adapter", "recoveredAfterReplyLoss": true, "state": "TASK_STATE_CANCELED", "confirmedStop": phases, "executionStop": proof,
		"aliveWithSlotAtCancel": time.Now().UTC()}
	if adapter == nil {
		report["message"] = "mm-1"
		report["cancelReplyDropped"] = true
		report["cancelHTTP"] = 200
	}
	must(cmd.Process.Signal(syscall.SIGTERM))
	err = cmd.Wait()
	if err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGTERM {
		t.Fatal("expected SIGTERM exit")
	}
	if !errors.Is(acquire(), syscall.EWOULDBLOCK) {
		t.Fatal("exit must precede slot release")
	}
	exited := time.Now().UTC()
	report["executorSIGTERMWithSlotHeld"] = exited
	proof["stoppedAtMs"] = float64(exited.UnixMilli())
	submit("exited")
	must(slot.Close())
	must(acquire())
	released := time.Now().UTC()
	report["adapterSlotReacquired"] = released
	must(probe.Close())
	proof["releasedAtMs"] = float64(released.UnixMilli())
	submit("released")
	return report
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/whippet/corgi/internal/scheduler/outbound"
	corgi "github.com/whippet/corgi/sdks/go"
)

// Count actual HTTP sends, including any attempts hidden by remote deduplication.
type gatewayBoundary struct {
	next           http.Handler
	sends, lookups atomic.Int32
	dropped        atomic.Bool
}

func (b *gatewayBoundary) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Corgi-Message-Id") != "" {
		b.lookups.Add(1)
	}
	if strings.HasSuffix(r.URL.Path, "/message:send") && b.sends.Add(1) == 1 {
		rec := httptest.NewRecorder()
		b.next.ServeHTTP(heldReply{rec, w}, r)
		var res struct{ Task struct{ ID string } }
		if rec.Code/100 == 2 && json.Unmarshal(rec.Body.Bytes(), &res) == nil && res.Task.ID != "" {
			b.dropped.Store(true)
			panic(http.ErrAbortHandler)
		}
		http.Error(w, "not accepted", rec.Code)
		return
	}
	b.next.ServeHTTP(w, r)
}

type adapterCommand struct {
	Op, Origin, Key, Dir, Project, External, Context, Attempt, Node string
	Public                                                          []byte
	Dispatched                                                      int64
	Children, Effects                                               int
	Input                                                           json.RawMessage
}
type adapterResponse struct{ Project, External, Context, Proof string }

func (c adapterCommand) call(t *testing.T, ctx context.Context, op string) adapterResponse {
	t.Helper()
	c.Op = op
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "./adapter")
	cmd.Stdin = bytes.NewReader(body)
	cmd.Env = []string{"TMPDIR=" + os.TempDir()}
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if op == "crash" {
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 73 {
			t.Fatal("did not reach adoption boundary")
		}
		return adapterResponse{}
	}
	if err != nil {
		t.Fatalf("adapter %s: %v", op, err)
	}
	var res adapterResponse
	if json.Unmarshal(out, &res) != nil || res.Project == "" || c.Project != "" && res.Project != c.Project {
		t.Fatalf("invalid binding at %s", op)
	}
	return res
}

func runCross(t *testing.T, ctx context.Context, ws *websocket.Conn, b *gatewayBoundary, c adapterCommand, children func(string) int) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("examples.json")
	must(err)
	var samples struct {
		PM struct{ Input, Output json.RawMessage }
	}
	must(json.Unmarshal(raw, &samples))
	claim := func() outbound.A2ARequestPayload {
		var f outbound.Frame
		must(wsjson.Read(ctx, ws, &f))
		var req outbound.A2ARequestPayload
		must(json.Unmarshal(f.Payload, &req))
		if f.FrameType != outbound.FrameA2ARequest || req.Operation != "send" || req.ProjectID != c.Project || req.AgentID != c.Node || req.AttemptID == "" || req.ContextID == "" || req.TaskID == "" {
			t.Fatal("invalid child assignment")
		}
		return req
	}
	c.Input = samples.PM.Input
	c.Dispatched = time.Now().UnixMilli()
	c.Project = c.call(t, ctx, "lost").Project
	if !b.dropped.Load() {
		t.Fatal("send was not accepted")
	}
	first := claim()
	c.Attempt = first.AttemptID
	c.call(t, ctx, "replay")
	recovered := c.call(t, ctx, "recover")
	if recovered.External != first.TaskID || recovered.Context != first.ContextID || b.lookups.Load() == 0 || b.sends.Load() != 1 {
		t.Fatal("failed lost handle recovery")
	}
	c.External, c.Context = recovered.External, recovered.Context
	// The pipe-only executor has no tools. Independently check the child ledger.
	observe := func(op string) bool {
		c.Children = children(c.External)
		res := c.call(t, ctx, op)
		if op == "released" && (res.External != first.TaskID || res.Proof == "") {
			t.Fatal("missing stop proof")
		}
		return res.Proof != ""
	}
	report := observeStop(t, nil, corgi.Agent{}, first, c.Node, ws, observe)
	report["project"] = c.Project
	report["message"] = "attempt_ref-pm"
	report["children"] = c.Children
	report["effects"] = c.Effects

	// Reuse the same child and slot, but issue a fresh operation.
	c.External, c.Context, c.Attempt = "", "", ""
	c.Dispatched = time.Now().UnixMilli()
	replace := func(raw []byte) []byte {
		return bytes.ReplaceAll(raw, []byte("attempt_ref-pm"), []byte("attempt-success"))
	}
	c.Input = replace(samples.PM.Input)
	sent := c.call(t, ctx, "send")
	second := claim()
	if second.TaskID == first.TaskID || sent.External != second.TaskID || sent.Context != second.ContextID {
		t.Fatal("wrong second handle")
	}
	c.External, c.Context = sent.External, sent.Context
	var result map[string]any
	must(json.Unmarshal(replace(samples.PM.Output), &result))
	data, err := json.Marshal(outbound.A2AEventPayload{TaskID: second.TaskID, AttemptID: second.AttemptID, Status: &outbound.EventStatus{State: "completed"}, Artifacts: []*sdk.Artifact{{ID: "pm", Parts: sdk.ContentParts{sdk.NewDataPart(result)}}}})
	must(err)
	must(wsjson.Write(ctx, ws, outbound.Frame{FrameType: outbound.FrameA2AEvent, CorrelationID: second.AttemptID, Payload: data}))
	var ack outbound.Frame
	must(wsjson.Read(ctx, ws, &ack))
	if ack.FrameType != outbound.FrameAck {
		t.Fatal("completion not acknowledged")
	}
	c.call(t, ctx, "crash")
	c.call(t, ctx, "replay")
	c.call(t, ctx, "takeover")
	resumed := c.call(t, ctx, "resume")
	if resumed.External != sent.External || resumed.Proof == "" || b.sends.Load() != 2 {
		t.Fatal("restart did not reconcile exactly two sends")
	}
	report["adapter"] = "collie"
	report["httpSends"] = b.sends.Load()
	report["messageLookups"] = b.lookups.Load()
	report["completedTask"] = sent.External
	report["authenticatedAfterRestart"] = true
	report["staleWriterDenied"] = true
	data, err = json.Marshal(report)
	must(err)
	must(os.WriteFile(os.Getenv("R13_REPORT"), data, 0600))
}

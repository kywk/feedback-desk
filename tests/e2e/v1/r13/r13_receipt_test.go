package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/whippet/corgi/internal/scheduler/outbound"
	corgi "github.com/whippet/corgi/sdks/go"
)

// Capture the very response decoded by the SDK, before data becomes a Go map.
type taskWire struct{ body bytes.Buffer }

func (w *taskWire) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		w.body.Reset()
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(resp.Body, &w.body), resp.Body}
	}
	return resp, err
}

func verifySuccess(t *testing.T, client *corgi.Client, a corgi.Agent, ws *websocket.Conn, node string) map[string]any {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	input := managerInput("synthetic result")
	input["message"].(corgi.Object)["messageId"] = "success-1"
	res, err := client.SendMessage(ctx, a, input)
	must(err)
	id := res["task"].(map[string]any)["id"].(string)
	var frame outbound.Frame
	must(wsjson.Read(ctx, ws, &frame))
	var req outbound.A2ARequestPayload
	must(json.Unmarshal(frame.Payload, &req))
	if frame.FrameType != outbound.FrameA2ARequest || req.Operation != "send" || req.TaskID != id || req.AttemptID == "" {
		t.Fatal("wrong success assignment")
	}
	data, err := json.Marshal(outbound.A2AEventPayload{
		TaskID: id, AttemptID: req.AttemptID, Status: &outbound.EventStatus{State: "completed"},
		Artifacts: []*sdk.Artifact{{ID: "result", Parts: sdk.ContentParts{sdk.NewDataPart(map[string]any{"result": "ok"})}}},
	})
	must(err)
	must(wsjson.Write(ctx, ws, outbound.Frame{FrameType: outbound.FrameA2AEvent, CorrelationID: req.AttemptID, Payload: data}))
	var ack outbound.Frame
	must(wsjson.Read(ctx, ws, &ack))
	if ack.FrameType != outbound.FrameAck {
		t.Fatal("completion not acknowledged")
	}
	keys, err := client.FetchJWKS(ctx)
	must(err)
	wire := &taskWire{}
	reader := *client
	reader.HTTPClient = &http.Client{Transport: wire}
	task, err := reader.GetTask(ctx, a, id)
	must(err)
	if task["id"] != id || task["status"].(map[string]any)["state"] != "TASK_STATE_COMPLETED" {
		t.Fatal("wrong completed task")
	}
	var raw struct {
		Artifacts []struct {
			Parts []struct{ Data json.RawMessage }
		}
	}
	must(json.Unmarshal(wire.body.Bytes(), &raw))
	if len(raw.Artifacts) != 1 || len(raw.Artifacts[0].Parts) != 1 {
		t.Fatal("expected one result")
	}
	original := raw.Artifacts[0].Parts[0].Data
	receipt := task["metadata"].(map[string]any)[corgi.ReceiptURI].(map[string]any)
	if string(original) != `{"result":"ok"}` || receipt["attemptId"] != req.AttemptID || receipt["nodeId"] != node || !corgi.VerifyReceipt(receipt, keys, id, original) {
		t.Fatal("original receipt rejected")
	}
	// Same JSON value with different bytes must also fail.
	if corgi.VerifyReceipt(receipt, keys, id, []byte(`{"result": "ok"}`)) || corgi.VerifyReceipt(receipt, keys, id, []byte(`{"result":"no"}`)) || corgi.VerifyReceipt(receipt, keys, "wrong", original) {
		t.Fatal("mismatched receipt accepted")
	}
	return map[string]any{"task": id, "attempt": req.AttemptID, "receipt": receipt["receiptId"], "outputSha256": receipt["outputSha256"], "originalVerified": true, "wrongBytesRejected": true, "wrongTaskRejected": true}
}

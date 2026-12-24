package corgi

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
)

// A non-JSON prefix keeps older Task files unambiguous. []byte uses base64:
// marshaling json.RawMessage would change the signed bytes.
const evidencePrefix = "collie-corgi/get/v1\n"

type observation struct {
	ID, ContextID, State  string
	Timestamp             *time.Time
	Output, Receipt, Stop []byte
}

func readObservation(raw []byte) (observation, error) {
	var o observation
	b, ok := bytes.CutPrefix(raw, []byte(evidencePrefix))
	if !ok || !uniqueJSON(b) || json.Unmarshal(b, &o) != nil || !segment.MatchString(o.ID) || !segment.MatchString(o.ContextID) {
		return observation{}, agent.ErrInvalid
	}
	for _, part := range [][]byte{o.Output, o.Receipt, o.Stop} {
		if part != nil && !uniqueJSON(part) {
			return observation{}, agent.ErrInvalid
		}
	}
	return o, nil
}

// Decode the fields needed for local verification without re-encoding output.
func decodeTask(raw []byte, t *remoteTask) error {
	if !bytes.HasPrefix(raw, []byte(evidencePrefix)) {
		if !uniqueJSON(raw) {
			return agent.ErrInvalid
		}
		return json.Unmarshal(raw, t)
	}
	o, err := readObservation(raw)
	if err != nil {
		return err
	}
	t.ID, t.ContextID, t.Status.State = o.ID, o.ContextID, o.State
	if o.Receipt != nil {
		var proof sdk.Object
		if json.Unmarshal(o.Receipt, &proof) != nil || proof == nil {
			return agent.ErrInvalid
		}
		t.Metadata = map[string]sdk.Object{sdk.ReceiptURI: proof}
	}
	if o.Output != nil {
		t.Artifacts = []artifact{{Parts: []map[string]json.RawMessage{{"data": o.Output}}}}
	}
	return nil
}

func stopFields(raw []byte) (sdk.Object, []byte, *time.Time, error) {
	if bytes.HasPrefix(raw, []byte(evidencePrefix)) {
		o, err := readObservation(raw)
		var stop map[string]any
		if err != nil || o.Output != nil || o.Receipt != nil || json.Unmarshal(o.Stop, &stop) != nil {
			return nil, nil, nil, ErrUnknown
		}
		// ConfirmedStop accepts a decoded object. Keep o.Stop for exact integers.
		task := sdk.Object{"id": o.ID, "contextId": o.ContextID, "status": map[string]any{"state": o.State}, "metadata": map[string]any{sdk.StopURI: stop}}
		return task, o.Stop, o.Timestamp, nil
	}
	var task sdk.Object
	var exact struct {
		Metadata  map[string]json.RawMessage
		Status    struct{ Timestamp *time.Time }
		Artifacts []json.RawMessage
	}
	if !uniqueJSON(raw) || json.Unmarshal(raw, &task) != nil || json.Unmarshal(raw, &exact) != nil || len(exact.Artifacts) != 0 || exact.Metadata[sdk.ReceiptURI] != nil {
		return nil, nil, nil, ErrUnknown
	}
	return task, exact.Metadata[sdk.StopURI], exact.Status.Timestamp, nil
}

// Only Get supplies evidence. Never infer missing fields from a previous task or Cancel.
func (x *Executor) observeGet(ctx context.Context, r rudy.Result) (agent.Event, error) {
	var contextID string
	var stamp *time.Time
	if json.Unmarshal(r.Metadata["a2a.contextId"], &contextID) != nil {
		return agent.Event{}, ErrUnknown
	}
	if raw, ok := r.Metadata["a2a.timestamp"]; ok && (json.Unmarshal(raw, &stamp) != nil || stamp == nil) {
		return agent.Event{}, ErrUnknown
	}
	var state string
	if !segment.MatchString(contextID) || !segment.MatchString(r.TaskID) || json.Unmarshal(r.Metadata["a2a.state"], &state) != nil {
		return agent.Event{}, ErrUnknown
	}
	o := observation{ID: r.TaskID, ContextID: contextID, State: state, Timestamp: stamp, Output: r.RawOutput, Receipt: r.Receipt, Stop: r.Metadata[sdk.StopURI]}
	if bytes.Equal(o.Output, []byte("[]")) && r.Status != rudy.StatusCompleted {
		o.Output = nil
	}
	// Rudy owns the protocol envelope. Validate business JSON before
	// publishing any evidence and keep the signed bytes intact.
	if o.Output != nil && !uniqueJSON(o.Output) {
		return agent.Event{}, agent.ErrInvalid
	}
	var key sdk.JWK
	switch r.Status {
	case rudy.StatusCompleted:
		if state != "TASK_STATE_COMPLETED" || r.Verification.Receipt.Status != rudy.Verified {
			if r.Verification.Receipt.Reason == rudy.ReasonKeysUnavailable {
				return agent.Event{}, ErrUnknown
			}
			return agent.Event{}, agent.ErrInvalid
		}
		var receipt struct{ JWS string }
		if json.Unmarshal(o.Receipt, &receipt) != nil {
			return agent.Event{}, agent.ErrInvalid
		}
		header, _, _ := strings.Cut(receipt.JWS, ".")
		var err error
		key, err = x.gateway.fixedKey(header)
		if err != nil {
			return agent.Event{}, err
		}
	case rudy.StatusCancelled:
		if state != "TASK_STATE_CANCELED" || x.task.State != "cancelling" {
			return agent.Event{}, ErrUnknown
		}
	case rudy.StatusAccepted:
		if state != "TASK_STATE_SUBMITTED" && state != "TASK_STATE_WORKING" {
			return agent.Event{}, ErrUnknown
		}
	default:
		return agent.Event{}, ErrUnknown
	}
	b, err := json.Marshal(o)
	if err != nil {
		return agent.Event{}, err
	}
	raw := append([]byte(evidencePrefix), b...)
	if _, err = x.remember(raw); err != nil {
		return agent.Event{}, err
	}
	g, t := x.gateway, x.task
	if t.State == "cancelling" {
		copyX := *x
		copyX.task.External, copyX.task.Context = o.ID, o.ContextID
		return copyX.receiveLookup(ctx, raw)
	}
	ref := g.proof(t, raw)
	if r.Status == rudy.StatusCompleted {
		k, err := json.Marshal(key)
		if err != nil {
			return agent.Event{}, err
		}
		if err = g.publish("key-"+ref, k, true); err != nil {
			return agent.Event{}, err
		}
	}
	if err = g.publish("proof-"+ref, raw, true); err != nil {
		return agent.Event{}, err
	}
	// Authenticate verifies the signature again with only the pinned key.
	return x.event(ctx, ref)
}

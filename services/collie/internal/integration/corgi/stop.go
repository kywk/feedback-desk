package corgi

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"github.com/jackc/pgx/v5"
	sdk "github.com/whippet/corgi/sdks/go"
)

// StopScope identifies the local dispatch and its persisted remote handle.
// The resolver never receives the Gateway's claimed attempt, node or times.
type StopScope struct {
	Organization, Workspace, Provider, Project, Alias string
	Version                                           int64
	Task, Attempt, Authorization, External, Context   string
}

// StopExpectation must come from independent, trusted local records for one
// Outbound execution. References attest completed checks, including no effects.
type StopExpectation struct {
	AttemptID, NodeID       string
	DispatchedAtMs          int64
	EffectsRef, SubtasksRef string
}

// StopResolver reads local evidence only. tx is nil during Lookup and is
// supplied by Store.Apply for a fresh check at adoption.
type StopResolver func(context.Context, pgx.Tx, StopScope) (StopExpectation, error)

// The atomic commit point is a manifest linking the immutable raw GetTask
// response and both reconciliation references. stop/v1 has no signature.
type stopRecord struct {
	RawRef   string
	Expected StopExpectation
}

func (x *Executor) receiveLookup(ctx context.Context, raw []byte) (agent.Event, error) {
	// Keep incomplete observations for diagnosis in the ordinary raw journal.
	// Authenticate never accepts these as a cancellation proof.
	rawRef := x.gateway.proof(x.task, raw)
	if err := x.gateway.publish("proof-"+rawRef, raw, true); err != nil {
		return agent.Event{}, err
	}
	task, err := x.remember(raw)
	if err != nil {
		return agent.Event{}, err
	}
	if task.Status.State != "TASK_STATE_CANCELED" {
		return agent.Event{}, ErrUnknown
	}
	g, t := x.gateway, x.task
	expected, err := g.expectedStop(ctx, nil, t, t.Handle())
	if err != nil {
		return agent.Event{}, err
	}
	data, err := json.Marshal(stopRecord{rawRef, expected})
	if err != nil {
		return agent.Event{}, ErrUnknown
	}
	r, err := g.verifyStop(t, raw, expected, g.stopRef(data))
	if err != nil {
		return agent.Event{}, err
	}
	if err = g.publish("get-stop-"+r.Proof, data, true); err != nil {
		return agent.Event{}, err
	}
	return agent.Event{Action: r.Status, Attempt: t.Attempt, Lease: t.Lease, OperationKey: r.OperationKey, External: r.External, Context: r.Context, Tokens: r.Tokens, Cost: r.Cost, Proof: r.Proof, Stop: r.Stop, Release: r.Release}, nil
}

func (g *Gateway) expectedStop(ctx context.Context, tx pgx.Tx, t agent.Task, h agent.Handle) (StopExpectation, error) {
	var zero StopExpectation
	if g.cfg.ResolveStop == nil || !g.matches(t) || t.State != "cancelling" || h.Attempt != t.Attempt ||
		!segment.MatchString(h.External) || !segment.MatchString(h.Context) || (t.External != "" || t.Context != "") && t.Handle() != h {
		return zero, ErrUnknown
	}
	x := Executor{gateway: g, task: t}
	intent, err := os.ReadFile(filepath.Join(g.cfg.Dir, "send-"+id(t.Attempt)))
	if err != nil || string(intent) != x.record()+" "+g.agent(t.Route.Target).CardURL {
		return zero, ErrUnknown
	}
	saved, err := os.ReadFile(filepath.Join(g.cfg.Dir, "handle-"+x.record()))
	want, _ := json.Marshal(h)
	if err != nil || string(saved) != string(want) {
		return zero, ErrUnknown
	}
	scope := StopScope{Organization: g.cfg.Organization, Workspace: g.cfg.Workspace, Provider: g.cfg.Provider, Version: g.cfg.Version, Project: g.project, Alias: t.Route.Target,
		Task: t.Task, Attempt: t.Attempt, Authorization: t.Authorization, External: h.External, Context: h.Context}
	e, err := g.cfg.ResolveStop(ctx, tx, scope)
	if err != nil || !segment.MatchString(e.AttemptID) || !segment.MatchString(e.NodeID) || e.DispatchedAtMs <= 0 ||
		!segment.MatchString(e.EffectsRef) || !segment.MatchString(e.SubtasksRef) {
		return zero, ErrUnknown
	}
	return e, nil
}

func (g *Gateway) stopRef(data []byte) string {
	return id("GetTask", g.principal, digest(data))
}

func (g *Gateway) verifyStop(t agent.Task, raw []byte, e StopExpectation, ref string) (authority.Receipt, error) {
	var zero authority.Receipt
	var task sdk.Object
	var exact struct {
		Metadata  map[string]json.RawMessage
		Status    struct{ Timestamp *time.Time }
		Artifacts []json.RawMessage
	}
	if !uniqueJSON(raw) || json.Unmarshal(raw, &task) != nil || task["contextId"] != t.Context ||
		!sdk.ConfirmedStop(task, t.External, e.AttemptID, e.NodeID) || json.Unmarshal(raw, &exact) != nil || len(exact.Artifacts) != 0 || exact.Metadata[sdk.ReceiptURI] != nil {
		return zero, ErrUnknown
	}
	// The SDK checks float64 values. Decode original integer tokens too, so
	// rounding cannot turn fractional or reversed observations into valid times.
	var times struct{ CanceledAtMs, StoppedAtMs, ReleasedAtMs int64 }
	if json.Unmarshal(exact.Metadata[sdk.StopURI], &times) != nil || times.CanceledAtMs < e.DispatchedAtMs ||
		exact.Status.Timestamp != nil && exact.Status.Timestamp.UnixMilli() != times.CanceledAtMs {
		return zero, ErrUnknown
	}
	if times.StoppedAtMs < times.CanceledAtMs {
		return zero, ErrUnknown
	}
	if times.ReleasedAtMs < times.StoppedAtMs || times.ReleasedAtMs > time.Now().UnixMilli() {
		return zero, ErrUnknown
	}

	return authority.Receipt{Source: "corgi", Provider: t.Route.Provider, Protocol: t.Route.Protocol, Attempt: t.Attempt,
		OperationKey: id("cancel", t.Attempt), External: t.External, Context: t.Context, Status: "cancelled", Proof: ref,
		Stop: id(ref, "stoppedAtMs"), Release: id(ref, "releasedAtMs"), Reconciled: true, Tokens: t.Tokens, Cost: t.Cost}, nil
}

func (g *Gateway) authenticateStop(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	var zero authority.Receipt
	data, err := os.ReadFile(filepath.Join(g.cfg.Dir, "get-stop-"+ref))
	var rec stopRecord
	var task remoteTask
	if err != nil || g.stopRef(data) != ref || json.Unmarshal(data, &rec) != nil || len(rec.RawRef) != 64 || !segment.MatchString(rec.RawRef) {
		return zero, ErrUnknown
	}
	raw, err := os.ReadFile(filepath.Join(g.cfg.Dir, "proof-"+rec.RawRef))
	if err != nil || g.proof(t, raw) != rec.RawRef || json.Unmarshal(raw, &task) != nil {
		return zero, ErrUnknown
	}
	h := agent.Handle{Attempt: t.Attempt, External: task.ID, Context: task.ContextID}
	expected, err := g.expectedStop(ctx, tx, t, h)
	if err != nil || expected != rec.Expected {
		return zero, ErrUnknown
	}
	t.External, t.Context = h.External, h.Context
	return g.verifyStop(t, raw, expected, ref)
}

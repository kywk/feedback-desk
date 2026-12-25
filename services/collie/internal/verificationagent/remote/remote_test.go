package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/a2a"
	"collie/internal/integration/corgi"
)

func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func encoded(t *testing.T, x any) []byte {
	t.Helper()
	b, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRemoteApproval(t *testing.T) {
	schema := json.RawMessage(`{"role":"reviewer"}`)
	target := corgi.Target{Alias: "review", Status: "available", Version: "v1", BusinessContractSchema: schema, Capabilities: []string{"text", "read"}, Recovery: true}
	c := Config{Approval: Approval{Source: "corgi", Publication: "v1", SchemaSHA256: hash(schema), Card: hash(encoded(t, target))}, Role: "reviewer", Alias: "review"}
	check := c.gateway().Approve
	if !check(t.Context(), target, "reviewer", []string{"text"}) || check(t.Context(), target, "rd", nil) || check(t.Context(), target, "reviewer", []string{"modify"}) {
		t.Fatal("role or capabilities")
	}
	changed := target
	changed.Capabilities = []string{"text"}
	if check(t.Context(), changed, "reviewer", []string{"text"}) {
		t.Fatal("lost approved capability outside the requested subset")
	}
	changed = target
	changed.Name = "other"
	if check(t.Context(), changed, "reviewer", []string{"text"}) {
		t.Fatal("changed card identity")
	}
	changed = target
	changed.Recovery = false
	noRecovery := c
	noRecovery.Card = hash(encoded(t, changed))
	if noRecovery.gateway().Approve(t.Context(), changed, "reviewer", []string{"text"}) {
		t.Fatal("matching fingerprint without recovery")
	}
	target.Version = "v2"
	if check(t.Context(), target, "reviewer", nil) {
		t.Fatal("changed publication")
	}
	target.Version = "v1"
	target.BusinessContractSchema = json.RawMessage("{}")
	if check(t.Context(), target, "reviewer", nil) {
		t.Fatal("changed schema")
	}
}

func TestRemoteSignedFailure(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	observer, signer, _ := ed25519.GenerateKey(nil)
	c := Config{Approval: Approval{Source: "external", Scope: "scope", Card: strings.Repeat("a", 64), Connection: "connection", ConnectionVersion: 1, Grant: "grant", GrantVersion: 2, Service: "sample", Address: "192.0.2.2", AuthScheme: "api_key", EvidenceDir: dir, ObserverKey: observer}, Org: "org", Workspace: "ws", Provider: "provider", Version: 1, Role: "qa", Alias: "bot", Dir: dir, Endpoint: "https://sample.invalid", Key: "synthetic", PublicKey: pub}
	input := encoded(t, map[string]string{"schema_version": "1.0", "role": "qa", "task_ref": "task", "attempt_ref": "attempt", "input_revision": "1", "policy_revision": "1", "instruction_revision": "1"})
	task := agent.Task{Request: agent.Request{Task: "task", Authorization: "auth", Currency: "USD", Deadline: time.Now().Add(time.Minute), Input: input}, State: "dispatched", Attempt: "attempt", Lease: 1, Route: agent.Route{Source: "external", Protocol: "a2a_1.0", Provider: c.Provider, ProviderVersion: 1, Target: c.Alias, Pin: agent.Pin{Version: 1, Scope: c.Scope, Card: c.Card, Connection: c.Connection, Grant: c.Grant, ConnectionVersion: 1, GrantVersion: 2}}}
	check := func(context.Context, agent.Task, string) error { return nil }
	x, err := c.Bind(ctx, task, true, check)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := x.(*a2a.Executor); !ok {
		t.Fatal("not external A2A")
	}
	binding := hash(encoded(t, []string{c.Org, c.Workspace, c.Provider, "1", c.Endpoint, c.Service, c.Alias, c.Card, hash(pub), task.Task, task.Attempt, task.Authorization, hash(input)}))
	now := time.Now().UTC()
	payload := encoded(t, map[string]any{"binding": binding, "attemptId": "attempt", "operationKey": "attempt", "taskId": "remote", "contextId": "session", "state": "TASK_STATE_FAILED", "currency": "USD", "stopRef": "exit", "releaseRef": "slot", "tokens": 3, "cost": 4, "expiresAt": now.Add(time.Minute)})
	raw := encoded(t, map[string]any{"id": "remote", "contextId": "session", "status": map[string]string{"state": "TASK_STATE_FAILED"}, "metadata": map[string]any{"receipt": map[string][]byte{"payload": payload, "signature": ed25519.Sign(priv, payload)}}})
	ref := hash(encoded(t, []string{binding, hash(raw)}))
	if err = os.WriteFile(filepath.Join(dir, "proof-"+ref), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Authenticate(ctx, nil, task, ref); err == nil {
		t.Fatal("provider alone authorized cleanup")
	}
	receipt := authority.Receipt{Source: "external", Protocol: "a2a_1.0", Provider: c.Provider, Attempt: "attempt", OperationKey: "attempt", Proof: ref, Status: "failed", Tokens: 3, Cost: 4, External: "remote", Context: "session", Stop: "exit", Release: "slot"}
	o := Observation{Digest: c.evidenceDigest(task, receipt, nil), ObservedAt: now, ExpiresAt: now.Add(time.Minute), UsageVerified: true, OperationsReconciled: true, Stopped: true}
	for _, released := range []bool{false, true} {
		o.Released = released
		msg := encoded(t, o)
		if err = os.WriteFile(filepath.Join(dir, o.Digest+".signed"), append(ed25519.Sign(signer, msg), msg...), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := c.Authenticate(ctx, nil, task, ref)
		if (err == nil) != released || got.Reconciled != released {
			t.Fatal("independent release proof", err)
		}
	}
	task.Route.Pin.GrantVersion++
	if _, err = c.Bind(ctx, task, false, check); err == nil {
		t.Fatal("stale grant")
	}
}

type remoteAttempt struct {
	calls []string
}

func (a *remoteAttempt) Send(context.Context, agent.Assignment) (agent.Event, error) {
	a.calls = append(a.calls, "send")
	return agent.Event{}, corgi.ErrUnknown
}
func (a *remoteAttempt) Lookup(context.Context, agent.Handle) (agent.Event, error) {
	a.calls = append(a.calls, "get")
	if len(a.calls) == 4 {
		return agent.Event{Action: "cancelled", Proof: "get"}, nil
	}
	return agent.Event{}, corgi.ErrUnknown
}
func (a *remoteAttempt) Cancel(context.Context, agent.Handle) (agent.Event, error) {
	a.calls = append(a.calls, "cancel")
	return agent.Event{Action: "cancelled", Proof: "cancel"}, nil
}
func TestCorgiWorkerSeparatesRecovery(t *testing.T) {
	a := new(remoteAttempt)
	task := agent.Task{State: "dispatched", Attempt: "attempt", Lease: 2}
	e, err := (corgiWorker{a, task}).Send(t.Context(), task.Assignment())
	if err != nil || e.Action != "unknown" || e.Attempt != task.Attempt || e.Lease != 2 || len(a.calls) != 1 {
		t.Fatal("dispatch grant reused", e, err)
	}
	task.State = "cancelling"
	e, err = (corgiWorker{a, task}).Cancel(t.Context(), task.Handle())
	if err != nil || e.Proof != "get" || strings.Join(a.calls, ",") != "send,get,cancel,get" {
		t.Fatal("missing Get confirmation", e, err)
	}
}

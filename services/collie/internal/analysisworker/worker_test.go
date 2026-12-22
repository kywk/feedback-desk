package analysisworker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"collie/internal/agent"
	"collie/internal/integration/openai"
	"collie/internal/platform"
	"github.com/google/uuid"
)

func fixture(t *testing.T) config {
	t.Helper()
	id := func() string { return uuid.Must(uuid.NewV7()).String() }
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return config{Binding: id(), Provider: id(), Definition: id(), Instruction: id(), Version: 1, Target: "sample", Protocol: "responses", Currency: "USD", Endpoint: "https://example.invalid/v1", Guide: "sample", Journal: dir, Key: "synthetic", InputPrice: 1, OutputPrice: 2, MaxOutput: 20, FramingTokens: 50, SummarySHA256: []string{fmt.Sprintf("%x", sha256.Sum256([]byte("sample")))}}
}

func TestTrustedConfig(t *testing.T) {
	c := fixture(t)
	path := filepath.Join(c.Journal, "config")
	raw, _ := json.Marshal(c)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := load(path); err != nil || got.revision == "" {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := load(path); err == nil {
		t.Fatal("public config accepted")
	}
	for _, edit := range []func(*config){
		func(c *config) { c.Key = "" }, func(c *config) { c.Protocol = "other" }, func(c *config) { c.Endpoint = "http://example.invalid" }, func(c *config) { c.SummarySHA256 = nil }, func(c *config) { c.Binding = "" }, func(c *config) { c.Journal = "relative" }, func(c *config) { c.Version = 0 },
	} {
		bad := c
		edit(&bad)
		if bad.valid() {
			t.Fatal("unsafe route accepted")
		}
	}
	c.Protocol = "a2a_1.0"
	c.Endpoint = "https://example.invalid"
	c.Parent = "parent"
	c.Remote.Source = "corgi"
	c.Remote.Scope = "child"
	c.Remote.Card = "card"
	c.Remote.Publication = "1"
	c.Remote.SchemaSHA256 = c.SummarySHA256[0]
	c.Remote.Connection = "conn"
	c.Remote.Grant = "grant"
	c.Remote.ConnectionVersion = 1
	c.Remote.GrantVersion = 1
	if c.valid() {
		t.Fatal("missing signing key accepted")
	}
	c.PublicKey = make([]byte, 32)
	c.PublicKey[0] = 1
	if !c.valid() {
		t.Fatal("corgi rejected")
	}
	for _, p := range []string{"mcp", "bridge"} {
		c := fixture(t)
		c.Protocol = p
		c.Key = ""
		c.Instance = uuid.Must(uuid.NewV7()).String()
		c.Listen = "127.0.0.1:1234"
		if !c.valid() {
			t.Fatal(p)
		}
		c.Listen = "0.0.0.0:1234"
		if c.valid() {
			t.Fatal("public listener accepted")
		}
	}
}

func TestPinnedAssignment(t *testing.T) {
	c := fixture(t)
	r := agent.Route{Source: "managed", Protocol: c.Protocol, Provider: c.Provider, ProviderVersion: c.Version, Definition: c.Definition, Instruction: c.Instruction, Target: c.Target}
	task := agent.Task{Route: r, Request: agent.Request{Input: json.RawMessage(`{"schema_version":"1.0","role":"pm","ticket_ref":"t","task_ref":"w","attempt_ref":"a","policy_revision":"1","instruction_revision":"1","input_revision":"1","summary":"sample","evidence_refs":[]}`), Currency: c.Currency, Phase: "triage", Required: []string{"text"}}}
	if !c.approved(task) {
		t.Fatal("approved summary denied")
	}
	cfg, guide, err := c.Resolve(t.Context(), platform.Scope{}, r)
	if err != nil || cfg.Model != r.Target || guide != c.Guide {
		t.Fatal("managed loader")
	}
	task.Route.ProviderVersion++
	if c.approved(task) {
		t.Fatal("changed provider accepted")
	}
	task.Route = r
	c.SummarySHA256 = nil
	if c.approved(task) {
		t.Fatal("unknown summary accepted")
	}
	if _, err := (&executor{}).Send(context.Background(), task.Assignment()); err == nil {
		t.Fatal("recovery permitted send")
	}
}

func TestJournalReceipt(t *testing.T) {
	c := fixture(t)
	w := Worker{cfg: c}
	task := agent.Task{Request: agent.Request{Task: "task"}, Attempt: "attempt", Lease: 1, Route: agent.Route{Source: "managed", Protocol: c.Protocol, Provider: c.Provider, ProviderVersion: c.Version, Definition: c.Definition, Instruction: c.Instruction, Target: c.Target}}
	v := openai.Evidence{Provider: c.Provider, Version: c.Version, Protocol: c.Protocol, Model: c.Target, Event: agent.Event{Action: "usage", Attempt: task.Attempt, Context: task.Task, Lease: 1, Tokens: 3, Cost: 4}}
	b, _ := json.Marshal(v)
	ref := fmt.Sprintf("%x", sha256.Sum256(b))
	if err := os.WriteFile(filepath.Join(c.Journal, ref), b, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := w.authenticate(t.Context(), nil, task, ref)
	if err != nil || got.Status != "running" || got.OperationKey != "attempt" || got.Cost != 4 || got.Tokens != 3 {
		t.Fatal(err)
	}
	task.Lease++
	if _, err := w.authenticate(t.Context(), nil, task, ref); err == nil {
		t.Fatal("stale proof accepted")
	}
}

func TestOnlyConfiguredPullProtocol(t *testing.T) {
	for _, tc := range []struct {
		protocol, path string
		status         int
	}{
		{"responses", "/mcp", 404}, {"bridge", "/mcp", 404}, {"mcp", "/bridge", 404},
		{"mcp", "/mcp", 405}, {"bridge", "/bridge", 405}, {"bridge", "/bridge/report", 400},
	} {
		w := Worker{cfg: config{Protocol: tc.protocol}}
		method := "GET"
		if tc.path == "/bridge/report" {
			method = "POST"
		}
		rec := httptest.NewRecorder()
		w.handler().ServeHTTP(rec, httptest.NewRequest(method, tc.path, nil))
		if rec.Code != tc.status {
			t.Fatalf("%s %s got %d", tc.protocol, tc.path, rec.Code)
		}
	}
}

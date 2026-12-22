package agentadmin

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"collie-contracts/routing"
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/corgi"
)

func TestServicePins(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "config")
	endpoint := "https://fixture.invalid/a2a"
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", endpoint)
	site := Site{Organization: id(), Workspace: id(), Provider: id(), Grant: id(), Connection: id(), SecretRef: id(), Resource: "advisor", GrantVersion: 2, ConnectionVersion: 3, Endpoint: endpoint, Address: netip.MustParseAddr("192.0.2.1"), Dir: dir, KeyFile: filepath.Join(dir, "fixture"), AuthScheme: "api_key", Alias: "advisor", Service: "fixture", Mode: "consultation", ScheduleUser: id(), Interval: "5m", Trial: &Limits{Tokens: 3000, Currency: "USD"}}
	if err := os.WriteFile(site.KeyFile, []byte(random()), 0600); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal([]Site{site})
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	h, err := Load(nil, file)
	if err != nil {
		t.Fatal(err)
	}
	q := DiscoveryRequest{Organization: site.Organization, Workspace: site.Workspace, Provider: site.Provider, Grant: site.Grant, Connection: site.Connection, Resource: site.Resource, ConnectionVersion: 3, GrantVersion: 2, ProviderVersion: 1, Executor: routing.ExternalA2A, Destination: hashParts(endpoint, site.SecretRef, site.AuthScheme)}
	v, err := h.site(q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.external(q, ""); err != nil {
		t.Fatal(err)
	}
	p := provider{DiscoveryRequest: q}
	if h.permitSample(p, "consultation") != nil || h.permitSample(p, "execution") == nil {
		t.Fatal("mode switch")
	}
	for _, edit := range []func(*DiscoveryRequest){
		func(x *DiscoveryRequest) { x.Workspace = id() },
		func(x *DiscoveryRequest) { x.GrantVersion++ },
		func(x *DiscoveryRequest) { x.ConnectionVersion++ },
		func(x *DiscoveryRequest) { x.Destination = hashParts(endpoint, site.SecretRef, "bearer") },
	} {
		bad := q
		edit(&bad)
		if _, err = h.site(bad); err == nil {
			t.Fatal("pin mismatch")
		}
	}
	t.Setenv("COLLIE_CONNECTION_ENDPOINTS", "")
	if _, err = h.site(q); err == nil {
		t.Fatal("removed approval")
	}
	if err = os.Chmod(site.KeyFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(nil, file); err == nil {
		t.Fatal("public key file")
	}
}

func TestPublicationAndTrialEvidence(t *testing.T) {
	schema := json.RawMessage(`{"type":"object"}`)
	site := Site{Resource: "parent", Endpoint: "https://gateway.invalid/v1", Publications: []Publication{{Alias: "bot", Version: "1", SchemaDigest: digest(string(schema)), Roles: []string{"pm"}, Capabilities: []string{"text"}}}}
	target := corgi.Target{Alias: "bot", Status: "available", Version: "1", Recovery: true, BusinessContractSchema: schema, Capabilities: []string{"text"}}
	if x := site.target(target); x.Mode != "execution" || !validTargets([]Target{x}) {
		t.Fatal("approved publication")
	}
	target.Version = "2"
	if site.target(target).Mode != "disabled" {
		t.Fatal("unapproved publication")
	}
	q := DiscoveryRequest{Organization: id(), Workspace: id(), Parent: site.Resource}
	q.ExternalID, q.CreationKey = projectKeys(q.Organization, q.Workspace, site.Endpoint, q.Parent)
	ext, key := projectKeys(q.Organization, q.Workspace, "https://gateway.invalid", q.Parent)
	if ext != q.ExternalID || key != q.CreationKey {
		t.Fatal("unstable project identity")
	}
	if _, err := site.project(t.Context(), q, ""); err == nil {
		t.Fatal("missing create permission")
	}
	task := agent.Task{Request: agent.Request{MaxTokens: 50}, Route: agent.Route{Pin: agent.Pin{Reason: "confirmed_sample"}}}
	if trialEvidence(t.Context(), nil, task, authority.Receipt{Tokens: 50}, nil) != nil || trialEvidence(t.Context(), nil, task, authority.Receipt{Tokens: 51}, nil) == nil || trialEvidence(t.Context(), nil, task, authority.Receipt{}, []string{"tool"}) == nil {
		t.Fatal("trial evidence")
	}
}

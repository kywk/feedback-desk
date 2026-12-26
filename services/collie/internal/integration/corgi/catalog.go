package corgi

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
	rc "github.com/kywk/rudy/corgi"
)

type Target struct {
	Alias, Name, Version, Description, Status string
	Capabilities                              []string
	BusinessContractSchema                    json.RawMessage
	Recovery                                  bool
}
type Snapshot struct {
	ProjectID string
	SyncedAt  time.Time
	Targets   []Target
}

func (g *Gateway) agent(alias string) sdk.Agent {
	return sdk.Agent{Alias: alias, CardURL: g.cfg.Origin + "/v1/projects/" + g.project + "/agents/" + alias + "/.well-known/agent-card.json"}
}

// The signed header selects a key ID, never the public key material.
func (g *Gateway) fixedKey(protected string) (sdk.JWK, error) {
	var h struct{ Kid string }
	raw := decode(protected)
	if !uniqueJSON(raw) || json.Unmarshal(raw, &h) != nil || strings.TrimSpace(h.Kid) == "" {
		return sdk.JWK{}, agent.ErrDenied
	}
	return sdk.JWK{Kid: h.Kid, Kty: "OKP", Crv: "Ed25519", Alg: "EdDSA", Use: "sig", X: b64.EncodeToString(g.cfg.PublicKey)}, nil
}

func (g *Gateway) target(alias string) rudy.Target {
	return rudy.Target{Kind: rudy.SourceCorgi, Protocol: rudy.A2AHTTPJSON, Gateway: g.cfg.Origin, ProjectID: g.project, Alias: alias,
		Endpoint: strings.TrimSuffix(g.agent(alias).CardURL, "/.well-known/agent-card.json") + "/http/v1"}
}

func (g *Gateway) forAlias(ctx context.Context, alias string) (*rc.Client, error) {
	if !segment.MatchString(alias) || !segment.MatchString(g.project) {
		return nil, agent.ErrDenied
	}
	return g.rudyClient(ctx, rudy.CorgiConfig{ProjectID: g.project, Alias: alias})
}

func (g *Gateway) resolve(ctx context.Context, c *rc.Client, alias string) (Target, rudy.Target, error) {
	// The management response also carries projectId and availability.
	// These scope assertions are not projected into Rudy's Agent.
	management, tr, err := g.client(ctx)
	if err != nil {
		return Target{}, rudy.Target{}, err
	}
	got, err := management.GetAgent(ctx, g.project, alias)
	if err != nil {
		return Target{}, rudy.Target{}, remoteError(err)
	}
	var scope struct {
		ProjectID string
		Available *bool
	}
	if json.Unmarshal(tr.raw, &scope) != nil || scope.ProjectID != "" && scope.ProjectID != g.project ||
		scope.Available != nil && !*scope.Available || got.Alias != alias || got.Status != "available" ||
		got.CardURL != g.agent(alias).CardURL || got.A2AHTTPURL != strings.TrimSuffix(g.target(alias).Endpoint, "/v1") {
		return Target{}, rudy.Target{}, agent.ErrDenied
	}
	r, err := c.Resolve(ctx)
	if errors.Is(err, rudy.UnsupportedCapability) || errors.Is(err, rudy.InvalidResponse) {
		return Target{}, rudy.Target{}, agent.ErrDenied
	}
	if err != nil {
		return Target{}, rudy.Target{}, rudyError(err)
	}
	var doc struct{ Signatures []struct{ Protected string } }
	raw := r.Card.Raw
	if r.Target != g.target(alias) || r.Agent.Alias != alias || r.Agent.Status != "available" || !uniqueJSON(raw) || json.Unmarshal(raw, &doc) != nil || len(doc.Signatures) != 1 {
		return Target{}, rudy.Target{}, agent.ErrDenied
	}
	k, err := g.fixedKey(doc.Signatures[0].Protected)
	if err != nil {
		return Target{}, rudy.Target{}, err
	}
	v, err := verifyCard(raw, k, g.agent(alias))
	if err != nil {
		return Target{}, rudy.Target{}, err
	}
	v.Status, v.Recovery, v.BusinessContractSchema = r.Agent.Status, r.Card.Recovery, r.Agent.InputSchema
	return v, r.Target, nil
}

// Catalog resolves every available alias. Paused aliases remain visible but unusable.
func (g *Gateway) Catalog(ctx context.Context) (Snapshot, error) {
	if g.recovery {
		return Snapshot{}, agent.ErrDenied
	}
	c, err := g.forAlias(ctx, "directory")
	if err != nil {
		return Snapshot{}, err
	}
	d, err := c.Discover(ctx)
	if err != nil {
		return Snapshot{}, rudyError(err)
	}
	if d.ProjectID != g.project {
		return Snapshot{}, agent.ErrDenied
	}
	out := Snapshot{ProjectID: g.project, Targets: []Target{}}
	for _, a := range d.Agents {
		if !segment.MatchString(a.Alias) {
			return Snapshot{}, agent.ErrDenied
		}
		target := Target{Alias: a.Alias, Status: a.Status}
		switch a.Status {
		case "paused":
		case "available":
			client, err := g.forAlias(ctx, a.Alias)
			if err != nil {
				return Snapshot{}, err
			}
			target, _, err = g.resolve(ctx, client, a.Alias)
			if err != nil {
				return Snapshot{}, err
			}
		default:
			return Snapshot{}, agent.ErrDenied
		}
		out.Targets = append(out.Targets, target)
	}
	out.SyncedAt = time.Now().UTC()
	return out, nil
}

// Probe checks discovery only. It never creates a child, sends a message,
// publishes a binding, or infers invoke/read/cancel permissions.
func Probe(ctx context.Context, c Config) (Snapshot, error) {
	g, err := configured(c)
	if err != nil {
		return Snapshot{}, err
	}
	g.project = c.Parent
	// Probe has no persisted binding. Pin its credential for this operation
	// before the first Rudy client is created, even for a parent-only probe.
	client, _, err := g.client(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	if c.Project != "" {
		obj, err := client.GetSubproject(ctx, c.Parent, c.Project)
		if err != nil {
			return Snapshot{}, remoteError(err)
		}
		if child, e := g.child(obj); e != nil || child != c.Project {
			return Snapshot{}, agent.ErrDenied
		}
		g.project = c.Project
	}
	return g.Catalog(ctx)
}

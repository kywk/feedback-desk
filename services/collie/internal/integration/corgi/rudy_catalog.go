package corgi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
	rc "github.com/kywk/rudy/corgi"
)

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

// Resolve every available alias. Paused aliases remain visible but unusable.
func (g *Gateway) rudyCatalog(ctx context.Context) (Snapshot, error) {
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

func (x *Executor) initialRecord(target rudy.Target) rudy.TaskRecord {
	t := x.task
	return rudy.TaskRecord{RequestID: t.Task, MessageID: t.Attempt, SourceID: t.Route.Provider, SourceVersion: fmt.Sprint(t.Route.ProviderVersion), Target: target, Status: rudy.StatusUnknown}
}

func (x *Executor) approved(ctx context.Context, role string, v Target) bool {
	return slices.Contains([]string{"pm", "rd", "qa", "reviewer"}, role) && v.Recovery &&
		len(v.BusinessContractSchema) > 0 && v.BusinessContractSchema[0] == '{' && uniqueJSON(v.BusinessContractSchema) &&
		x.gateway.cfg.Approve != nil && x.gateway.cfg.Approve(ctx, v, role, slices.Clone(x.task.Required))
}

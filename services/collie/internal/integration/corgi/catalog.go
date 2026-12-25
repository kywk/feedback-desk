package corgi

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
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
type page struct {
	Items            []sdk.Agent
	NextCursor, ETag string
}

func (g *Gateway) agent(alias string) sdk.Agent {
	return sdk.Agent{Alias: alias, CardURL: g.cfg.Origin + "/v1/projects/" + g.project + "/agents/" + alias + "/.well-known/agent-card.json"}
}

func (g *Gateway) inspect(ctx context.Context, c *sdk.Client, tr *capture, a sdk.Agent, key sdk.JWK) (Target, error) {
	var zero Target
	got, err := c.GetAgent(ctx, g.project, a.Alias)
	if err != nil {
		return zero, remoteError(err)
	}
	var d struct {
		ProjectID string
		Available *bool
	}
	if got.Alias != a.Alias || got.CardURL != a.CardURL || json.Unmarshal(tr.raw, &d) != nil || d.ProjectID != "" && d.ProjectID != g.project ||
		got.A2AHTTPURL != strings.TrimSuffix(a.CardURL, "/.well-known/agent-card.json")+"/http" ||
		got.Status != "available" && got.Status != "paused" || d.Available != nil && *d.Available != (got.Status == "available") {
		return zero, agent.ErrDenied
	}
	if got.Status == "paused" {
		return Target{Alias: a.Alias, Status: got.Status}, nil
	}
	var target Target
	tr.card = func(raw []byte) error {
		var e error
		target, e = verifyCard(raw, key, a)
		return e
	}
	support, err := c.SupportsRecovery(ctx, a)
	if err != nil {
		return zero, remoteError(err)
	}
	target.Status, target.Recovery, target.BusinessContractSchema = got.Status, support, got.BusinessContractSchema
	return target, nil
}

// Catalog and new sends use the same deployment switch.
func (g *Gateway) Catalog(ctx context.Context) (Snapshot, error) {
	switch os.Getenv("COLLIE_CORGI_DISPATCH") {
	case "", "rudy":
		return g.rudyCatalog(ctx)
	case "legacy":
	default:
		return Snapshot{}, agent.ErrDenied
	}
	var zero Snapshot
	if g.recovery {
		return zero, agent.ErrDenied
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	old := g.pages
	g.pages = nil
	c, tr, err := g.client(ctx)
	if err != nil {
		return zero, err
	}
	keys, err := c.FetchJWKS(ctx)
	if err != nil {
		return zero, remoteError(err)
	}
	key, err := g.pinned(keys)
	if err != nil {
		return zero, err
	}
	pages := map[string]page{}
	seen := map[string]bool{}
	out := Snapshot{ProjectID: g.project, Targets: []Target{}}
	for cursor := ""; ; {
		if _, ok := pages[cursor]; ok || len(pages) >= 100 {
			return zero, agent.ErrConflict
		}
		p := old[cursor]
		result, err := c.ListAgents(ctx, g.project, p.ETag, cursor)
		if err != nil {
			return zero, remoteError(err)
		}
		if result.NotModified {
			if p.ETag == "" || result.ETag != "" && result.ETag != p.ETag {
				return zero, agent.ErrDenied
			}
		} else {
			if result.Data == nil || result.Data.Items == nil {
				return zero, agent.ErrInvalid
			}
			p = page{result.Data.Items, result.Data.NextCursor, result.ETag}
		}
		pages[cursor] = p
		for _, a := range p.Items {
			if !segment.MatchString(a.Alias) || a.CardURL != g.agent(a.Alias).CardURL || seen[a.Alias] {
				return zero, agent.ErrDenied
			}
			seen[a.Alias] = true
			target, err := g.inspect(ctx, c, tr, a, key)
			if err != nil {
				return zero, err
			}
			out.Targets = append(out.Targets, target)
		}
		cursor = p.NextCursor
		if cursor == "" {
			break
		}
	}
	g.pages = pages
	out.SyncedAt = time.Now().UTC()
	return out, nil
}

func (g *Gateway) Discover(ctx context.Context, alias, role string, required []string) (string, error) {
	if !segment.MatchString(alias) || !slices.Contains([]string{"pm", "rd", "qa", "reviewer"}, role) {
		return "", agent.ErrInvalid
	}
	snapshot, err := g.Catalog(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range snapshot.Targets {
		if t.Alias == alias && t.Status == "available" && len(t.BusinessContractSchema) > 0 && t.BusinessContractSchema[0] == '{' &&
			g.cfg.Approve != nil && g.cfg.Approve(ctx, t, role, slices.Clone(required)) {
			return g.agent(alias).CardURL, nil
		}
	}
	return "", agent.ErrDenied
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

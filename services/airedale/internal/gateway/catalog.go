package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kywk/rudy"
	"github.com/kywk/rudy/agent"
	"github.com/kywk/rudy/corgi"
	"github.com/kywk/rudy/model"
)

func (c Connection) source(alias string) rudy.Source {
	s := rudy.Source{ID: c.GrantID, Version: fmt.Sprint(c.Version), Endpoint: c.Endpoint,
		CredentialRef: "grant", Runtime: rudy.Runtime{Credentials: rudy.MemoryResolver{"grant": c.Secret}},
		Network: rudy.NetworkPolicy{MaxResponseBytes: 2 << 20}, MaxReadRetries: new(int)}
	if strings.HasPrefix(c.Endpoint, "http://") {
		s.Network.PrivateHTTPEndpoints = []string{c.Endpoint}
	}
	if c.AuthType == "api_key" {
		s.APIKeyHeader = "X-API-Key"
	}
	switch c.Kind {
	case "managed":
		s.Kind, s.Protocol, s.Model = rudy.SourceModel, rudy.Protocol(c.Protocol), alias
	case "external":
		s.Kind, s.Protocol = rudy.SourceAgent, rudy.A2AHTTPJSON
		s.CardTrust.Digest = c.CardDigest
		if strings.HasPrefix(c.Endpoint, "http://") {
			u, _ := url.Parse(c.Endpoint)
			s.Network.PrivateHTTPEndpoints = append(s.Network.PrivateHTTPEndpoints, "http://"+u.Host+"/.well-known/agent-card.json")
		}
	case "corgi":
		s.Kind = rudy.SourceCorgi
		if c.PrivateIP != "" {
			s.Network.Allowlist = []string{c.PrivateIP}
			s.Network.PinnedAddress = c.PrivateIP
		}
		s.Endpoint = strings.TrimSuffix(c.Endpoint, "/")
		// Stable across activation retries, key rotation and disabled bindings.
		key := fmt.Sprintf("%x", sha256.Sum256([]byte(c.OrganizationID+"\x00"+c.WorkspaceID+"\x00"+c.ParentRef)))
		s.Corgi = &rudy.CorgiConfig{ParentProjectID: c.ParentRef, ExternalProjectID: "airedale-" + key, Alias: alias}
	}
	return s
}

func (Client) Bind(ctx context.Context, c Connection) (Catalog, error) { return catalog(ctx, c, true) }
func (Client) Discover(ctx context.Context, c Connection) (Catalog, error) {
	return catalog(ctx, c, false)
}

func target(alias, name string) Target {
	// Engineering tools belong to the authorized workflow and isolated runner.
	// Catalog capabilities never grant a model direct access to those tools.
	return Target{Alias: alias, Name: name, State: "available", Mode: "execution",
		Roles: []string{"pm", "rd", "reviewer", "qa"}, Capabilities: []string{"text", "structured", "read", "modify", "test"}}
}

func catalog(ctx context.Context, c Connection, bind bool) (Catalog, error) {
	if !c.valid() {
		return Catalog{}, ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out := Catalog{Targets: []Target{}}
	src := c.source("discover")
	switch c.Kind {
	case "managed":
		m, e := model.New(src)
		if e != nil {
			return Catalog{}, ErrDenied
		}
		models, e := m.Discover(ctx)
		if e != nil {
			return Catalog{}, ErrDenied
		}
		for _, v := range models {
			if strings.TrimSpace(v.ID) == "" || clean(v.ID, c.Secret) != v.ID {
				return Catalog{}, ErrDenied
			}
			out.Targets = append(out.Targets, target(v.ID, v.ID))
		}
	case "external":
		if c.Protocol != "a2a_1.0" {
			return out, nil
		}
		a, e := agent.New(src)
		if e != nil {
			return Catalog{}, ErrDenied
		}
		card, e := a.Discover(ctx)
		if e != nil || !consultation(c, card) {
			return Catalog{}, ErrDenied
		}
		t := target("agent", clean(card.Name, c.Secret))
		t.CardDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(card.Raw))
		t.Mode, t.Capabilities, t.Roles = "consultation", []string{"text"}, []string{"pm"}
		out.Targets = append(out.Targets, t)
	case "corgi":
		return directory(ctx, c, src, bind)
	}
	out.CanInvoke = len(out.Targets) > 0
	return out, nil
}

func directory(ctx context.Context, c Connection, s rudy.Source, bind bool) (Catalog, error) {
	api, e := corgi.New(s)
	if e != nil {
		return Catalog{}, ErrDenied
	}
	if bind && c.SubprojectRef == "" {
		key := s.Corgi.ExternalProjectID
		sub, e := api.EnsureSubproject(ctx, corgi.SubprojectRequest{Name: key, IdempotencyKey: key})
		if e != nil {
			return Catalog{}, ErrUnknown
		}
		c.SubprojectRef = sub.ID
	}
	dir, e := api.Discover(ctx)
	if e != nil || !segment.MatchString(dir.ProjectID) || dir.ProjectID != c.SubprojectRef {
		return Catalog{}, ErrDenied
	}
	out := Catalog{ParentRef: c.ParentRef, SubprojectRef: dir.ProjectID, Targets: []Target{}}
	for _, v := range dir.Agents {
		if !segment.MatchString(v.Alias) || clean(v.Alias, c.Secret) != v.Alias {
			return Catalog{}, ErrDenied
		}
		t := target(v.Alias, v.Alias)
		if v.Status != "available" {
			t.Mode, t.State = "disabled", "unavailable"
		} else {
			_, card, e := resolveAgent(ctx, c, v.Alias)
			if e != nil {
				return Catalog{}, ErrDenied
			}
			t.Name = clean(card.Name, c.Secret)
			t.CardDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(card.Raw))
			out.CanInvoke = true
		}
		out.Targets = append(out.Targets, t)
	}
	return out, nil
}

func resolveAgent(ctx context.Context, c Connection, alias string) (*corgi.Client, corgi.Card, error) {
	api, e := corgi.New(c.source(alias))
	if e != nil {
		return nil, corgi.Card{}, ErrDenied
	}
	v, e := api.Resolve(ctx)
	if e != nil || v.Target.ProjectID != c.SubprojectRef || !v.Card.Receipt || !v.Card.Recovery || !trustedCard(c, v.Card.Raw) ||
		c.CardDigest != "" && c.CardDigest != fmt.Sprintf("sha256:%x", sha256.Sum256(v.Card.Raw)) {
		return nil, corgi.Card{}, ErrDenied
	}
	// Freeze the formal project for Send, even if the directory changes.
	s := c.source(alias)
	s.Corgi = &rudy.CorgiConfig{ProjectID: c.SubprojectRef, Alias: alias}
	fixed, e := corgi.New(s)
	return fixed, v.Card, e
}

// Rudy verifies the endpoint and protocol. Also check the selected text
// mode and reject advertised authentication requirements we cannot meet.
func consultation(c Connection, card agent.Card) bool {
	var doc struct {
		DefaultOutputModes   []string
		SecurityRequirements []struct{ Schemes map[string]json.RawMessage }
		SecuritySchemes      map[string]struct {
			HTTPAuthSecurityScheme *struct{ Scheme string }
			APIKeySecurityScheme   *struct{ Name, In string }
		}
	}
	if card.Tenant != "" || !uniqueJSON(card.Raw) || json.Unmarshal(card.Raw, &doc) != nil ||
		!slices.Contains(card.InputModes, "text/plain") || !slices.Contains(doc.DefaultOutputModes, "text/plain") {
		return false
	}
	if len(doc.SecurityRequirements) == 0 {
		return len(doc.SecuritySchemes) == 0
	}
	for _, req := range doc.SecurityRequirements {
		if len(req.Schemes) != 1 {
			continue
		}
		for name := range req.Schemes {
			s := doc.SecuritySchemes[name]
			h, k := s.HTTPAuthSecurityScheme, s.APIKeySecurityScheme
			if c.AuthType == "bearer" && h != nil && k == nil && strings.EqualFold(h.Scheme, "bearer") {
				return true
			}
			if c.AuthType == "api_key" && k != nil && h == nil && k.In == "header" && strings.EqualFold(k.Name, "X-API-Key") {
				return true
			}
		}
	}
	return false
}

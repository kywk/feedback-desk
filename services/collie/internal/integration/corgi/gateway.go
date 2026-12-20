// Package corgi implements the Collie side of the Corgi A2A integration.
package corgi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"collie/internal/agent"
)

const responseLimit = 4 << 20
const extension = "receipt/v1"

var segment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,199}$`)
var ErrUnknown = errors.New("corgi: reconcile before proceeding")

// MessageQuery identifies the original send within one configured provider.
// MessageID is also the dispatch operation key.
type MessageQuery struct {
	Organization, Workspace, Provider string
	Version                           int64
	Project, Alias, MessageID         string
}

// Config is resolved by the server for one authorized workspace and provider.
// Key must resolve the credential at Version, never the latest by default.
type Config struct {
	Origin, Parent, Organization, Workspace, Provider, Dir string
	Version                                                int64
	PublicKey                                              ed25519.PublicKey
	Key                                                    func(context.Context) (string, error)
	// LookupMessage is an optional trusted, read-only resolver. Return the
	// original signed task response, never an inferred handle or a new send.
	LookupMessage func(context.Context, MessageQuery) ([]byte, error)
}
type Gateway struct {
	recovery          bool
	cfg               Config
	external, project string
}

func digest(b []byte) string    { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func id(parts ...string) string { b, _ := json.Marshal(parts); return digest(b) }

// publish installs a fully written record once, even across competing workers.
func (g *Gateway) publish(name string, b []byte, replay bool) error {
	f, err := os.CreateTemp(g.cfg.Dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	path := filepath.Join(g.cfg.Dir, name)
	if err = os.Link(f.Name(), path); os.IsExist(err) {
		if replay {
			if old, e := os.ReadFile(path); e == nil && bytes.Equal(old, b) {
				return nil
			}
		}
		return agent.ErrConflict
	}
	if err != nil {
		return err
	}
	dir, err := os.Open(g.cfg.Dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func (g *Gateway) call(ctx context.Context, path, key string, body any, a2a bool) ([]byte, error) {
	method := "GET"
	var data []byte
	if body != nil {
		method = "POST"
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			return nil, agent.ErrInvalid
		}
	}
	token, err := g.cfg.Key(ctx)
	if err != nil || strings.TrimSpace(token) == "" {
		return nil, agent.ErrDenied
	}
	req, err := http.NewRequestWithContext(ctx, method, g.cfg.Origin+path, bytes.NewReader(data))
	if err != nil {
		return nil, agent.ErrInvalid
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if a2a {
		req.Header.Set("A2A-Version", "1.0")
		req.Header.Set("A2A-Extensions", extension)
		req.Header.Set("Content-Type", "application/a2a+json")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// No ambient proxy, redirects or automatic replay of a POST on a reused connection.
	client := http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrUnknown
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return nil, agent.ErrDenied
	case 200, 201, 202:
	default:
		return nil, ErrUnknown
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, responseLimit+1))
	if err != nil || len(raw) > responseLimit {
		return nil, ErrUnknown
	}
	return raw, nil
}

func configured(c Config) (*Gateway, error) {
	u, err := url.Parse(c.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || c.Origin != u.Scheme+"://"+u.Host ||
		!(u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1") ||
		!segment.MatchString(c.Parent) || !segment.MatchString(c.Organization) || !segment.MatchString(c.Workspace) || !segment.MatchString(c.Provider) || c.Version < 1 || c.Key == nil || len(c.PublicKey) != ed25519.PublicKeySize || !filepath.IsAbs(c.Dir) {
		return nil, agent.ErrDenied
	}
	c.PublicKey = slices.Clone(c.PublicKey)
	return &Gateway{cfg: c, external: id("collie", c.Organization, c.Workspace)}, nil
}

func (g *Gateway) projectKey() string {
	return id("project", g.cfg.Origin, g.cfg.Parent, g.external)
}

func (g *Gateway) binding() string {
	return "binding-" + id(g.projectKey(), g.cfg.Provider, fmt.Sprint(g.cfg.Version), digest(g.cfg.PublicKey))
}

// Restore reloads a previously confirmed binding without project creation or discovery.
// Only Lookup, Cancel and Authenticate are available to recovery workers.
func Restore(c Config) (*Gateway, error) {
	g, err := configured(c)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(c.Dir, g.binding()))
	if err != nil || !segment.Match(b) {
		return nil, agent.ErrDenied
	}
	g.project = string(b)
	g.recovery = true
	return g, nil
}

func Open(ctx context.Context, c Config) (*Gateway, error) {
	g, err := configured(c)
	if err != nil {
		return nil, err
	}
	key := g.projectKey()
	if err = g.publish("create-"+key, []byte(key), true); err != nil {
		return nil, err
	}
	raw, err := g.call(ctx, "/v1/projects/"+c.Parent+"/children", key, map[string]string{"externalId": g.external, "operationKey": key}, false)
	if err != nil {
		return nil, err
	}
	var p struct {
		ID, ParentID, ExternalID string
		Permissions              []string
	}
	if json.Unmarshal(raw, &p) != nil || !segment.MatchString(p.ID) || p.ID == c.Parent || p.ParentID != c.Parent || p.ExternalID != g.external {
		return nil, agent.ErrDenied
	}
	for _, v := range []string{"discover", "send", "read", "cancel"} {
		if !slices.Contains(p.Permissions, v) {
			return nil, agent.ErrDenied
		}
	}
	if err = g.publish("project-"+key, []byte(p.ID), true); err != nil {
		return nil, err
	}
	if err = g.publish(g.binding(), []byte(p.ID), true); err != nil {
		return nil, err
	}
	g.project = p.ID
	return g, nil
}
func (g *Gateway) ProjectID() string { return g.project }

type card struct {
	Name, Version, InputSchema, ResultSchema string
	SupportedInterfaces                      []struct{ URL, ProtocolBinding, ProtocolVersion string }
	Capabilities                             struct {
		Extensions []struct {
			URI      string
			Required bool
		}
	}
	Roles, CapabilitiesList []string
}

func (g *Gateway) Discover(ctx context.Context, alias, role string, required []string) (string, error) {
	if g.recovery {
		return "", agent.ErrDenied
	}
	if !segment.MatchString(alias) || !slices.Contains([]string{"pm", "rd", "qa", "reviewer"}, role) {
		return "", agent.ErrInvalid
	}
	raw, err := g.call(ctx, "/v1/projects/"+g.project+"/agents/"+alias, "", nil, false)
	if err != nil {
		return "", err
	}
	var d struct {
		ProjectID, Alias, A2AHTTPURL string
		Available                    bool
		AgentCard                    card
	}
	if json.Unmarshal(raw, &d) != nil || !d.Available || d.ProjectID != g.project || d.Alias != alias {
		return "", agent.ErrDenied
	}
	c := d.AgentCard
	path := strings.TrimPrefix(d.A2AHTTPURL, g.cfg.Origin)
	if !strings.HasPrefix(path, "/") || d.A2AHTTPURL != g.cfg.Origin+path {
		return "", agent.ErrDenied
	}
	for _, part := range strings.Split(path[1:], "/") {
		if !segment.MatchString(part) {
			return "", agent.ErrDenied
		}
	}
	if c.Name == "" || c.Version == "" || c.InputSchema != "contracts/agents/input.schema.json" || c.ResultSchema != "contracts/agents/result.schema.json" || !slices.Contains(c.Roles, role) {
		return "", agent.ErrDenied
	}
	for _, v := range required {
		if !slices.Contains(c.CapabilitiesList, v) {
			return "", agent.ErrDenied
		}
	}
	receipt := false
	for _, v := range c.Capabilities.Extensions {
		if v.URI == extension {
			receipt = true
		} else if v.Required {
			return "", agent.ErrDenied
		}
	}
	for _, v := range c.SupportedInterfaces {
		if receipt && v.URL == d.A2AHTTPURL && v.ProtocolVersion == "1.0" && v.ProtocolBinding == "HTTP+JSON" {
			return path, nil
		}
	}
	return "", agent.ErrDenied
}

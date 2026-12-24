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
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"collie/internal/agent"
	sdk "github.com/kywk/corgi/sdks/go"
	"github.com/kywk/rudy"
	rc "github.com/kywk/rudy/corgi"
)

const responseLimit = 4 << 20

var segment = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,199}$`)
var ErrUnknown = errors.New("corgi: reconcile before proceeding")

// Config is resolved by the server for one authorized workspace and provider.
// Key must resolve the credential at Version, never the latest by default.
type Config struct {
	Origin, Parent, Organization, Workspace, Provider, Dir string
	Version                                                int64
	PublicKey                                              ed25519.PublicKey
	Key                                                    func(context.Context) (string, error)
	// Project is an optional, previously recorded formal child ID.
	Project string
	// Approve checks the pinned publication, business schema, role and capabilities.
	Approve func(context.Context, Target, string, []string) bool
	// ResolveStop is required to adopt cancellation evidence.
	ResolveStop StopResolver
}
type Gateway struct {
	mu                sync.Mutex
	pages             map[string]page
	recovery          bool
	principal         string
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

func configured(c Config) (*Gateway, error) {
	c.Origin = strings.TrimSuffix(strings.TrimRight(c.Origin, "/"), "/v1")
	u, err := url.Parse(c.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || c.Origin != u.Scheme+"://"+u.Host+u.Path ||
		!(u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1") ||
		!segment.MatchString(c.Parent) || !segment.MatchString(c.Organization) || !segment.MatchString(c.Workspace) || !segment.MatchString(c.Provider) || c.Version < 1 || c.Key == nil || len(c.PublicKey) != ed25519.PublicKeySize || !filepath.IsAbs(c.Dir) {
		return nil, agent.ErrDenied
	}
	for _, part := range strings.Split(strings.TrimPrefix(u.Path, "/"), "/") {
		if u.Path != "" && !segment.MatchString(part) {
			return nil, agent.ErrDenied
		}
	}
	if c.Project != "" && !segment.MatchString(c.Project) {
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

// Restore permits reconciliation only. No network access inside Authenticate.
func Restore(c Config) (*Gateway, error) {
	g, err := configured(c)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(c.Dir, g.binding()))
	project, principal, ok := strings.Cut(string(b), " ")
	if err != nil || !ok || !segment.MatchString(project) || len(principal) != 64 || c.Project != "" && project != c.Project {
		return nil, agent.ErrDenied
	}
	g.project, g.principal, g.recovery = project, principal, true
	return g, nil
}

func (g *Gateway) ProjectID() string         { return g.project }
func (g *Gateway) ExternalProjectID() string { return g.external }

func (g *Gateway) child(p sdk.Object) (string, error) {
	child, _ := p["id"].(string)
	permissions, _ := p["permissions"].(map[string]any)
	if !segment.MatchString(child) || child == g.cfg.Parent || p["parentProjectId"] != g.cfg.Parent || p["externalProjectId"] != g.external || permissions["access"] != true {
		return "", agent.ErrDenied
	}
	switch p["status"] {
	case "AVAILABLE", "PARTIALLY_AVAILABLE", "PENDING_CONFIGURATION", "UNAVAILABLE":
		return child, nil
	}
	return "", agent.ErrDenied
}

// Resolve only the credential already bound to this activation.
type activationKey string

func (k activationKey) Resolve(context.Context, string) (string, error) { return string(k), nil }

func (g *Gateway) rudyClient(ctx context.Context, config rudy.CorgiConfig) (*rc.Client, error) {
	secret, err := g.cfg.Key(ctx)
	if err != nil || id(g.binding(), secret) != g.principal {
		return nil, agent.ErrDenied
	}
	u, _ := url.Parse(g.cfg.Origin) // validated by configured
	policy := rudy.NetworkPolicy{MaxResponseBytes: responseLimit}
	if u.Scheme == "http" {
		policy.PrivateHTTPEndpoints = []string{g.cfg.Origin} // only 127.0.0.1
	} else if addr, e := netip.ParseAddr(u.Hostname()); e == nil && addr.IsPrivate() {
		policy.Allowlist = []string{netip.PrefixFrom(addr, addr.BitLen()).String()}
	}
	client, err := rc.New(rudy.Source{
		ID: g.cfg.Provider, Version: fmt.Sprint(g.cfg.Version), Kind: rudy.SourceCorgi, Endpoint: g.cfg.Origin,
		Corgi:         &config,
		CredentialRef: g.binding(), Runtime: rudy.Runtime{Credentials: activationKey(secret), Transport: &http.Transport{MaxResponseHeaderBytes: 1 << 16}},
		Network: policy, MaxReadRetries: new(int), Timeouts: rudy.Timeouts{Discover: 15 * time.Second, Query: 15 * time.Second, Send: 15 * time.Second},
	})
	if err != nil {
		return nil, agent.ErrDenied
	}
	return client, nil
}

func (g *Gateway) locate(ctx context.Context, key string) (string, error) {
	// Provisioning precedes target selection. EnsureSubproject never dispatches.
	client, err := g.rudyClient(ctx, rudy.CorgiConfig{ParentProjectID: g.cfg.Parent, ExternalProjectID: g.external, Alias: "provision"})
	if err != nil {
		return "", err
	}
	sub, err := client.EnsureSubproject(ctx, rc.SubprojectRequest{Name: "Collie-" + g.external, IdempotencyKey: key})
	if errors.Is(err, rudy.UnknownOutcome) {
		return "", ErrUnknown
	}
	if errors.Is(err, rudy.PermissionDenied) || errors.Is(err, rudy.AuthenticationFailed) || errors.Is(err, rudy.EndpointDenied) {
		return "", agent.ErrDenied
	}
	if err != nil {
		return "", ErrUnknown
	}
	if !segment.MatchString(sub.ID) {
		return "", agent.ErrDenied
	}
	// Open checks GetSubproject, including access and status, before binding.
	return sub.ID, nil
}

// Open serializes activation across processes sharing the private journal.
// The remote idempotency key also survives a lost create response.
func Open(ctx context.Context, c Config) (*Gateway, error) {
	g, err := configured(c)
	if err != nil {
		return nil, err
	}
	key := g.projectKey()
	if err = g.publish("create-"+key, []byte(key), true); err != nil {
		return nil, err
	}
	lock, err := os.Open(filepath.Join(c.Dir, "create-"+key))
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return nil, err
	}
	if _, statErr := os.Stat(filepath.Join(c.Dir, g.binding())); statErr == nil {
		restored, e := Restore(c)
		if e != nil {
			return nil, e
		}
		g.principal = restored.principal
		c.Project = restored.project
	} else if !os.IsNotExist(statErr) {
		return nil, statErr
	}
	client, _, err := g.client(ctx)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(c.Dir, "project-"+key))
	switch {
	case err == nil:
		g.project = string(b)
		if !segment.MatchString(g.project) || c.Project != "" && c.Project != g.project {
			return nil, agent.ErrConflict
		}
	case !os.IsNotExist(err):
		return nil, err
	case c.Project != "":
		g.project = c.Project
	default:
		g.project, err = g.locate(ctx, key)
		if err != nil {
			return nil, err
		}
	}
	obj, err := client.GetSubproject(ctx, c.Parent, g.project)
	if err != nil {
		return nil, remoteError(err)
	}
	if child, e := g.child(obj); e != nil || child != g.project {
		return nil, agent.ErrDenied
	}
	if err = g.publish("project-"+key, []byte(g.project), true); err != nil {
		return nil, err
	}
	if err = g.publish(g.binding(), []byte(g.project+" "+g.principal), true); err != nil {
		return nil, err
	}
	return g, nil
}

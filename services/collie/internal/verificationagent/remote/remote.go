// Package remote binds a committed attempt to a deployment-approved A2A
// transport. It never selects another endpoint during recovery.
package remote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"collie-contracts/routing"
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/a2a"
	"collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
)

// Approval is supplied by the deployment, never by discovery or task input.
type Approval struct {
	Source, Scope, Card, Publication, SchemaSHA256 string
	Connection, Grant                              string
	ConnectionVersion, GrantVersion                int64
	Service, Address, AuthScheme, EvidenceDir      string
	ObserverKey                                    ed25519.PublicKey
}
type Config struct {
	Approval
	Org, Workspace, Provider, Endpoint, Alias, Parent, Dir, Key, Role string
	Version                                                           int64
	PublicKey                                                         ed25519.PublicKey
}

func private(dir string) bool {
	f, err := os.Lstat(dir)
	return filepath.IsAbs(dir) && err == nil && f.IsDir() && f.Mode().Perm() == 0700
}

func (c Config) Valid() bool {
	if c.Scope == "" || c.Card == "" || c.Connection == "" || c.ConnectionVersion < 1 || c.Grant == "" || c.GrantVersion < 1 || c.Version < 1 || len(c.PublicKey) != ed25519.PublicKeySize || !private(c.Dir) || strings.TrimSpace(c.Key) == "" || strings.ContainsAny(c.Key, "\r\n") || !strings.HasPrefix(c.Endpoint, "https://") {
		return false
	}
	switch c.Source {
	case "corgi":
		return c.Parent != "" && c.Publication != "" && len(c.SchemaSHA256) == 64
	case "external":
		if len(c.Card) != 64 || !private(c.EvidenceDir) || len(c.ObserverKey) != ed25519.PublicKeySize || bytes.Equal(c.ObserverKey, c.PublicKey) {
			return false
		}
		_, err := c.client()
		return err == nil
	}
	return false
}
func (a Approval) Matches(r agent.Route) bool {
	p := r.Pin
	return r.Protocol == "a2a_1.0" && r.Instance == "" && p.Version > 0 && r.Source == a.Source && p.Scope == a.Scope && p.Card == a.Card && p.Connection == a.Connection && p.ConnectionVersion == a.ConnectionVersion && p.Grant == a.Grant && p.GrantVersion == a.GrantVersion
}

func (c Config) matches(t agent.Task) bool {
	var in struct{ Role string }
	r := t.Route
	return c.Valid() && c.Matches(r) && r.Provider == c.Provider && r.ProviderVersion == c.Version && r.Target == c.Alias && json.Unmarshal(t.Input, &in) == nil && in.Role == c.Role
}
func (c Config) secret(context.Context) (string, error) { return c.Key, nil }
func (c Config) approve(_ context.Context, target corgi.Target, role string, required []string) bool {
	if c.Source != "corgi" || role != c.Role || target.Alias != c.Alias || target.Status != "available" || !target.Recovery ||
		target.Version == "" || target.Version != c.Publication || len(target.Capabilities) == 0 ||
		len(target.BusinessContractSchema) == 0 || target.BusinessContractSchema[0] != '{' || fmt.Sprintf("%x", sha256.Sum256(target.BusinessContractSchema)) != c.SchemaSHA256 {
		return false
	}
	// Match agentadmin.Site.target's full projection, including capabilities
	// beyond the subset requested for this dispatch.
	card, err := json.Marshal(target)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(card)) != c.Card {
		return false
	}
	for _, cap := range required {
		if !slices.Contains(target.Capabilities, cap) {
			return false
		}
	}
	return true
}
func (c Config) gateway() corgi.Config {
	return corgi.Config{Origin: c.Endpoint, Organization: c.Org, Workspace: c.Workspace, Provider: c.Provider, Parent: c.Parent, Project: c.Scope, Dir: c.Dir, Version: c.Version, PublicKey: c.PublicKey, Key: c.secret, Approve: c.approve, ResolveStop: c.resolveStop}
}
func (c Config) client() (*a2a.Client, error) {
	ip, err := netip.ParseAddr(c.Address)
	if err != nil {
		return nil, agent.ErrDenied
	}
	return a2a.New(a2a.Config{Source: c.Source, Protocol: "a2a_1.0", Kind: "a2a", Organization: c.Org, Workspace: c.Workspace, Provider: c.Provider, Version: c.Version, Endpoint: c.Endpoint, Service: c.Service, Alias: c.Alias, AuthScheme: c.AuthScheme, Address: ip, Secret: c.secret, Mode: "execution", CardDigest: c.Card, Dir: c.Dir, PublicKey: c.PublicKey, VerifyEvidence: c.verify})
}

type Check = func(context.Context, agent.Task, string) error

func (c Config) Bind(ctx context.Context, t agent.Task, send bool, check Check) (agent.Executor, error) {
	if !c.matches(t) || check == nil || send && t.State != "dispatched" {
		return nil, agent.ErrDenied
	}
	authorize := check
	check = func(ctx context.Context, current agent.Task, op string) error {
		if (op == "send") != send {
			return agent.ErrDenied
		}
		return authorize(ctx, current, op)
	}
	route, _ := routing.Resolve(t.Route.Source, t.Route.Protocol)
	switch route.Executor {
	case routing.ExternalA2A:
		client, err := c.client()
		if err != nil {
			return nil, err
		}
		return client.Bind(t, check)
	case routing.Corgi:
		var g *corgi.Gateway
		var err error
		if send {
			if err = check(ctx, t, "send"); err != nil {
				return nil, err
			}
			g, err = corgi.Open(ctx, c.gateway())
		} else {
			g, err = corgi.Restore(c.gateway())
		}
		if err != nil {
			return nil, err
		}
		x, err := g.Bind(t, check)
		if err != nil {
			return nil, err
		}
		return corgiWorker{x, t}, nil
	}
	return nil, agent.ErrDenied
}

func (c Config) Authenticate(ctx context.Context, tx pgx.Tx, t agent.Task, ref string) (authority.Receipt, error) {
	var zero authority.Receipt
	if !c.matches(t) {
		return zero, agent.ErrDenied
	}
	if c.Source == "corgi" {
		g, err := corgi.Restore(c.gateway())
		if err != nil {
			return zero, err
		}
		return g.Authenticate(ctx, tx, t, ref)
	}
	client, err := c.client()
	if err != nil {
		return zero, err
	}
	r, err := client.Authenticate(ctx, tx, t, ref)
	if err == nil && (r.Status == "cancelled" || r.Status == "failed") {
		r.Reconciled = true
	}
	return r, err
}

// The independent observer attests to the exact local evidence set. The
// provider's receipt key alone cannot certify cleanup or tool reconciliation.
type Observation struct {
	Digest                                                                 string
	ObservedAt, ExpiresAt                                                  time.Time
	UsageVerified, ResultVerified, OperationsReconciled, Stopped, Released bool
}

func (c Config) evidenceDigest(t agent.Task, r authority.Receipt, tools []string) string {
	raw, err := json.Marshal([]any{"collie/a2a/evidence/v1", c.Org, c.Workspace, t.Task, t.Attempt, t.Authorization, t.Currency, t.Route, r, fmt.Sprintf("%x", sha256.Sum256(r.Result)), tools})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}
func (c Config) verify(_ context.Context, _ pgx.Tx, t agent.Task, r authority.Receipt, tools []string) error {
	key := c.evidenceDigest(t, r, tools)
	path := filepath.Join(c.EvidenceDir, key+".signed")
	f, err := os.Lstat(path)
	if key == "" || err != nil || !f.Mode().IsRegular() || f.Mode().Perm()&0077 != 0 || f.Size() > 8192 || len(c.ObserverKey) != ed25519.PublicKeySize {
		return agent.ErrDenied
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) <= ed25519.SignatureSize || !ed25519.Verify(c.ObserverKey, data[64:], data[:64]) {
		return agent.ErrDenied
	}
	var o Observation
	now := time.Now()
	if json.Unmarshal(data[64:], &o) != nil || o.Digest != key || o.ObservedAt.After(now) || !now.Before(o.ExpiresAt) || o.ExpiresAt.Sub(o.ObservedAt) > time.Minute || !o.UsageVerified || !o.OperationsReconciled {
		return agent.ErrDenied
	}
	canonical, _ := json.Marshal(o)
	if !bytes.Equal(canonical, data[64:]) || r.Status == "completed" && !o.ResultVerified {
		return agent.ErrDenied
	}
	if (r.Status == "failed" || r.Status == "cancelled") && (!o.Stopped || !o.Released || r.Stop == "" || r.Release == "" || r.Stop == r.Release) {
		return agent.ErrDenied
	}
	return nil
}

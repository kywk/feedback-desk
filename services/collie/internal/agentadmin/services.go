package agentadmin

import (
	"context"
	"encoding/json"
	"io"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"collie-contracts/routing"
	"collie/internal/agent"
	"collie/internal/agent/authority"
	"collie/internal/integration/a2a"
	"collie/internal/integration/corgi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A site is a deployment approval, never populated from an HTTP request.
type Site struct {
	Project                                                             string
	Organization, Workspace, Provider, Grant, Connection, Resource      string
	GrantVersion, ConnectionVersion                                     int64
	Endpoint, SecretRef, AuthScheme, KeyFile, Dir, Service, Alias, Mode string
	Address                                                             netip.Addr
	PublicKey                                                           []byte
	Publications                                                        []Publication
	ScheduleUser                                                        string
	Interval                                                            string
	Trial                                                               *Limits
	key                                                                 string
	interval                                                            time.Duration
}
type Publication struct {
	Alias, Version, SchemaDigest string
	Roles, Capabilities          []string
}
type Limits struct {
	Currency                string
	Tokens, Cost            int64
	InputPrice, OutputPrice *int64
}
type cachedCatalog struct {
	scope   DiscoveryRequest
	gateway *corgi.Gateway
}
type Integration struct {
	catalogs sync.Map // provider ID -> cachedCatalog
	pool     *pgxpool.Pool
	sites    map[string]Site
}

func hashParts(parts ...string) string { b, _ := json.Marshal(parts); return digest(string(b)) }

// These two keys must match the pinned Corgi adapter before Open can create.
func projectKeys(org, ws, endpoint, parent string) (string, string) {
	external := hashParts("collie", org, ws)
	return external, hashParts("project", strings.TrimSuffix(strings.TrimRight(endpoint, "/"), "/v1"), parent, external)
}

func private(path string, dir bool) bool {
	info, err := os.Lstat(path)
	return filepath.IsAbs(path) && err == nil && info.Mode().Perm()&0077 == 0 && (dir && info.IsDir() || !dir && info.Mode().IsRegular())
}

func Load(pool *pgxpool.Pool, path string) (*Integration, error) {
	if !private(path, false) {
		return nil, agent.ErrDenied
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var sites []Site
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&sites) != nil || dec.Decode(new(any)) != io.EOF || len(sites) == 0 {
		return nil, agent.ErrInvalid
	}
	h := &Integration{pool: pool, sites: map[string]Site{}}
	for _, v := range sites {
		for _, x := range []string{v.Organization, v.Workspace, v.Provider, v.Grant, v.Connection, v.SecretRef} {
			if !valid(x) {
				return nil, agent.ErrInvalid
			}
		}
		u, err := url.Parse(v.Endpoint)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.ContainsAny(v.Endpoint, "?#\\") || !v.Address.IsGlobalUnicast() || v.Address.Is4In6() || v.Address.Zone() != "" || !private(v.KeyFile, false) || !private(v.Dir, true) || v.ConnectionVersion < 1 || v.GrantVersion < 1 || !nonempty(v.Resource) || h.sites[v.Provider].Provider != "" {
			return nil, agent.ErrInvalid
		}
		key, err := os.ReadFile(v.KeyFile)
		if err != nil || len(key) > 16384 {
			return nil, agent.ErrDenied
		}
		v.key = strings.TrimSpace(string(key))
		if v.key == "" || strings.ContainsAny(v.key, "\r\n") {
			return nil, agent.ErrDenied
		}
		if v.Interval != "" {
			v.interval, err = time.ParseDuration(v.Interval)
			if err != nil || v.interval < time.Minute || !valid(v.ScheduleUser) {
				return nil, agent.ErrInvalid
			}
		}
		if l := v.Trial; l != nil && (l.Tokens <= 0 || l.Cost < 0 || !money.MatchString(l.Currency)) {
			return nil, agent.ErrInvalid
		}
		h.sites[v.Provider] = v
	}
	return h, nil
}

func (h *Integration) site(q DiscoveryRequest) (Site, error) {
	v, ok := h.sites[q.Provider]
	if !ok || q.Organization != v.Organization || q.Workspace != v.Workspace || q.Connection != v.Connection || q.Grant != v.Grant || q.Resource != v.Resource || q.GrantVersion != v.GrantVersion || q.ConnectionVersion != v.ConnectionVersion || q.Destination != hashParts(v.Endpoint, v.SecretRef, v.AuthScheme) || !slices.ContainsFunc(strings.Split(os.Getenv("COLLIE_CONNECTION_ENDPOINTS"), ","), func(s string) bool { return strings.TrimSpace(s) == v.Endpoint }) {
		return Site{}, agent.ErrDenied
	}
	// The SDK and managed runtime own their transports. Require literal IPs
	// there. The A2A adapter itself pins the socket while preserving TLS SNI.
	u, err := url.Parse(v.Endpoint)
	if err != nil || q.Executor != routing.ExternalA2A && u.Hostname() != v.Address.String() {
		return Site{}, agent.ErrDenied
	}
	return v, nil
}

func (v Site) secret(context.Context) (string, error) { return v.key, nil }

func (v Site) external(q DiscoveryRequest, card string) (*a2a.Client, error) {
	if v.Alias != q.Resource {
		return nil, agent.ErrDenied
	}
	return a2a.New(a2a.Config{
		Source: "external", Kind: "a2a", Protocol: "a2a_1.0",
		Organization: q.Organization, Workspace: q.Workspace, Provider: q.Provider, Version: q.ProviderVersion,
		Endpoint: v.Endpoint, Service: v.Service, Alias: v.Alias, AuthScheme: v.AuthScheme,
		Address: v.Address, Secret: v.secret, Mode: v.Mode, CardDigest: card,
		Dir: v.Dir, PublicKey: v.PublicKey, VerifyEvidence: trialEvidence,
	})
}

// Only tool-free, signed synthetic responses are admissible here. No remote
// stop, release or reference can authorize any local action.
func trialEvidence(_ context.Context, _ pgx.Tx, t agent.Task, r authority.Receipt, tools []string) error {
	if t.Route.Pin.Reason != "confirmed_sample" || len(tools) != 0 || r.Stop != "" || r.Release != "" || r.Tokens > t.MaxTokens || r.Cost > t.MaxCost || len(t.Assignment().Tools) > 0 {
		return agent.ErrDenied
	}
	return nil
}

func (h *Integration) knownChild(q DiscoveryRequest) bool {
	v, err := h.site(q)
	return err == nil && v.Project != ""
}

func (v Site) project(ctx context.Context, q DiscoveryRequest, card string) (*corgi.Gateway, error) {
	if v.Project != "" {
		if q.Subproject != "" && q.Subproject != v.Project {
			return nil, agent.ErrDenied
		}
		q.Subproject = v.Project
	}
	ext, key := projectKeys(q.Organization, q.Workspace, v.Endpoint, q.Parent)
	if q.Parent != v.Resource || ext != q.ExternalID || key != q.CreationKey || q.Subproject == "" && (!q.CanCreate || card != "") {
		return nil, agent.ErrDenied
	}
	return corgi.Open(ctx, corgi.Config{Origin: v.Endpoint, Organization: q.Organization, Workspace: q.Workspace, Provider: q.Provider, Version: q.ProviderVersion, Dir: v.Dir, PublicKey: v.PublicKey, Parent: q.Parent, Project: q.Subproject, Key: v.secret, Approve: func(_ context.Context, t corgi.Target, role string, caps []string) bool {
		target := v.target(t)
		return target.Mode == "execution" && target.Card == card && slices.Contains(target.Roles, role) && subset(caps, target.Capabilities)
	}})
}

func (v Site) target(t corgi.Target) Target {
	b, _ := json.Marshal(t)
	x := Target{Alias: t.Alias, Name: first(t.Name, t.Alias), Description: t.Description, State: "unavailable", Mode: "disabled", Card: digest(string(b)), Roles: []string{}, Capabilities: []string{}}
	for _, p := range v.Publications {
		if t.Status == "available" && t.Recovery && t.Version != "" && p.Alias == t.Alias && p.Version == t.Version && len(t.BusinessContractSchema) > 0 && t.BusinessContractSchema[0] == '{' && p.SchemaDigest == digest(string(t.BusinessContractSchema)) && len(p.Roles) > 0 && len(p.Capabilities) > 0 && subset(p.Capabilities, t.Capabilities) {
			x.Roles, x.Capabilities, x.Mode, x.State = p.Roles, p.Capabilities, "execution", "available"
			break
		}
	}
	return x
}

// Open always revalidates the formal child. Preserve the page cache only
// across successful validations of the very same project and identity.
func (h *Integration) catalogGateway(ctx context.Context, v Site, q DiscoveryRequest) (*corgi.Gateway, error) {
	g, err := v.project(ctx, q, "")
	if err != nil {
		return nil, err
	}
	if g.ExternalProjectID() != q.ExternalID {
		return nil, agent.ErrDenied
	}
	q.ETag = ""
	if entry, ok := h.catalogs.Load(q.Provider); ok {
		old := entry.(cachedCatalog)
		if old.scope == q && old.gateway.ProjectID() == g.ProjectID() {
			return old.gateway, nil
		}
	}
	h.catalogs.Store(q.Provider, cachedCatalog{q, g})
	return g, nil
}

func (h *Integration) Discover(ctx context.Context, q DiscoveryRequest) (Snapshot, error) {
	var snap Snapshot
	v, err := h.site(q)
	if err != nil {
		return snap, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	switch q.Executor {
	case routing.ExternalA2A:
		c, err := v.external(q, "")
		if err != nil {
			return snap, err
		}
		t, err := c.Discover(ctx)
		if err != nil {
			return snap, err
		}
		if t.Mode == "consultation" {
			t.Roles = []string{"pm"}
		}
		snap.Targets = []Target{{Alias: t.Alias, Name: t.Name, Description: t.Description, Mode: t.Mode, State: t.State, Card: t.CardDigest, Roles: t.Roles, Capabilities: t.Capabilities}}
	case routing.Corgi:
		g, err := h.catalogGateway(ctx, v, q)
		if err != nil {
			return snap, err
		}
		x, err := g.Catalog(ctx)
		if err != nil {
			return snap, err
		}
		snap.Subproject = g.ProjectID()
		snap.Targets = []Target{}
		for _, t := range x.Targets {
			snap.Targets = append(snap.Targets, v.target(t))
		}
	default:
		return snap, agent.ErrDenied
	}
	b, err := json.Marshal(snap.Targets)
	snap.ETag = digest(string(b))
	return snap, err
}

func (h *Integration) Schedule(ctx context.Context, failed func()) {
	for _, site := range h.sites {
		if site.Trial != nil && len(site.PublicKey) == 32 && len(site.Publications) > 0 && valid(site.ScheduleUser) {
			go h.watchTrials(ctx, site, failed)
		}
		if site.interval == 0 {
			continue
		}
		go func() {
			ticker := time.NewTicker(site.interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					job, cancel := context.WithTimeout(ctx, 25*time.Second)
					err := scheduledSync(job, h.pool, h, site)
					cancel()
					if err != nil {
						failed()
					}
				}
			}
		}()
	}
}

func scheduledSync(ctx context.Context, pool *pgxpool.Pool, d Discovery, v Site) error {
	s := request{Context: ctx, pool: pool, org: v.Organization, ws: v.Workspace, target: v.Provider, action: "scheduled_sync", scheduled: true, Services: Services{Discovery: d}}
	s.actor.UserID = v.ScheduleUser
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	s.Tx = tx
	defer func() { _ = s.Tx.Rollback(context.Background()) }()
	if err = s.scope(); err != nil {
		return err
	}
	if err = s.admin(); err != nil {
		return err
	}
	p, err := s.provider(v.Provider)
	if err != nil {
		return err
	}
	if !p.Enabled {
		return nil
	}
	if p.Executor != routing.ExternalA2A && p.Executor != routing.Corgi {
		return agent.ErrDenied
	}
	p, err = s.refresh(p)
	if err != nil {
		return err
	}
	if err = s.audit(v.ScheduleUser, v.Provider); err != nil {
		return err
	}
	if err = s.Tx.Commit(ctx); err != nil {
		return err
	}
	if p.Sync == "failed" {
		return agent.ErrDenied
	}
	return nil
}

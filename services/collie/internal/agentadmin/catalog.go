package agentadmin

import (
	"collie-contracts/routing"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"net/http"
	"slices"
	"time"
)

// Discover returns a complete, verified snapshot after all pages. A repeated
// creation key must be reconciled by external ID before any create.
type Discovery interface {
	Discover(context.Context, DiscoveryRequest) (Snapshot, error)
}
type DiscoveryRequest struct {
	Organization, Workspace, Provider, Connection, Gateway, Grant, Resource, Parent, Subproject, ExternalID, CreationKey, ETag string
	ProviderVersion, ConnectionVersion, GrantVersion                                                                           int64
	Executor                                                                                                                   routing.Executor
	Destination                                                                                                                string
	CanCreate                                                                                                                  bool
}
type Snapshot struct {
	Subproject, ETag string
	Unchanged        bool
	Targets          []Target
}
type Target struct {
	Alias        string   `json:"alias"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Capabilities []string `json:"capabilities"`
	Roles        []string `json:"roles"`
	State        string   `json:"state"`
	Mode         string   `json:"mode"`
	Card         string   `json:"cardDigest,omitempty"`
}
type provider struct {
	DiscoveryRequest
	Kind, Protocol, Binding, Sync, Scope    string
	Enabled, Discover, Invoke, Read, Cancel bool
	Last                                    *time.Time
	Targets                                 []Target
}

func (s *request) provider(key string) (provider, error) {
	p := provider{DiscoveryRequest: DiscoveryRequest{Organization: s.org, Workspace: s.ws, Provider: key}}
	var kind, endpoint, secret, scheme string
	err := s.row(`select p.kind,coalesce(p.endpoint_mode,''),p.enabled,p.row_version,g.id::text,g.row_version,g.resource_ref,
 c.id::text,c.kind,c.instance_key,c.row_version,coalesce(p.parent_ref,''),coalesce(p.subproject_ref,''),
 c.endpoint,coalesce(c.secret_id::text,''),coalesce(c.auth_scheme,''),
 'invoke'=any(g.actions),'discover'=any(g.actions),'create_subproject'=any(g.actions),
 'read'=any(g.actions),'cancel'=any(g.actions)
 from ai_providers p join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 where p.id=$1 and g.revoked_at is null and c.enabled
 and (c.private_workspace_id is null or c.private_workspace_id=p.workspace_id)
 and (c.kind in ('mcp','bridge') or c.secret_id is not null) for update of p for share of g,c`, key).Scan(&p.Kind, &p.Protocol, &p.Enabled, &p.ProviderVersion, &p.Grant, &p.GrantVersion, &p.Resource, &p.Connection, &kind, &p.Gateway, &p.ConnectionVersion, &p.Parent, &p.Subproject, &endpoint, &secret, &scheme, &p.Invoke, &p.Discover, &p.CanCreate, &p.Read, &p.Cancel)
	if err != nil {
		return p, err
	}
	route, ok := routing.Resolve(p.Kind, p.Protocol)
	if !ok || kind != route.ConnectionKind {
		return p, problem(422)
	}
	p.Destination = hashParts(endpoint, secret, scheme)
	p.Executor = route.Executor
	p.Scope = p.Resource
	p.Binding = "disabled"
	if p.Enabled {
		p.Binding = "active"
	}
	if p.Executor == routing.Corgi {
		p.Scope = first(p.Subproject, p.Parent)
		if p.Parent != "" && p.Enabled {
			err = s.row(`select state,external_id,creation_key from ai_bindings where provider_id=$1 and gateway_ref=$2 and parent_ref=$3 for share`, key, p.Gateway, p.Parent).Scan(&p.Binding, &p.ExternalID, &p.CreationKey)
			if err != nil {
				return p, err
			}
		}
	}
	err = s.row(`select coalesce(a.state,'never'),a.last_success_at,coalesce(a.targets,'[]'),coalesce(a.etag,'') from (select 1) x left join ai_catalogs a on
 a.provider_id=$1 and a.provider_version=$2 and a.grant_version=$3 and a.connection_version=$4 and a.scope_ref=$5`, key, p.ProviderVersion, p.GrantVersion, p.ConnectionVersion, p.Scope).Scan(&p.Sync, &p.Last, &p.Targets, &p.ETag)
	return p, err
}

func (p provider) target(alias, role string, caps []string) (string, object, string, error) {
	if p.Invoke && p.Enabled && p.Binding == "active" && (p.Executor != routing.Corgi || p.Parent == p.Resource && p.Subproject != "") {
		if p.Executor == routing.Claim || p.Executor == routing.Managed {
			if alias == "" {
				return p.Resource, object{}, "execution", nil
			}
		} else if p.Discover && p.Sync == "ready" {
			for _, t := range p.Targets {
				if t.Alias == alias && t.State == "available" && t.Mode != "disabled" && slices.Contains(t.Roles, role) && subset(caps, t.Capabilities) {
					return alias, object{"scope_ref": p.Scope, "card_digest": t.Card}, t.Mode, nil
				}
			}
		}
	}
	return "", nil, "", problem(422)
}
func subset(a, b []string) bool {
	for _, v := range a {
		if !slices.Contains(b, v) {
			return false
		}
	}
	return true
}

func (p provider) binding() object {
	b := object{"state": p.Binding, "version": p.ProviderVersion}
	if p.Parent != "" {
		b["parentRef"] = p.Parent
	}
	if p.Subproject != "" {
		b["subprojectRef"] = p.Subproject
	}
	return b
}
func (p provider) syncView() object { return object{"state": p.Sync, "lastSuccessAt": p.Last} }
func (s *request) view(r *http.Request) error {
	p, err := s.provider(s.target)
	if err != nil {
		return err
	}
	s.etag = tag(p.ProviderVersion)
	if s.action == "providerView" {
		s.result = object{"providerId": s.target, "version": p.ProviderVersion, "registration": object{"grantId": p.Grant, "kind": p.Kind, "protocol": p.Protocol}, "binding": p.binding(), "sync": p.syncView()}
		return nil
	}
	off, n, err := page(r)
	if err != nil {
		return err
	}
	if !p.Enabled || !p.Discover {
		return problem(403)
	}
	var items []json.RawMessage
	for i := off; i < len(p.Targets) && len(items) <= n; i++ {
		t := p.Targets[i]
		if !p.Invoke {
			t.Mode = "disabled"
		}
		if p.Sync != "ready" {
			t.State = "stale"
		}
		var item json.RawMessage
		err = s.row(`select $1::jsonb||jsonb_build_object('lastSuccessAt',$2::timestamptz,'definitions',
 coalesce(jsonb_agg(jsonb_build_object('role',role,'definitionId',id) order by id),'[]'))
 from agent_definitions where provider_id=$3 and target=$4 and params->>'scope_ref'=$5 and params->>'card_digest'=$6
 and role=any($7::text[]) and capabilities<@$8::text[] and $9`, t, p.Last, s.target, t.Alias, p.Scope, t.Card, t.Roles, t.Capabilities, p.Invoke && t.State == "available" && t.Mode != "disabled").Scan(&item)
		if err != nil {
			return err
		}
		items = append(items, item)
	}
	s.paginate(items, off, n)
	s.etag = tag(p.ProviderVersion)
	return nil
}

func (s *request) configure(r *http.Request) error {
	p, err := s.provider(s.target)
	if err != nil {
		return err
	}
	if err = s.matchVersion(p.ProviderVersion); err != nil {
		return err
	}
	if s.action == "binding" {
		var enabled bool
		var confirmed *bool
		var parent string
		if err = decodeOptional(r, object{"enabled": &enabled, "parentRef": &parent, "confirmParentChange": &confirmed}, "parentRef", "confirmParentChange"); err != nil {
			return err
		}
		if confirmed != nil && !*confirmed || p.Executor != routing.Corgi && parent != "" {
			return problem(422)
		}
		if p.Executor == routing.Corgi {
			parent = first(parent, p.Parent)
			if enabled && (!nonempty(parent) || parent != p.Resource || !p.Discover) {
				return problem(422)
			}
			if p.Parent != "" && parent != p.Parent && (!enabled || confirmed == nil) {
				return problem(409)
			}
			if _, err = s.Exec(s.Context, `update ai_bindings set state='disabled' where provider_id=$1`, s.target); err != nil {
				return err
			}
			if enabled {
				var endpoint string
				if err = s.row("select endpoint from connections where id=$1", p.Connection).Scan(&endpoint); err != nil {
					return err
				}
				external, key := projectKeys(s.org, s.ws, endpoint, parent)
				err = s.row(`insert into ai_bindings(id,organization_id,workspace_id,provider_id,gateway_ref,parent_ref,external_id,creation_key,request_digest,state)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending')
 on conflict(organization_id,workspace_id,gateway_ref,parent_ref) do update set provider_id=excluded.provider_id,state='pending'
 where ai_bindings.provider_id=excluded.provider_id or ai_bindings.state='disabled'
 returning coalesce(subproject_ref,'')`, id(), s.org, s.ws, s.target, p.Gateway, parent, external, key, digest(p.Gateway+"\x00"+parent+"\x00"+external)).Scan(&p.Subproject)
				if err != nil {
					return err
				}
			}
		}
		_, err = s.Exec(s.Context, `update ai_providers set enabled=$2,parent_ref=nullif($3,''),subproject_ref=nullif($4,'') where id=$1`, s.target, enabled, parent, p.Subproject)
		if err != nil {
			return err
		}
		p, err = s.provider(s.target)
		if err != nil {
			return err
		}
	} else {
		var v int64
		if err = decode(r, object{"version": &v}); err != nil {
			return err
		}
		if v != p.ProviderVersion {
			return problem(412)
		}
		if !p.Enabled || !p.Discover || p.Executor != routing.Corgi && p.Executor != routing.ExternalA2A {
			return problem(422)
		}
	}
	if p.Enabled && (p.Executor == routing.Corgi || p.Executor == routing.ExternalA2A) {
		if !p.Discover {
			return problem(403)
		}
		if s.Discovery == nil {
			return problem(503)
		}
		p, err = s.refresh(p)
		if err != nil {
			return err
		}
	}
	s.etag = tag(p.ProviderVersion)
	if s.action == "binding" {
		s.result = p.binding()
	} else {
		s.result = p.syncView()
	}
	return nil
}

func (s *request) refresh(p provider) (provider, error) {
	if !p.Enabled || !p.Discover || p.Executor == routing.Corgi && (p.Parent == "" || p.Parent != p.Resource) {
		return p, problem(403)
	}
	if p.Executor == routing.Corgi && p.Subproject == "" && !p.CanCreate {
		pinned, ok := s.Discovery.(interface{ knownChild(DiscoveryRequest) bool })
		if !ok || !pinned.knownChild(p.DiscoveryRequest) {
			return p, problem(403)
		}
	}
	scope := first(p.Scope, p.Parent)
	var generation int64
	err := s.row(`insert into ai_catalogs(id,organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref,state)
 values($1,$2,$3,$4,$5,$6,$7,$8,'syncing')
 on conflict(organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref)
 do update set state='syncing' where ai_catalogs.state<>'syncing' or ai_catalogs.updated_at<now()-interval '5 minutes' returning row_version`, id(), s.org, s.ws, p.Provider, p.ProviderVersion, p.GrantVersion, p.ConnectionVersion, scope).Scan(&generation)
	if err == pgx.ErrNoRows {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	var snap Snapshot
	var remote error
	if err = s.outside(func() { snap, remote = s.Discovery.Discover(s.Context, p.DiscoveryRequest) }); err != nil {
		return p, err
	}
	now, err := s.provider(p.Provider)
	if err != nil {
		return p, err
	}
	if !now.Enabled || !now.Discover || now.DiscoveryRequest != p.DiscoveryRequest {
		return p, problem(412)
	}
	state := "ready"
	if snap.Unchanged {
		snap.Targets = p.Targets
		snap.ETag = p.ETag
	}
	if remote != nil || snap.Unchanged && p.Last == nil || !validTargets(snap.Targets) || p.Executor == routing.Corgi && (!nonempty(snap.Subproject) || p.Subproject != "" && snap.Subproject != p.Subproject) {
		state = "failed"
	}
	res, err := s.Exec(s.Context, `update ai_catalogs set state=$7,targets=case when $7='ready' then $8 else targets end,
 etag=case when $7='ready' then nullif($9,'') else etag end,last_success_at=case when $7='ready' then now() else last_success_at end
 where provider_id=$1 and provider_version=$2 and grant_version=$3 and connection_version=$4 and scope_ref=$5 and row_version=$6 and state='syncing'`, p.Provider, p.ProviderVersion, p.GrantVersion, p.ConnectionVersion, scope, generation, state, snap.Targets, snap.ETag)
	if err != nil {
		return p, err
	}
	if res.RowsAffected() != 1 {
		return p, problem(412)
	}
	if p.Executor == routing.Corgi {
		b := "active"
		if state != "ready" {
			b = "reconciling"
			snap.Subproject = p.Subproject
		}
		_, err = s.Exec(s.Context, `update ai_bindings set state=$2,subproject_ref=nullif($3,'') where creation_key=$1`, p.CreationKey, b, snap.Subproject)
		if err != nil {
			return p, err
		}
		if state == "ready" && p.Subproject == "" {
			_, err = s.Exec(s.Context, `update ai_providers set subproject_ref=$2 where id=$1`, p.Provider, snap.Subproject)
			if err != nil {
				return p, err
			}
			_, err = s.Exec(s.Context, `insert into ai_catalogs(id,organization_id,workspace_id,provider_id,provider_version,grant_version,connection_version,scope_ref,state,targets,etag,last_success_at)
 values($1,$2,$3,$4,$5,$6,$7,$8,'ready',$9,nullif($10,''),now())`, id(), s.org, s.ws, p.Provider, p.ProviderVersion+1, p.GrantVersion, p.ConnectionVersion, snap.Subproject, snap.Targets, snap.ETag)
			if err != nil {
				return p, err
			}
		}
	}
	return s.provider(p.Provider)
}
func validTargets(items []Target) bool {
	seen := map[string]bool{}
	for _, t := range items {
		if !nonempty(t.Alias) || seen[t.Alias] || !nonempty(t.Name) || !unique(t.Capabilities) || !unique(t.Roles) || !subset(t.Roles, roles) || !slices.Contains([]string{"available", "unavailable", "stale", "denied"}, t.State) || !slices.Contains([]string{"execution", "consultation", "disabled"}, t.Mode) || !nonempty(t.Card) {
			return false
		}
		seen[t.Alias] = true
	}
	return items != nil
}

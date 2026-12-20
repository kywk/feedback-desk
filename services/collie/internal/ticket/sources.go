package ticket

import (
	"collie/internal/source"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"slices"
	"time"
)

type binding struct {
	id, kind, version, name, instance, endpoint, project, connection, grant, health, actor string
	enabled, authorized, accessible                                                        bool
	config                                                                                 obj
	actions                                                                                []string
	synced                                                                                 *time.Time
}

func (s *request) builtin() (binding, error) {
	e := s.exec(`insert into source_bindings(id,organization_id,workspace_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch)
 values($1,$2,$3,'builtin','builtin','manual','{}','{read,comment}',now(),1) on conflict do nothing`, newID(), s.org, s.ws)
	if e != nil {
		return binding{}, e
	}
	var id string
	if e = s.row("select id::text from source_bindings where kind='builtin'").Scan(&id); e != nil {
		return binding{}, e
	}
	return s.getBinding(id)
}
func (s *request) getBinding(id string) (binding, error) {
	b := binding{id: id}
	e := s.row(`select b.kind,'v'||b.row_version,b.filters,b.enabled_at is not null,b.allowed_actions,
 coalesce(c.name,'內建來源'),coalesce(c.instance_key,'builtin'),coalesce(c.endpoint,''),coalesce(g.resource_ref,''),coalesce(c.id::text,''),coalesce(g.id::text,''),
 case c.health when 'healthy' then 'ready' when 'unhealthy' then 'unavailable' when 'degraded' then 'degraded' else 'unknown' end,
 b.kind='builtin' or coalesce(c.enabled and c.kind=b.kind and (c.private_workspace_id is null or c.private_workspace_id=b.workspace_id)
 and g.revoked_at is null and 'read'=any(g.actions),false),
 b.kind='builtin' or coalesce(b.allowed_actions <@ g.actions,false),
 coalesce((select external_user_id from external_accounts where instance_key=c.instance_key and member_id=$2 and verified_at is not null for share),''),
 (select max(last_success_at) from source_cursors where binding_id=b.id)
 from source_bindings b left join connection_grants g on g.id=b.grant_id left join connections c on c.id=g.connection_id
 where b.id=$1 and not (b.filters ? '_deleted') for share of b`, id, s.member).Scan(&b.kind, &b.version, &b.config, &b.enabled, &b.actions, &b.name, &b.instance, &b.endpoint, &b.project, &b.connection, &b.grant, &b.health, &b.accessible, &b.authorized, &b.actor, &b.synced)
	if b.kind == "builtin" {
		b.health = "ready"
	}
	b.authorized = b.accessible && b.authorized
	if !b.enabled || !b.authorized {
		b.health = "disabled"
	}
	return b, e
}
func (s *request) active(id string) (binding, error) {
	b, e := s.getBinding(id)
	if e != nil {
		return b, e
	}
	if !b.enabled || !b.authorized || b.kind != "builtin" && b.actor == "" {
		return b, hidden
	}
	if b.kind != "builtin" {
		var ok bool
		if e = s.row(`select true from connection_grants g join connections c on c.id=g.connection_id
 where g.id=$1 and c.id=$2 and c.enabled and g.revoked_at is null and c.kind=$3 and c.instance_key=$4 and c.endpoint=$5
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and 'read'=any(g.actions) and $6::text[] <@ g.actions for share of g,c`, b.grant, b.connection, b.kind, b.instance, b.endpoint, b.actions).Scan(&ok); e != nil {
			return b, e
		}
	}
	return b, nil
}
func (s *request) remote(b binding, id string) (source.Snapshot, error) {
	if s.Reader == nil || b.kind == "builtin" {
		return source.Snapshot{}, hidden
	}
	ref := source.Reference{Kind: b.kind, Connection: b.connection, Endpoint: b.endpoint, Project: b.project, Actor: b.actor, ExternalID: id}
	var r source.Snapshot
	var e error
	if s.write && one(b.kind, "jira gitlab") {
		scope := source.Scope{Pool: s.pool, Org: s.org, Workspace: s.ws, User: s.user}
		r, e = scope.ReadInTx(s, s.tx, s.Reader, ref)
	} else {
		r, e = s.Reader.Read(s, ref)
	}
	if e != nil {
		return r, e
	}
	if r.TicketID != id || r.Version == "" || r.Summary == "" || r.Description == "" || r.ReporterRef == "" || r.SourceState == "" || !one(r.Status, statuses) || !one(r.Control, controls) || !s.team && r.ReporterRef != b.actor {
		return r, hidden
	}
	return r, nil
}

// Admission filters apply only to new references. A later filter change
// must not erase the history of a ticket already accepted.
func (b binding) accepts(r source.Snapshot) bool {
	f, _ := b.config["filters"].(obj)
	for key, values := range map[string][]string{
		"issueTypes": {r.IssueType}, "priorities": {r.Priority}, "statuses": {r.SourceState, r.Status},
		"components": {r.Component}, "labels": r.Labels,
	} {
		options, _ := f[key].([]any)
		if len(options) > 0 && !slices.ContainsFunc(options, func(v any) bool { x, ok := v.(string); return ok && slices.Contains(values, x) }) {
			return false
		}
	}
	// Native query evaluation requires an adapter that can verify membership.
	return f["query"] == nil
}
func (s *request) view(b binding, summary bool) obj {
	out := obj{"kind": b.kind, "connectionId": b.id, "health": b.health}
	if b.synced != nil {
		out["lastSyncAt"] = b.synced
	}
	if summary {
		out["name"] = b.name
		return out
	}
	out["enabled"] = b.enabled
	if b.kind == "builtin" {
		out["mode"] = "builtin"
		return out
	}
	for _, k := range []string{"mode", "trigger", "permissions", "filters", "intervalSeconds", "native", "capabilities"} {
		if v := b.config[k]; v != nil {
			out[k] = v
		}
	}
	out["projectRef"] = b.project
	out["connectionRef"] = b.connection
	out["grantId"] = b.grant
	if out["mode"] != "api" {
		out["webhookUrl"] = s.webhookOrigin(b.config) + "/webhooks/" + b.kind + "/" + b.id
	}
	return out
}
func (s *request) sources() (obj, error) {
	if s.id != "" {
		b, e := s.getBinding(s.id)
		if e != nil {
			return nil, e
		}
		if !b.accessible {
			return nil, hidden
		}
		s.etag = `"` + b.version + `"`
		return s.view(b, false), nil
	}
	if _, e := s.builtin(); e != nil {
		return nil, e
	}
	ids, e := s.ids("select id::text from source_bindings where not (filters ? '_deleted') order by id")
	if e != nil {
		return nil, e
	}
	var items []obj
	for _, id := range ids {
		b, e := s.getBinding(id)
		if e != nil {
			return nil, e
		}
		summary := s.action == "listVisibleSources"
		if !b.accessible || summary && (!b.authorized || !b.enabled || b.kind != "builtin" && b.actor == "") {
			continue
		}
		items = append(items, s.view(b, summary))
	}
	return s.page(items, "connectionId")
}
func (s *request) changeSource() (obj, error) {
	create := s.action == "createSource"
	m := s.in
	var b binding
	var e error
	if !create {
		b, e = s.getBinding(s.id)
		if e != nil {
			return nil, e
		}
		if !b.accessible {
			return nil, hidden
		}
		if b.kind == "builtin" {
			return nil, denied
		}
		if e = s.check(b.version); e != nil {
			return nil, e
		}
		switch s.action {
		case "deleteSource":
			e = s.exec(`update source_bindings set enabled_at=null,writer_epoch=writer_epoch+1,filters=filters||'{"_deleted":true}' where id=$1`, s.id)
			return s.receipt("recorded"), e
		case "importSource":
			if !b.enabled || !b.authorized || !slices.Contains(b.actions, "sync") {
				return nil, denied
			}
			a, x := time.Parse(time.RFC3339, str(m, "from"))
			z, y := time.Parse(time.RFC3339, str(m, "until"))
			if !fields(m, "from until", "") || x != nil || y != nil || !a.Before(z) {
				return nil, invalid
			}
			return s.receipt("accepted"), nil
		}
	}
	if m["webhookUrl"] != nil || m["capabilities"] != nil {
		return nil, invalid
	}
	actions, e := settings(m, create)
	if e != nil {
		return nil, e
	}
	if create {
		b.connection = str(m, "connectionRef")
		b.project = str(m, "projectRef")
		s.id = newID()
	}
	var granted []string
	var apiSecret, grantMode string
	e = s.row(`select g.id::text,c.kind,g.actions,c.endpoint,coalesce(c.secret_id::text,''),
 coalesce((select result->>'mode' from operation_receipts r where r.target_ref=g.id::text and action='grantConnection' and state='recorded' order by r.created_at desc,r.id desc limit 1),'hybrid') from connection_grants g join connections c on c.id=g.connection_id
 where c.id=$1 and g.resource_ref=$2 and g.revoked_at is null and c.enabled and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and c.kind in ('airedale','jira','gitlab') for share`, b.connection, b.project).Scan(&b.grant, &b.kind, &granted, &b.endpoint, &apiSecret, &grantMode)
	if e != nil {
		return nil, e
	}
	for _, a := range actions {
		if !slices.Contains(granted, a) {
			return nil, denied
		}
	}
	mode := str(m, "mode")
	if grantMode != "hybrid" && grantMode != mode {
		return nil, denied
	}
	actions, e = b.nativeSettings(m, apiSecret, actions)
	if e != nil {
		return nil, e
	}
	native, _ := m["native"].(obj)
	if mode == "api" {
		mode = "poll"
	} else if s.webhookOrigin(m) == "" {
		return nil, status(503)
	}
	if create {
		var old string
		e = s.row("select id::text from source_bindings where grant_id=$1 and filters ? '_deleted'", b.grant).Scan(&old)
		if e == nil {
			s.id = old
			create = false
		} else if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
	}
	args := []any{s.id, mode, m["trigger"].(obj)["kind"], m["intervalSeconds"], m, actions, m["enabled"], native["verifySecretRef"]}
	sql := `update source_bindings set webhook_secret_id=$8,sync_mode=$2,trigger_mode=$3,interval_seconds=$4,filters=$5,allowed_actions=$6,enabled_at=case when $7 then now() end,writer_epoch=writer_epoch+1 where id=$1`
	if create {
		args = append(args, s.org, s.ws, b.grant, b.kind)
		sql = `insert into source_bindings(id,sync_mode,trigger_mode,interval_seconds,filters,allowed_actions,enabled_at,webhook_secret_id,writer_epoch,organization_id,workspace_id,grant_id,kind)
 values($1,$2,$3,$4,$5,$6,case when $7 then now() end,$8,1,$9,$10,$11,$12)`
	}
	if e = s.exec(sql, args...); e != nil {
		return nil, e
	}
	b, e = s.getBinding(s.id)
	if e != nil {
		return nil, e
	}
	s.etag = fmt.Sprintf("%q", b.version)
	return s.view(b, false), nil
}
func (s *request) workbench() (obj, error) {
	var ai, repo, sync bool
	e := s.row(`select exists(select from role_routes r join agent_definitions d on d.id=r.definition_id join ai_providers p on p.id=d.provider_id join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id where r.role='pm' and d.role=r.role and (c.private_workspace_id is null or c.private_workspace_id=r.workspace_id) and r.enabled and p.enabled and c.enabled and g.revoked_at is null and 'invoke'=any(g.actions) for share of r,p,g,c),
 exists(select from repositories),exists(select from source_bindings b join connection_grants g on g.id=b.grant_id where b.enabled_at is not null and g.revoked_at is null and 'sync'=any(g.actions))`).Scan(&ai, &repo, &sync)
	caps := []string{}
	missing := []string{}
	if s.canPost {
		caps = append(caps, "report", "comment")
	}
	if s.staff && s.canPost {
		caps = append(caps, "assign", "takeover")
		if ai {
			caps = append(caps, "analyze")
		}
	}
	if s.manage {
		caps = append(caps, "manage_sources")
		if sync {
			caps = append(caps, "sync")
		}
	}
	if !ai {
		missing = append(missing, "ai")
	}
	if !repo {
		missing = append(missing, "repositories")
	}
	return obj{"workspaceId": s.ws, "capabilities": caps, "missing": missing, "aiConfigured": ai}, e
}

package workspace

import (
	"collie/internal/template"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// A preapproved candidate is provisioned suspended, before any membership
// update. Suspending an existing member increments row_version and never
// turns them into a candidate. Revoked members stay hidden.
const candidateSQL = `(m.state='suspended' and m.row_version=1 and m.role='member' and u.kind='human' and u.disabled_at is null)`

func (s *request) list() (object, error) {
	var sql string
	var args []any
	switch s.resource {
	case "org":
		sql = "select id::text from organizations where state<>'archived'"
	case "workspace":
		sql = "select id::text from workspaces where state<>'archived'"
	case "orgMember", "service":
		sql = "select user_id::text from organization_members m join users u on u.id=m.user_id where m.state<>'revoked' and not " + candidateSQL
		if s.resource == "service" {
			sql += " and u.kind='service'"
		}
	case "member":
		sql = `select user_id::text from organization_members m join workspace_members w on w.member_id=m.id
join users u on u.id=m.user_id where w.state='active' and m.state='active' and u.disabled_at is null`
	case "external":
		sql = "select id::text from external_accounts where verified_at is not null and member_id=$1"
		args = []any{s.member}
	}
	args = append(args, s.cursor)
	// Only organization and workspace discovery need additional filtering
	// per candidate. All other collections can be bounded in PostgreSQL.
	query := "select candidate from (" + sql + ") as page(candidate) where candidate > $" + strconv.Itoa(len(args)) + " order by candidate"
	if (s.resource != "org" || s.platformAdmin) && (s.resource != "workspace" || s.orgAdmin) {
		query += " limit " + strconv.Itoa(s.limit+1)
	}
	ids, e := s.ids(query, args...)
	if e != nil {
		return nil, e
	}
	items := []object{}
	var next any
	last := ""
	for _, id := range ids {
		s.id = id
		if s.resource == "org" && !s.platformAdmin {
			if e = s.scope(id, ""); e != nil {
				return nil, e
			}
			var ok bool
			if e = s.row(`select exists(select from organization_members m join organizations o on m.organization_id=o.id
where m.user_id=$1 and m.state='active' and o.state='active')`, s.actor.UserID).Scan(&ok); e != nil {
				return nil, e
			}
			if !ok {
				continue
			}
		}
		if s.resource == "workspace" && !s.orgAdmin {
			if e = s.workspaceAccess(id); e != nil {
				return nil, e
			}
			if s.member == "" {
				continue
			}
		}
		item, _, e := s.read()
		if errors.Is(e, pgx.ErrNoRows) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if s.resource == "workspace" && !s.orgAdmin && item["state"] != "active" {
			continue
		}
		if len(items) == s.limit {
			next = last
			break
		}
		items = append(items, item)
		last = id
	}
	return object{"items": items, "nextCursor": next}, nil
}

func (s *request) read() (object, string, error) {
	var data object
	var version string
	var e error
	switch s.resource {
	case "org":
		e = s.row(`select jsonb_build_object('organizationId',id,'slug',slug,'name',name,'state',state),row_version::text
from organizations where id=$1 and state<>'archived'`, s.id).Scan(&data, &version)
	case "workspace":
		e = s.row(`select jsonb_build_object('organizationId',organization_id,'workspaceId',id,'slug',slug,'name',name,'state',state),row_version::text
from workspaces where id=$1 and state<>'archived'`, s.id).Scan(&data, &version)
		if e == nil && s.ws != "" {
			id, defaults, err := template.Snapshot(s.ctx, s.tx, s.ws)
			if err != nil {
				return nil, "", err
			}
			if id != "" {
				data["templateId"] = id
				data["defaults"] = defaults
			}
			data["roles"] = s.roles
			var missing []string
			e = s.row(`select array_remove(array[
case when not exists(select from connections c join connection_grants g on g.connection_id=c.id where c.enabled and cardinality(g.actions)>0 and c.secret_id is not null and g.revoked_at is null) then 'credentials' end,
case when not exists(select from connection_grants g join connections c on c.id=g.connection_id where c.enabled and g.revoked_at is null and cardinality(g.actions)>0) then 'grants' end,
case when not exists(select from workspace_members where state='active') then 'members' end,
case when not exists(select from source_bindings where enabled_at is not null) then 'sources' end,
case when not exists(select from repositories) then 'repositories' end,
case when not exists(select from ai_providers where enabled) then 'agents' end,
case when not exists(select from environments) then 'verification' end],null)`).Scan(&missing)
			data["missing"] = missing
		}
	case "orgMember", "user", "service":
		e = s.row(`select jsonb_build_object('userId',u.id,'displayName',u.display_name) ||
case when `+candidateSQL+` then jsonb_build_object('state','eligible') else jsonb_build_object('kind',u.kind,
'role',case m.role when 'admin' then 'organization_admin' else 'member' end,
'state',case when m.state='active' and u.disabled_at is null then 'active' else 'disabled' end) end,
concat(m.row_version,'/',u.row_version) from users u join organization_members m on m.user_id=u.id
where u.id=$1 and m.state<>'revoked'`, s.id).Scan(&data, &version)
		if e == nil && s.resource == "service" {
			if data["kind"] != "service" {
				return nil, "", hidden
			}
			delete(data, "kind")
			delete(data, "role")
		}
	case "member":
		e = s.row(`select jsonb_build_object('userId',u.id,'displayName',u.display_name) ||
case when w.state='active' then jsonb_build_object('roles',`+rolesSQL+`) else jsonb_build_object('state','eligible') end,
concat(m.row_version,'/',u.row_version,'/',w.row_version)
from users u join organization_members m on m.user_id=u.id left join workspace_members w on w.member_id=m.id
where u.id=$1 and m.state='active' and u.disabled_at is null`, s.id).Scan(&data, &version)
	case "external":
		e = s.row(`select jsonb_build_object('accountId',id,'userId',$3::uuid,'instanceKey',instance_key,'externalUserId',external_user_id,'verifiedAt',verified_at),row_version::text
from external_accounts where id=$1 and member_id=$2 and verified_at is not null`, s.id, s.member, s.actor.UserID).Scan(&data, &version)
	}
	if e != nil {
		return nil, "", e
	}
	return data, `"` + digest(s.resource, s.org, s.ws, s.id, version, data) + `"`, nil
}

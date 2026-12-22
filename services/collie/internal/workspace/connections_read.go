package workspace

import (
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

const connectionView = `select id::text,row_version,jsonb_strip_nulls(jsonb_build_object(
'connectionId',id,'name',name,'kind',kind,'endpoint',endpoint,'secretRef',secret_id,
'privateWorkspaceId',private_workspace_id,'instanceKey',instance_key,'enabled',enabled,
'health',case when health in ('unhealthy','degraded') then 'failed' else health end,
'authScheme',auth_scheme,'checkedAt',checked_at,
'lastSuccessAt',case when health='healthy' then checked_at when health<>'unknown' then
 (select max(a.created_at) from audit_logs a where a.target_ref=c.id::text and a.action='probeConnection'
 and a.before_digest=c.instance_key and outcome='healthy') end,
'failureReason',case when health in ('unhealthy','degraded') then
 (select outcome from audit_logs a where a.target_ref=c.id::text and a.action='probeConnection'
 and outcome in ('timeout','unauthorized','unavailable','denied') order by a.created_at desc limit 1) end))
from connections c where secret_id is not null and private_workspace_id is not distinct from scope_id('app.workspace_id')`

// V1 has no grant mode column. Read the latest successful grant receipt;
// never encode synchronization settings as permissions.
const grantView = `select id::text,row_version,jsonb_strip_nulls(jsonb_build_object(
'grantId',id,'workspaceId',workspace_id,'connectionId',connection_id,'resourceRef',resource_ref,
'actions',actions,'revokedAt',revoked_at,'mode',coalesce(
 (select result->>'mode' from operation_receipts r where r.target_ref=g.id::text and action='grantConnection'
 and state='recorded' order by r.created_at desc,r.id desc limit 1),'hybrid')) || coalesce((
 select jsonb_build_object('serviceName',c.name,'serviceKind',c.kind)
 from connections c where c.id=g.connection_id and c.organization_id=g.organization_id
 and (c.private_workspace_id is null or c.private_workspace_id=g.workspace_id)
 and g.revoked_at is null and c.kind in ('corgi','a2a','llm','bridge','mcp')
 and g.actions && array['discover','invoke']::text[]), '{}'::jsonb))
from connection_grants g where true`

func (s *connectionRequest) fetch() (object, string, error) {
	scopes := []string{s.ws}
	view := grantView
	if s.ws == "" {
		view = connectionView
		ids, e := s.ids("select id::text from workspaces")
		if e != nil {
			return nil, "", e
		}
		scopes = append(scopes, ids...)
	}
	type item struct {
		id      string
		version int64
		data    object
	}
	items := []item{}
	for _, ws := range scopes {
		if e := s.scope(s.org, ws); e != nil {
			return nil, "", e
		}
		rows, e := s.tx.Query(s.ctx, view+` and ($1::text='' or id::text=$1) and id::text>$2 order by id::text limit $3`, s.id, s.cursor, s.limit+1)
		if e != nil {
			return nil, "", e
		}
		batch, e := pgx.CollectRows(rows, func(r pgx.CollectableRow) (item, error) {
			var v item
			e := r.Scan(&v.id, &v.version, &v.data)
			if e == nil {
				addChecks(v.data, v.version)
			}
			return v, e
		})
		if e != nil {
			return nil, "", e
		}
		if s.id != "" && len(batch) > 0 {
			v := batch[0]
			return v.data, `"` + digest(s.org, ws, v.id, v.version, v.data) + `"`, nil
		}
		items = append(items, batch...)
		slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.id, b.id) })
		if len(items) > s.limit+1 {
			items = items[:s.limit+1]
		}
	}
	if s.id != "" {
		return nil, "", hidden
	}
	data := []object{}
	var next any
	for i, v := range items {
		if i == s.limit {
			next = items[i-1].id
			break
		}
		data = append(data, v.data)
	}
	return object{"items": data, "nextCursor": next}, "", nil
}

// HEAD carries no credentials. Even a successful response says nothing
// about the managed identity or any individual permission.
func addChecks(data object, version int64) {
	switch data["kind"] {
	case "llm", "mcp", "bridge", "corgi", "a2a":
	default:
		return
	}
	transport := "unknown"
	switch data["health"] {
	case "healthy":
		transport = "allowed"
	case "failed":
		switch data["failureReason"] {
		case "timeout", "unavailable":
			transport = "unavailable"
		case "denied":
			transport = "denied"
		case "unauthorized":
			transport = "allowed"
		}
	}
	data["version"] = version
	data["checks"] = object{"transport": transport, "identity": "unknown", "discover": "unknown", "invoke": "unknown", "read": "unknown", "cancel": "unknown", "createSubproject": "unknown"}
}

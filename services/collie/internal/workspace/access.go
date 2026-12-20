package workspace

import (
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Only global organizations are discoverable without scope. Probe membership
// under each candidate's RLS before resolving a session's workspace URL.
func (s *request) scope(org, ws string) error {
	return s.exec(`select set_config('app.user_id',$1,true),set_config('app.organization_id',$2,true),
set_config('app.workspace_id',$3,true),set_config('app.route_id','',true)`, s.actor.UserID, org, ws)
}
func (s *request) ids(sql string, args ...any) ([]string, error) {
	rows, e := s.tx.Query(s.ctx, sql, args...)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *request) resolve() error {
	ids, e := s.ids("select id::text from organizations where state='active'")
	if e != nil {
		return e
	}
	for _, id := range ids {
		if e = s.scope(id, ""); e != nil {
			return e
		}
		var found bool
		if e = s.row(`select exists(select from organization_members where user_id=$1 and state='active')
and exists(select from workspaces where id=$2 and state<>'archived')`, s.actor.UserID, s.ws).Scan(&found); e != nil {
			return e
		}
		if found {
			s.org = id
			return nil
		}
	}
	return hidden
}

const rolesSQL = `array(select case role when 'admin' then 'workspace_admin' else role end
 from member_roles where member_id=w.id order by role)`

func (s *request) workspaceAccess(ws string) error {
	s.roles = []string{}
	s.member = ""
	if e := s.scope(s.org, ws); e != nil {
		return e
	}
	e := s.row(`select w.id::text,`+rolesSQL+` from workspace_members w join organization_members m on m.id=w.member_id
where m.user_id=$1 and m.state='active' and w.state='active'`, s.actor.UserID).Scan(&s.member, &s.roles)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	return e
}

func (s *request) authorize(method string) error {
	if s.ws != "" {
		if e := s.resolve(); e != nil {
			return e
		}
	}
	// Serialize management changes per organization, including checks of the
	// final human administrator across all of its workspaces.
	if s.org != "" {
		lock := "for share"
		if method != "GET" {
			lock = "for update"
		}
		var state string
		if e := s.row("select state from organizations where id=$1 and state<>'archived' "+lock, s.org).Scan(&state); e != nil {
			return e
		}
		if state != "active" && s.resource != "org" {
			return hidden
		}
	}
	if e := s.row("select platform_admin from users where id=$1 and kind='human' and disabled_at is null for share", s.actor.UserID).Scan(&s.platformAdmin); e != nil {
		return e
	}
	s.platformAdmin = s.platformAdmin && s.actor.PlatformAdmin
	if s.resource == "org" {
		if method != "GET" && !s.platformAdmin {
			return denied
		}
		if s.platformAdmin || s.org == "" {
			return nil
		}
	}
	if e := s.scope(s.org, ""); e != nil {
		return e
	}
	if e := s.row(`select role='admin' from organization_members m join organizations o on o.id=m.organization_id
where m.user_id=$1 and m.state='active' and o.state='active'`, s.actor.UserID).Scan(&s.orgAdmin); e != nil {
		return e
	}
	if s.ws != "" {
		if e := s.workspaceAccess(s.ws); e != nil {
			return e
		}
		var active bool
		if e := s.row("select state='active' from workspaces where id=$1 and state<>'archived'", s.ws).Scan(&active); e != nil {
			return e
		}
		if (!active || s.member == "") && !(s.orgAdmin && s.resource == "workspace") {
			return hidden
		}
	}
	switch s.resource {
	case "org", "external":
		return nil
	case "member":
		if slices.Contains(s.roles, "workspace_admin") {
			return nil
		}
	case "workspace":
		if method == "GET" || s.orgAdmin {
			return nil
		}
	default:
		if s.orgAdmin {
			return nil
		}
	}
	return denied
}

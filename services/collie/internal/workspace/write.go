package workspace

import (
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"collie/internal/identity"
	"collie/internal/template"
	"github.com/jackc/pgx/v5"
)

func (s *request) write(method string) (object, error) {
	op := uuid()
	action := method + "." + s.resource
	trace := op
	var fingerprint string
	var old object
	if method == "POST" {
		// The session may have been revoked while waiting for the organization lock.
		if s.resource == "workspace" && s.fields["templateId"] != "" {
			var active bool
			err := s.row(`select true from credentials where id=$1 and user_id=$2 and kind='session'
 and revoked_at is null and expires_at>clock_timestamp() for share`, s.actor.CredentialID, s.actor.UserID).Scan(&active)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, problem("unauthorized")
			}
			if err != nil {
				return nil, err
			}
		}
		trace = digest(s.actor.UserID, s.org, s.ws, action, s.key)
		if s.resource == "external" {
			if e := s.verifyExternal(); e != nil {
				return nil, e
			}
		}
		if s.resource == "org" {
			if e := s.exec("select pg_advisory_xact_lock(hashtextextended($1,0))", trace); e != nil {
				return nil, e
			}
		}
		var stored string
		var e error
		switch s.resource {
		case "org":
			e = s.row("select target_ref,split_part(outcome,':',2) from system_audit where actor_ref=$1 and action=$2 and trace_id=$3", s.actor.UserID, action, trace).Scan(&s.id, &stored)
		case "external":
			e = s.row("select target_ref,request_digest from operation_receipts where actor_ref=$1 and action=$2 and operation_key=$3", s.actor.UserID, action, trace).Scan(&s.id, &stored)
		default:
			e = s.row("select target_ref,after_digest from audit_logs where workspace_id is null and actor_ref=$1 and action=$2 and trace_id=$3", s.actor.UserID, action, trace).Scan(&s.id, &stored)
		}
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
		if errors.Is(e, pgx.ErrNoRows) {
			s.id = uuid()
		}
		fingerprint = digest(s.fields)
		if s.resource == "user" {
			// Avoid storing a fast offline password verifier in the audit trail.
			key, err := pbkdf2.Key(sha256.New, fingerprint, []byte(s.id), 600000, 32)
			if err != nil {
				return nil, err
			}
			fingerprint = hex.EncodeToString(key)
		}
		if e == nil {
			if stored != fingerprint {
				return nil, problem("idempotency_conflict")
			}
			if s.resource == "workspace" {
				s.ws = s.id
				if e = s.workspaceAccess(s.ws); e != nil {
					return nil, e
				}
			}
			data, _, e := s.read()
			return data, e
		}
	} else {
		var tag string
		var e error
		old, tag, e = s.read()
		if e != nil {
			return nil, e
		}
		if tag != s.match {
			return nil, problem("stale_version")
		}
		fingerprint = digest(s.fields, s.assigned, s.match)
	}
	org, ws := s.org, s.ws
	if e := s.mutate(method, old); e != nil {
		return nil, e
	}
	receipt := object{"operationId": op, "resourceId": s.id, "state": "recorded"}
	if ws != "" {
		if e := s.exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
values($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),'recorded',$10)`, op, org, ws, s.actor.UserID, trace, action, s.id, fingerprint, s.match, receipt); e != nil {
			return nil, e
		}
	}
	// V1 operation_receipts requires a workspace. Use append-only audit rows for
	// parent operations, with a hashed trace key under the same transaction lock.
	var e error
	if s.resource == "org" && method == "POST" {
		e = s.exec("insert into system_audit(id,actor_ref,action,target_ref,trace_id,outcome) values($1,$2,$3,$4,$5,$6)", op, s.actor.UserID, action, s.id, trace, "recorded:"+fingerprint)
	} else {
		if e = s.scope(org, ws); e != nil {
			return nil, e
		}
		e = s.exec(`insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,after_digest,outcome)
values($1,$2,nullif($3,'')::uuid,$4,$5,$6,$7,$8,'recorded')`, op, org, ws, s.actor.UserID, action, s.id, trace, fingerprint)
	}
	if e != nil {
		return nil, e
	}
	if method == "DELETE" {
		return receipt, nil
	}
	if s.resource == "workspace" {
		if e = s.workspaceAccess(s.ws); e != nil {
			return nil, e
		}
	}
	data, _, e := s.read()
	return data, e
}

func (s *request) mutate(method string, old object) error {
	f := s.fields
	if method == "POST" {
		switch s.resource {
		case "org":
			if e := s.exec("insert into organizations(id,slug,name,state) values($1,$2,$3,'active')", s.id, f["slug"], f["name"]); e != nil {
				return e
			}
			if e := s.scope(s.id, ""); e != nil {
				return e
			}
			return s.exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'admin','active')", uuid(), s.id, s.actor.UserID)
		case "workspace":
			s.ws = s.id
			if e := s.scope(s.org, s.ws); e != nil {
				return e
			}
			if e := s.exec(`insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting)
values($1,$2,$3,$4,'active',$5,1,false)`, s.id, s.org, f["slug"], f["name"], strings.ToUpper(f["slug"])); e != nil {
				return e
			}
			if id := f["templateId"]; id != "" {
				if e := template.Apply(s.ctx, s.tx, s.org, s.ws, s.actor.UserID, id); e != nil {
					return e
				}
			}
			return s.assign(s.actor.UserID, []string{"workspace_admin"})
		case "external":
			return s.bind()
		case "user", "service":
			kind := "service"
			var login, hash any
			if s.resource == "user" {
				kind = "human"
				login = f["login"]
				value, e := identity.HashPassword(f["password"])
				if e != nil {
					return badInput
				}
				hash = value
			}
			if e := s.exec("insert into users(id,kind,display_name,login,password_hash,platform_admin) values($1,$2,$3,$4,$5,false)", s.id, kind, f["displayName"], login, hash); e != nil {
				return e
			}
			return s.exec("insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", uuid(), s.org, s.id)
		}
	}
	switch s.resource {
	case "org":
		return s.exec("update organizations set name=$2,state=$3 where id=$1", s.id, f["name"], f["state"])
	case "workspace":
		return s.exec("update workspaces set name=$2,state=$3 where id=$1", s.ws, f["name"], f["state"])
	case "external":
		return s.exec("update external_accounts set verified_at=null,member_id=null where id=$1 and member_id=$2", s.id, s.member)
	case "member":
		if method == "DELETE" {
			if old["state"] == "eligible" {
				return hidden
			}
			if e := s.exec("update workspace_members set state='revoked' where member_id=(select id from organization_members where user_id=$1)", s.id); e != nil {
				return e
			}
			if e := s.revoke(s.id); e != nil {
				return e
			}
		} else {
			if e := s.assign(s.id, s.assigned); e != nil {
				return e
			}
		}
		return s.checkAdmin()
	case "orgMember", "service":
		role, state := f["role"], f["state"]
		if old["state"] == "eligible" && state != "active" {
			if method == "DELETE" {
				return hidden
			}
			return badInput
		}
		if method == "DELETE" {
			state = "revoked"
		}
		if state == "disabled" {
			state = "suspended"
		}
		if role == "organization_admin" {
			if old["kind"] == "service" {
				return denied
			}
			role = "admin"
		}
		if e := s.exec("update organization_members set state=$2,role=coalesce(nullif($3,''),role) where user_id=$1", s.id, state, role); e != nil {
			return e
		}
		var ok bool
		if e := s.row(`select exists(select from organization_members m join users u on m.user_id=u.id
where m.role='admin' and m.state='active' and u.disabled_at is null and u.kind='human')`).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return lastAdmin
		}
		if state != "active" {
			ids, e := s.ids("select id::text from workspaces where state<>'archived'")
			if e != nil {
				return e
			}
			for _, ws := range ids {
				if e = s.scope(s.org, ws); e != nil {
					return e
				}
				if e = s.revoke(s.id); e != nil {
					return e
				}
				if e = s.checkAdmin(); e != nil {
					return e
				}
			}
		}
		return nil
	}
	return invalid
}

func (s *request) revoke(user string) error {
	const target = `select w.id from workspace_members w join organization_members m on m.id=w.member_id where m.user_id=$1`
	if e := s.exec("update api_tokens set revoked_at=now() where revoked_at is null and member_id in ("+target+")", user); e != nil {
		return e
	}
	return s.exec("update external_accounts set member_id=null,verified_at=null where member_id in ("+target+")", user)
}

func (s *request) checkAdmin() error {
	var ok bool
	if e := s.row(`select exists(select from member_roles r join workspace_members w on w.id=r.member_id
join organization_members m on m.id=w.member_id join users u on u.id=m.user_id
where r.role='admin' and m.state='active' and w.state='active' and u.kind='human' and u.disabled_at is null)`).Scan(&ok); e != nil {
		return e
	}
	if !ok {
		return lastAdmin
	}
	return nil
}

func (s *request) assign(user string, roles []string) error {
	var member, kind string
	if e := s.row(`select m.id::text,u.kind from organization_members m join users u on u.id=m.user_id
where m.state='active' and m.user_id=$1 and u.disabled_at is null`, user).Scan(&member, &kind); e != nil {
		return e
	}
	if kind == "service" && (slices.Contains(roles, "workspace_admin") || slices.Contains(roles, "reviewer")) {
		return denied
	}
	var id string
	if e := s.row(`insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')
on conflict(organization_id,workspace_id,member_id) do update set state='active' returning id::text`, uuid(), s.org, s.ws, member).Scan(&id); e != nil {
		return e
	}
	existing, e := s.ids("select role from member_roles where member_id=$1", id)
	if e != nil {
		return e
	}
	roles = slices.Clone(roles)
	for i, r := range roles {
		if r == "workspace_admin" {
			roles[i] = "admin"
		}
	}
	if e = s.exec("delete from member_roles where member_id=$1 and not (role=any($2::text[]))", id, roles); e != nil {
		return e
	}
	for _, r := range roles {
		if slices.Contains(existing, r) {
			continue
		}
		if e = s.exec("insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,$5)", uuid(), s.org, s.ws, id, r); e != nil {
			return e
		}
	}
	return nil
}

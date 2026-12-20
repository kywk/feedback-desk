package retention

import (
	"net/http"

	"github.com/jackc/pgx/v5"
)

type policy struct {
	Category string `json:"category"`
	Days     int    `json:"days"`
	Enabled  bool   `json:"enabled"`
}
type settings struct {
	Default, Effective      policy
	DefaultVersion, Version int64
}

func (s *request) settings() (settings, error) {
	var p settings
	p.Default = policy{Category: "log", Days: 30}
	e := s.row("select coalesce(days,0),enabled,row_version from retention_defaults where category='log' for share").Scan(&p.Default.Days, &p.Default.Enabled, &p.DefaultVersion)
	if e != nil && e != pgx.ErrNoRows {
		return p, e
	}
	p.Effective = p.Default
	e = s.row("select coalesce(days,0),enabled,row_version from retention_rules where category='log' for share").Scan(&p.Effective.Days, &p.Effective.Enabled, &p.Version)
	if e == pgx.ErrNoRows {
		e = nil
	}
	return p, e
}

func (s *request) summary() (object, error) {
	p, e := s.settings()
	if e != nil {
		return nil, e
	}
	var categories, audit []object
	var ids []string
	e = s.row(`select jsonb_agg(jsonb_build_object('category',kind,'days',days,'enabled',kind='log' and $2::boolean,'count',n,'bytes',coalesce(size,0),'cleanable',kind='log')) from (
 select 'log' kind,$1::int days,count(*) n,sum(octet_length(output::text)) size from agent_attempts where output is not null and state in ('failed','cancelled')
 union all select 'artifact',90,count(*),sum(bytes) from objects where deleted_at is null and state!='deleted'
 union all select 'analysis',180,count(*),sum(octet_length(to_jsonb(a)::text)) from analyses a
 union all select 'audit',365,count(*),sum(octet_length(to_jsonb(a)::text)) from audit_logs a where workspace_id=$3
 union all select 'ticket',null,count(*),sum(octet_length(to_jsonb(t)::text)) from tickets t
 ) usage`, p.Effective.Days, p.Effective.Enabled, s.ws).Scan(&categories)
	if e != nil {
		return nil, e
	}
	e = s.row("select array(select distinct ticket_id::text from ticket_holds where released_at is null order by 1)").Scan(&ids)
	if e != nil {
		return nil, e
	}
	e = s.row(`select coalesce(jsonb_agg(x),'[]') from (select action,actor_ref "actorId",target_ref target,created_at at from audit_logs where workspace_id=$1 and action like 'retention.%' order by created_at desc,id desc limit 100)x`, s.ws).Scan(&audit)
	if e != nil {
		return nil, e
	}
	return object{"categories": categories, "audit": audit, "holds": ids, "organizationPolicy": p.Default, "workspaceOverride": p.Version != 0, "canManageOrganization": s.orgAdmin}, nil
}

func (s *request) change(r *http.Request) (object, error) {
	target := s.ws
	switch s.action {
	case "policy", "organization-policy":
		var p policy
		if decode(r, object{"category": &p.Category, "days": &p.Days, "enabled": &p.Enabled}) != nil || p.Category != "log" || p.Days < 1 || p.Days > 3650 {
			return nil, problem(400)
		}
		if s.action == "organization-policy" {
			target = s.org
			_, e := s.Exec(s.Context, `insert into retention_defaults(id,organization_id,category,days,enabled) values($1,$2,'log',$3,$4)
 on conflict(organization_id,category) do update set days=excluded.days,enabled=excluded.enabled`, id(), s.org, p.Days, p.Enabled)
			if e != nil {
				return nil, e
			}
		} else {
			_, e := s.Exec(s.Context, `insert into retention_rules(id,organization_id,workspace_id,category,days,enabled) values($1,$2,$3,'log',$4,$5)
 on conflict(organization_id,workspace_id,category) do update set days=excluded.days,enabled=excluded.enabled`, id(), s.org, s.ws, p.Days, p.Enabled)
			if e != nil {
				return nil, e
			}
		}
	case "hold":
		var held, exists bool
		if decode(r, object{"caseId": &target, "held": &held}) != nil || !valid(target) {
			return nil, problem(400)
		}
		if e := s.row("select exists(select from ticket_holds where ticket_id=$1 and released_at is null) from tickets where id=$1 for update", target).Scan(&exists); e != nil {
			return nil, e
		}
		if exists == held {
			return nil, problem(409)
		}
		if held {
			_, e := s.Exec(s.Context, "insert into ticket_holds(id,organization_id,workspace_id,ticket_id,reason) values($1,$2,$3,$4,'retention')", id(), s.org, s.ws, target)
			if e != nil {
				return nil, e
			}

		} else {
			tag, e := s.Exec(s.Context, "update ticket_holds set released_at=clock_timestamp() where ticket_id=$1 and released_at is null and reason='retention'", target)
			if e != nil {
				return nil, e
			}
			if tag.RowsAffected() != 1 {
				return nil, problem(409)
			}
			s.action = "release"
		}
	default:
		var token string
		fields := object{}
		if s.action == "execute" {
			fields["previewId"] = &token
		}
		if decode(r, fields) != nil {
			return nil, problem(400)
		}
		return s.cleanup(token)
	}
	return object{"ok": true}, s.audit(s.action, target, "")
}

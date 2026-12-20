package retention

import (
	"encoding/json"
	"time"
)

func (s *request) audit(action, target, snapshot string) error {
	_, e := s.Exec(s.Context, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,before_digest,after_digest,outcome)
 values($1,$2,$3,$4,$5,$6,$7,nullif($8,''),nullif($9,''),'success')`, id(), s.org, s.ws, s.actor.UserID, "retention."+action, target, s.trace, s.key, snapshot)
	return e
}

// Lock mutable eligibility inputs until both the purge and its audit commit.
// Keep successful results, unresolved work and evidence needed for reconciliation.
const candidates = `select a.id::text,t.id::text,octet_length(a.output::text),a.row_version,j.row_version,t.row_version,w.row_version
 from agent_attempts a join agent_tasks j on j.id=a.task_id
 join work_items w on w.id=j.work_id
 join ticket_versions v on v.id=j.input_version_id join tickets t on t.id=v.ticket_id
 where a.state in ('failed','cancelled') and j.state in ('failed','cancelled','completed')
 and w.state in ('failed','cancelled','completed') and a.output is not null and a.receipt_id is null
 and a.ended_at<=clock_timestamp()-$1::int*interval '24 hours'
 and t.status='closed' and t.closed_at is not null and t.control!='reconciling'
 and not exists(select from ticket_holds h where h.ticket_id=t.id and h.released_at is null)
 order by a.id limit 500 for update of a,j,w,t`

func (s *request) cleanup(token string) (object, error) {
	p, e := s.settings()
	if e != nil {
		return nil, e
	}
	if s.action == "scheduled" && !p.Effective.Enabled {
		return nil, nil
	}
	if p.Effective.Days < 1 || p.Effective.Days > 3650 {
		return nil, problem(409)
	}
	rows, e := s.Query(s.Context, candidates, p.Effective.Days)
	if e != nil {
		return nil, e
	}
	items := []object{}
	versions := [][4]int64{}
	for rows.Next() {
		var attempt, ticket string
		var size int64
		var rev [4]int64
		if e = rows.Scan(&attempt, &ticket, &size, &rev[0], &rev[1], &rev[2], &rev[3]); e != nil {
			rows.Close()
			return nil, e
		}
		items = append(items, object{"id": attempt, "caseId": ticket, "category": "log", "bytes": size})
		versions = append(versions, rev)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	var holds string
	if e = s.row("select coalesce(string_agg(id::text||':'||row_version::text,',' order by id),'') from ticket_holds").Scan(&holds); e != nil {
		return nil, e
	}
	data, e := json.Marshal([]any{p, items, versions, holds, s.actor.CredentialID})
	if e != nil {
		return nil, e
	}
	snapshot := digest(string(data))
	result := object{"items": items}
	switch s.action {
	case "preview":
		token = random()
		var expires time.Time
		if e = s.row("select now()+interval '5 minutes'").Scan(&expires); e != nil {
			return nil, e
		}
		result["previewId"] = token
		result["expiresAt"] = expires.UTC()
		return result, s.audit("preview", digest(token), snapshot)
	case "execute":
		var ok bool
		e = s.row(`select exists(select from audit_logs where workspace_id=$1 and actor_ref=$2 and action='retention.preview'
 and target_ref=$3 and after_digest=$4 and created_at+interval '5 minutes'>clock_timestamp())
 and not exists(select from audit_logs where workspace_id=$1 and action='retention.execute' and target_ref=$3)`, s.ws, s.actor.UserID, digest(token), snapshot).Scan(&ok)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, problem(409)
		}
	case "scheduled":
		token = s.trace
	default:
		return nil, problem(403)
	}
	for _, item := range items {
		tag, e := s.Exec(s.Context, "update agent_attempts set output=null where id=$1 and output is not null", item["id"])
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() != 1 {
			return nil, problem(409)
		}
		if e = s.audit("purge", item["id"].(string), snapshot); e != nil {
			return nil, e
		}
	}
	return result, s.audit(s.action, digest(token), snapshot)
}

package template

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type version struct {
	ID       string   `json:"templateId"`
	Name     string   `json:"name"`
	Version  int      `json:"version"`
	Defaults Defaults `json:"defaults"`
}

const selectVersion = "select id::text,name,version,defaults from workspace_templates where organization_id=$1"

func scan(row pgx.Row) (version, error) {
	var v version
	e := row.Scan(&v.ID, &v.Name, &v.Version, &v.Defaults)
	if e == nil && !v.Defaults.valid() {
		return version{}, badInput
	}
	return v, e
}

func (s *request) read(id string) (version, error) {
	return scan(s.QueryRow(s.Context, selectVersion+" and id=$2", s.org, id))
}

func (s *request) list(cursor string, limit int) (any, error) {
	rows, e := s.Query(s.Context, selectVersion+" and id::text>$2 order by id::text limit $3", s.org, cursor, limit+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []version{}
	var next any
	for rows.Next() {
		if len(items) == limit {
			next = items[limit-1].ID
			break
		}
		v, e := scan(rows)
		if e != nil {
			return nil, e
		}
		items = append(items, v)
	}
	return map[string]any{"items": items, "nextCursor": next}, rows.Err()
}

func (s *request) publish(body input, key string) (version, error) {
	const action = "POST.template"
	trace := hash(s.actor.UserID, s.org, s.ws, action, key)
	fingerprint := hash(body)
	var id, stored string
	e := s.QueryRow(s.Context, `select target_ref,request_digest from operation_receipts
 where actor_ref=$1 and action=$2 and operation_key=$3`, s.actor.UserID, action, trace).Scan(&id, &stored)
	if e == nil {
		if stored != fingerprint {
			return version{}, conflict
		}
		return s.read(id)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return version{}, e
	}
	v, e := scan(s.QueryRow(s.Context, `insert into workspace_templates(id,organization_id,name,version,defaults)
 values($1,$2,$3,(select coalesce(max(version),0)+1 from workspace_templates where organization_id=$2 and name=$3),$4)
 returning id::text,name,version,defaults`, newID(), s.org, body.Name, body.Defaults))
	if e != nil {
		return version{}, e
	}
	op := newID()
	_, e = s.Exec(s.Context, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,action,target_ref,operation_key,request_digest,state)
 values($1,$2,$3,$4,$5,$6,$7,$8,'recorded')`, op, s.org, s.ws, s.actor.UserID, action, v.ID, trace, fingerprint)
	if e != nil {
		return version{}, e
	}
	_, e = s.Exec(s.Context, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,after_digest,outcome)
 values($1,$2,$3,$4,$5,$6,$7,$8,'recorded')`, op, s.org, s.ws, s.actor.UserID, action, v.ID, trace, fingerprint)
	return v, e
}

// Apply stores the full creation snapshot in the new workspace's RLS scope.
// V1 policies only models runtime limits, and applying defaults grants no
// execution privileges. The workspace ID makes this a single creation receipt.
func Apply(ctx context.Context, tx pgx.Tx, org, ws, user, id string) error {
	v, e := scan(tx.QueryRow(ctx, selectVersion+" and id=$2", org, id))
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,action,target_ref,operation_key,request_digest,state,result)
 values($1,$2,$1,$3,'apply.template',$4,$5,$6,'recorded',$7)`, ws, org, user, id, hash("apply.template", ws), hash(id, v.Defaults), v.Defaults)
	return e
}

func Snapshot(ctx context.Context, tx pgx.Tx, ws string) (string, Defaults, error) {
	var id, fingerprint string
	var d Defaults
	e := tx.QueryRow(ctx, `select target_ref,result,request_digest from operation_receipts where workspace_id=$1 and id=$1 and action='apply.template'`, ws).Scan(&id, &d, &fingerprint)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", Defaults{}, nil
	}
	if e == nil && (!d.valid() || fingerprint != hash(id, d)) {
		return "", Defaults{}, errors.New("invalid template snapshot")
	}
	return id, d, e
}

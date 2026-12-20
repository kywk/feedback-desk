package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type member struct {
	id, name, kind string
	version        int64
	roles          []string
}

func membership(ctx context.Context, tx pgx.Tx, user, workspace string) (member, error) {
	var m member
	e := tx.QueryRow(ctx, `select wm.id,u.display_name,u.kind,u.row_version
 from workspace_members wm join organization_members om on om.id=wm.member_id
 join users u on u.id=om.user_id join organizations o on o.id=om.organization_id
 join workspaces w on w.id=wm.workspace_id
 where u.id=$1 and w.id=$2 and u.disabled_at is null and o.state='active' and w.state='active'
 and om.state='active' and wm.state='active' for share`, user, workspace).Scan(&m.id, &m.name, &m.kind, &m.version)
	if e != nil {
		return m, e
	}
	rows, e := tx.Query(ctx, "select role from member_roles where member_id=$1", m.id)
	if e != nil {
		return m, e
	}
	m.roles, e = pgx.CollectRows(rows, pgx.RowTo[string])
	return m, e
}

func (m member) admin() bool { return slices.Contains(m.roles, "admin") && m.kind == "human" }

func (m member) allowed(kind string, scopes []string) []string {
	write := m.admin() || slices.Contains(m.roles, "developer") || slices.Contains(m.roles, "reporter")
	var out []string
	for _, s := range scopes {
		if kind == "inspection" {
			if s == "inspection:write" && (m.admin() || slices.Contains(m.roles, "developer")) {
				out = append(out, s)
			}
		} else if s == "tickets:read" && len(m.roles) > 0 || s == "tickets:write" && write {
			out = append(out, s)
		}
	}
	return out
}

// Only organizations are global. Probe the requested workspace under each
// transaction-local tenant scope without exposing a tenant directory.
func (q *request) resolve(user, w string) (string, member, error) {
	rows, e := q.tx.Query(q, "select id::text from organizations where state='active'")
	if e != nil {
		return "", member{}, e
	}
	orgs, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return "", member{}, e
	}
	for _, o := range orgs {
		if e = scope(q, q.tx, user, o, w); e != nil {
			return "", member{}, e
		}
		m, e := membership(q, q.tx, user, w)
		if errors.Is(e, pgx.ErrNoRows) {
			continue
		}
		if e == nil && len(m.roles) == 0 {
			e = status(403)
		}
		return o, m, e
	}
	return "", member{}, status(404)
}

func tokens(q *request) (object, error) {
	p, e := authenticate(q, q.tx, q.r)
	if e != nil {
		return nil, e
	}
	if p.Kind != "session" {
		return nil, status(403)
	}
	w, t := strings.ToLower(q.r.PathValue("workspaceId")), strings.ToLower(q.r.PathValue("tokenId"))
	if !valid(w) || t != "" && !valid(t) {
		return nil, status(400)
	}
	// V1 permits DELETE but not UPDATE on member_roles, so row locks
	// are unavailable. Serialize role changes only for token mutations.
	if q.r.Method == "POST" || q.r.Method == "DELETE" {
		if _, e = q.tx.Exec(q, "lock table member_roles in share mode"); e != nil {
			return nil, e
		}
	}
	o, m, e := q.resolve(p.UserID, w)
	if e != nil {
		return nil, e
	}
	if q.r.Method == "POST" {
		return q.issueToken(p.UserID, o, w, m)
	}
	query := q.r.URL.Query()
	limit := 50
	cursor := "00000000-0000-0000-0000-000000000000"
	if query.Has("limit") {
		limit, e = strconv.Atoi(query.Get("limit"))
		if e != nil || limit < 1 || limit > 100 {
			return nil, status(400)
		}
	}
	if query.Has("cursor") {
		b, _ := enc.DecodeString(query.Get("cursor"))
		cursor = string(b)
		if !valid(cursor) {
			return nil, status(400)
		}
	}
	sql := `select t.id,t.kind,t.scopes,t.expires_at,t.revoked_at,t.row_version,u.id
 from api_tokens t join workspace_members wm on wm.id=t.member_id
 join organization_members om on om.id=wm.member_id join users u on u.id=om.user_id
 where (u.id=$1 or ($2 and u.kind='service' and t.kind='service')) and t.id>$3 and ($4::uuid is null or t.id=$4)
 order by t.id limit $5`
	if q.r.Method == "DELETE" {
		sql += " for update of t"
	}
	var target any
	if t != "" {
		target = t
	}
	rows, e := q.tx.Query(q, sql, p.UserID, m.admin(), cursor, target, limit+1)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []object{}
	var version int64
	var revoked *time.Time
	for rows.Next() {
		var tid, kind, user string
		var scopes []string
		var expires time.Time
		if e = rows.Scan(&tid, &kind, &scopes, &expires, &revoked, &version, &user); e != nil {
			return nil, e
		}
		item := object{"tokenId": tid, "kind": kind, "userId": user, "workspaceId": w, "expiresAt": expires, "scopes": scopes}
		if revoked != nil {
			item["revokedAt"] = *revoked
		}
		items = append(items, item)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	if t == "" {
		var next any
		if len(items) > limit {
			items = items[:limit]
			next = enc.EncodeToString([]byte(items[limit-1]["tokenId"].(string)))
		}
		return object{"items": items, "nextCursor": next}, nil
	}
	if len(items) == 0 {
		return nil, status(404)
	}
	tag := fmt.Sprintf("\"%s-%d\"", t, version)
	if q.r.Method != "DELETE" {
		q.w.Header().Set("ETag", tag)
		return items[0], nil
	}
	if e = q.match(tag); e != nil {
		return nil, e
	}
	if revoked != nil {
		return nil, status(409)
	}
	if _, e = q.tx.Exec(q, "update api_tokens set revoked_at=clock_timestamp() where id=$1", t); e != nil {
		return nil, e
	}
	op := id()
	return receipt(t, op), q.tokenAudit(o, w, p.UserID, "revokeToken", t, op)
}

func (q *request) tokenAudit(o, w, user, action, t, op string) error {
	_, e := q.tx.Exec(q, `insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 values($1,$2,$3,$4,$5,$6,$7,'recorded')`, id(), o, w, user, action, t, op)
	return e
}

func (q *request) issueToken(actor, o, w string, m member) (object, error) {
	var in struct {
		UserID, Kind string
		Scopes       []string
		ExpiresAt    time.Time
	}
	if q.read(&in, "userId", "kind", "scopes", "expiresAt") != nil || !valid(in.UserID) || len(in.Scopes) == 0 {
		return nil, status(400)
	}
	user := strings.ToLower(in.UserID)
	switch in.Kind {
	case "api", "cli", "inspection":
		if user != actor {
			return nil, status(403)
		}
	case "service":
		if !m.admin() {
			return nil, status(403)
		}
		var e error
		m, e = membership(q, q.tx, user, w)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil, status(404)
		}
		if e != nil {
			return nil, e
		}
		if m.kind != "service" {
			return nil, status(403)
		}
	default:
		return nil, status(400)
	}
	for i, s := range in.Scopes {
		if slices.Contains(in.Scopes[:i], s) || in.Kind == "inspection" && s != "inspection:write" || in.Kind != "inspection" && s != "tickets:read" && s != "tickets:write" {
			return nil, status(400)
		}
	}
	if len(m.allowed(in.Kind, in.Scopes)) != len(in.Scopes) {
		return nil, status(403)
	}
	t, op := id(), id()
	body, _ := json.Marshal(in)
	_, e := q.tx.Exec(q, `insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state,external_ref)
 values($1,$2,$3,$4,$5,'issueToken',$6,$7,'recorded',$8)`, op, o, w, actor, digest("issueToken:"+user+":"+q.key), user, digest(string(body)), t)
	if e != nil {
		return nil, e
	}
	raw := strings.Join([]string{o, w, user, secret()}, ".")
	var expires time.Time
	e = q.tx.QueryRow(q, `insert into api_tokens(id,organization_id,workspace_id,member_id,kind,digest,scopes,expires_at)
 select $1,$2,$3,$4,$5,$6,$7,$8 where $8::timestamptz>clock_timestamp() returning expires_at`, t, o, w, m.id, in.Kind, digest(raw), in.Scopes, in.ExpiresAt).Scan(&expires)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, status(422)
	}
	if e != nil {
		return nil, e
	}
	meta := object{"tokenId": t, "workspaceId": w, "userId": user, "kind": in.Kind, "scopes": in.Scopes, "expiresAt": expires}
	return object{"metadata": meta, "accessToken": raw}, q.tokenAudit(o, w, actor, "issueToken", t, op)
}

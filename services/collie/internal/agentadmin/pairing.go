package agentadmin

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"collie/internal/agent"
	"collie/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const external = ` from agent_definitions d join ai_providers p on p.id=d.provider_id
 join connection_grants g on g.id=p.grant_id join connections c on c.id=g.connection_id
 join workspaces w on w.id=d.workspace_id join organizations o on o.id=w.organization_id
 where (c.private_workspace_id is null or c.private_workspace_id=p.workspace_id) and p.enabled and p.kind='external' and c.enabled and c.kind in ('bridge','mcp') and c.kind=p.endpoint_mode
 and g.revoked_at is null and 'invoke'=any(g.actions) and w.state='active' and o.state='active'
 and d.id=$1 for share of p,g,c,w,o`

func (s *request) issue(instance string, v registration) (string, error) {
	var ok bool
	if e := s.row("select true"+external, s.target).Scan(&ok); e != nil {
		return "", e
	}
	if s.match != tag(1) {
		return "", problem(412)
	}
	_, e := s.Exec(s.Context, `insert into agent_instances(id,organization_id,workspace_id,definition_id,name,max_parallel) values($1,$2,$3,$4,$5,$6)`, instance, s.org, s.ws, s.target, v.Name, v.Concurrency)
	if e != nil {
		return "", e
	}
	code := s.org + "." + s.ws + "." + s.actor.UserID + "." + random()
	// Bind the exchange to this instance and separate it from MCP task_pair.
	_, e = s.Exec(s.Context, `insert into pairing_codes(id,organization_id,workspace_id,instance_id,digest) values($1,$2,$3,$4,$5)`, id(), s.org, s.ws, instance, "admin:"+digest(code+"."+instance))
	return code, e
}

func (s *request) exchange(r *http.Request, pool *pgxpool.Pool) error {
	var code, instance string
	if e := decode(r, object{"code": &code, "instanceRef": &instance}); e != nil {
		return e
	}
	parts := strings.Split(code, ".")
	if len(parts) != 4 || !valid(parts[0]) || !valid(parts[1]) || !valid(parts[2]) || len(parts[3]) != 64 || !valid(instance) {
		return problem(401)
	}
	s.org, s.ws, s.actor.UserID = parts[0], parts[1], parts[2]
	tx, e := pool.Begin(s.Context)
	if e != nil {
		return e
	}
	defer tx.Rollback(s.Context)
	s.Tx = tx
	if e = s.scope(); e != nil {
		return e
	}
	// Routing hints confer no access. Only the bound digest can select a row.
	var def string
	var ok bool
	hash := "admin:" + digest(code+"."+instance)
	e = s.row(`select a.definition_id::text from pairing_codes pc join agent_instances a on a.id=pc.instance_id
 where pc.digest=$1 and pc.instance_id=$2 and pc.used_at is null and pc.expires_at>clock_timestamp()
 and a.revoked_at is null and a.credential_hash is null and current_user='collie_app'
 and session_user=current_user and row_security_active('pairing_codes') for update of a`, hash, instance).Scan(&def)
	if e == nil {
		e = s.row("select true"+external, def).Scan(&ok)
	}
	if e == nil {
		e = s.row(`select true from users u join organization_members m on m.user_id=u.id
 join workspace_members w on w.member_id=m.id join member_roles r on r.member_id=w.id
 where u.id=$1 and u.kind='human' and u.disabled_at is null and m.state='active' and w.state='active'
 and r.role='admin' for share of u,m,w`, s.actor.UserID).Scan(&ok)
	}
	if e == nil {
		e = s.row(`update pairing_codes set used_at=clock_timestamp() where instance_id=$1 and digest=$2 and used_at is null and expires_at>clock_timestamp() returning true`, instance, hash).Scan(&ok)
	}
	// The database trigger checks expiry again after acquiring its lock.
	var db *pgconn.PgError
	if errors.Is(e, pgx.ErrNoRows) || errors.As(e, &db) && db.Code == "23514" {
		return problem(401)
	}
	if e != nil {
		return e
	}
	token := random()
	if _, e = s.Exec(s.Context, "update agent_instances set credential_hash=$1 where id=$2", digest(token), instance); e != nil {
		return e
	}
	if e = s.audit(instance, instance); e != nil {
		return e
	}
	s.result = object{"credential": token}
	return tx.Commit(s.Context)
}

// This authority is private to RevokeInstance. No dispatch or result grants.
type revocation struct{ *request }

func (a revocation) Verify(context.Context, pgx.Tx, agent.Task, agent.Event) error {
	return agent.ErrDenied
}
func (a revocation) Authorize(ctx context.Context, tx pgx.Tx, scope platform.Scope, t agent.Task, event agent.Event) (agent.Grant, error) {
	var deny agent.Grant
	if event.Action != "revoke" || event.Instance != a.target {
		return deny, agent.ErrDenied
	}
	a.Tx = tx
	if e := a.admin(); e != nil {
		return deny, e
	}
	var ok bool
	if e := a.row("select true from agent_instances where id=$1 for update", a.target).Scan(&ok); e != nil {
		return deny, e
	}
	if e := a.read(); e != nil {
		return deny, e
	}
	if a.match == "" {
		return deny, problem(428)
	}
	if a.match != a.etag {
		return deny, problem(412)
	}
	if a.result["state"] == "revoked" {
		return deny, problem(409)
	}
	if e := a.audit(a.actor.UserID, a.target); e != nil {
		return deny, e
	}
	a.etag = ""
	a.result = object{"resourceId": a.target}
	return agent.Grant{Workspace: true, Revoke: true}, nil
}

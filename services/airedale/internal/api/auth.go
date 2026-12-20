package api

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerAuth(add routes) {
	add("POST /api/v1/auth/local", "login", login)
	add("GET /api/v1/auth/session", "readSession", session)
	add("DELETE /api/v1/auth/session", "logout", session)
	add("POST "+workspace+"/public/sessions", "startPublicReport", startPublic)
}

func token() string { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func passwordHash(password, salt string) string {
	key, e := pbkdf2.Key(sha256.New, password, []byte(salt), 600000, 32)
	check(e)
	return "pbkdf2-sha256$600000$" + salt + "$" + hex.EncodeToString(key)
}

// Bootstrap is deliberately unavailable over HTTP. The operator provides
// the first administrator and optional initial organization members via stdin.
type Account struct {
	Login, Password, DisplayName string
	Service                      bool
}
type Setup struct {
	Organization, Project, Slug, KeyPrefix string
	PublicReporting                        bool
	Admin                                  Account
	Members                                []Account
}

func Bootstrap(ctx context.Context, p *pgxpool.Pool, s Setup) (object, error) {
	actor, err := operator(ctx, p)
	if err != nil {
		return nil, refuse(ctx, p, actor, "bootstrap")
	}
	result, err := bootstrap(ctx, p, s, actor)
	if err != nil {
		return nil, refuse(ctx, p, actor, "bootstrap")
	}
	return result, nil
}

func bootstrap(ctx context.Context, p *pgxpool.Pool, s Setup, actor string) (object, error) {
	q := &request{ctx: ctx, trace: id(), receipt: id(), user: id(), ws: id(), org: id(), op: "bootstrap", kind: "session"}
	err := transaction(q, p, func() {
		q.exec("SELECT pg_advisory_xact_lock(30601)")
		var empty bool
		check(q.row("SELECT NOT EXISTS(SELECT FROM users) AND NOT EXISTS(SELECT FROM organizations)").Scan(&empty))
		require(empty, 409)
		q.scope(q.user)
		q.exec("INSERT INTO organizations(id,slug,name,state) VALUES($1,$2,$3,'active')", q.org, s.Slug, s.Organization)
		q.input = object{"name": s.Project, "slug": s.Slug, "publicReporting": s.PublicReporting, "keyPrefix": s.KeyPrefix, "state": "active"}
		q.insertProject()
		members := []string{}
		for i, a := range append([]Account{s.Admin}, s.Members...) {
			user, om, role, access := id(), id(), "member", "reporter"
			if i == 0 {
				user = q.user
				role = "organization_admin"
				access = "workspace_admin"
				require(!a.Service, 422)
			}
			if a.Service {
				require(a.Login == "" && a.Password == "", 422)
				q.exec("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'service',$2,false)", user, a.DisplayName)
			} else {
				require(strings.TrimSpace(a.Login) != "" && len(a.Password) <= 4096 && len(a.Password) >= 12 && strings.TrimSpace(a.Password) != "", 422)
				q.exec("INSERT INTO users(id,kind,display_name,login,password_hash,platform_admin) VALUES($1,'human',$2,$3,$4,$5)", user, a.DisplayName, a.Login, passwordHash(a.Password, token()), i == 0)
			}
			q.exec("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,$4,'active')", om, q.org, user, role)
			q.addMember(om, access)
			members = append(members, om)
		}
		q.systemAudit(actor, q.user)
		q.output = object{"workspaceId": q.ws, "organizationId": q.org, "memberIds": members}
	})
	return q.output, err
}

func (q *request) systemAudit(actor, target string) {
	q.exec("INSERT INTO system_audit(id,actor_ref,action,target_ref,trace_id,outcome) VALUES($1,$2,$3,$4,$5,'recorded')", q.receipt, actor, q.op, target, q.trace)
}

func login(q *request) {
	fields(q.input, "login password", "")
	var encoded string
	err := q.row("SELECT id,password_hash FROM users WHERE login=$1 AND disabled_at IS NULL AND kind='human'", q.input["login"]).Scan(&q.user, &encoded)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	parts := strings.Split(encoded, "$")
	salt := "unknown"
	if len(parts) == 4 {
		salt = parts[2]
	}
	require(subtle.ConstantTimeCompare([]byte(encoded), []byte(passwordHash(q.input["password"].(string), salt))) == 1, 401)
	check(q.row("SELECT id FROM users WHERE id=$1 AND disabled_at IS NULL AND password_hash=$2 FOR UPDATE", q.user, encoded).Scan(&q.user))
	key := hash(q.user, q.key)
	var used bool
	check(q.row("SELECT EXISTS(SELECT FROM system_audit WHERE actor_ref=$1 AND action='login' AND target_ref=$2)", q.user, key).Scan(&used))
	require(!used, 409)
	raw := token()
	var expires time.Time
	check(q.row("INSERT INTO credentials(id,user_id,kind,digest,expires_at) VALUES($1,$2,'session',$3,now()+interval '12 hours') RETURNING expires_at", id(), q.user, digest(raw)).Scan(&expires))
	q.systemAudit(q.user, key)
	q.output = object{"accessToken": raw, "expiresAt": expires}
}

func (q *request) bearer() {
	raw, ok := strings.CutPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	require(ok && len(raw) == 64, 401)
	q.secret = digest(raw)
}

func (q *request) authenticate() {
	q.bearer()
	lock := " FOR SHARE OF c,u"
	if q.op == "logout" {
		lock = " FOR UPDATE OF c FOR SHARE OF u"
	}
	var name string
	var expires time.Time
	err := q.row(`SELECT c.id,u.id,u.display_name,c.expires_at FROM credentials c JOIN users u ON u.id=c.user_id
 WHERE c.digest=$1 AND c.kind='session' AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp() AND u.disabled_at IS NULL`+lock, q.secret).Scan(&q.session, &q.user, &name, &expires)
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	q.kind = "session"
	q.actor = q.user
	if q.op == "readSession" || q.op == "logout" {
		q.output = object{"userId": q.user, "displayName": name, "expiresAt": expires}
		q.tag(q.session, q.output)
	}
}

func session(q *request) {
	q.authenticate()
	if q.op == "logout" {
		q.precondition()
		q.exec("UPDATE credentials SET revoked_at=now() WHERE id=$1", q.session)
		q.systemAudit(q.user, q.session)
		q.record(q.session)
	}
}

// V1 has no global workspace index visible outside RLS. Probe trusted
// organization IDs only, then rebind to the verified user before business SQL.
func (q *request) scope(user string) {
	q.exec("SELECT set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true),set_config('app.route_id','',true)", q.org, q.ws, user)
}

func (q *request) organizations() []string {
	return collect[string](q, "SELECT id::text FROM organizations WHERE state='active' ORDER BY id FOR SHARE")
}

func (q *request) locate() (state string, public bool) {
	principal := id()
	if q.user != "" {
		principal = q.user
	}
	lock := " FOR SHARE"
	if q.r.Method != "GET" {
		lock = " FOR UPDATE"
	}
	for _, q.org = range q.organizations() {
		q.scope(principal)
		err := q.row("SELECT state,public_reporting FROM workspaces WHERE id=$1"+lock, q.ws).Scan(&state, &public)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		check(err)
		return
	}
	require(false, 404)
	return
}

func (q *request) admin() bool { return slices.Contains(q.roles, "workspace_admin") }

func (q *request) team() bool {
	return q.kind != "service" && slices.ContainsFunc(q.roles, func(r string) bool { return r != "reporter" })
}

func (q *request) editor() bool { return q.admin() || slices.Contains(q.roles, "developer") }

func (q *request) membership() bool {
	err := q.row(`SELECT w.id,ARRAY(SELECT role FROM member_roles WHERE member_id=w.id ORDER BY role)
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.id=$1 AND u.disabled_at IS NULL AND o.state='active' AND w.state='active' FOR SHARE OF o,u`, q.user).Scan(&q.member, &q.roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	check(err)
	return len(q.roles) > 0
}

// Extend explicitly for T07/T08 single-ticket operations only.
func ticketAccess(op string) bool {
	switch op {
	case "acceptTicket", "listAcceptances", "readTicket", "listMessages", "postMessage", "editMessage", "withdrawMessage", "markRead", "listAttachments", "downloadAttachment":
		return true
	}
	return false
}

func (q *request) authorize(scope string) {
	if scope == "" {
		q.authenticate()
	} else {
		q.bearer()
	}
	state, public := q.locate()
	if scope != "" {
		require(state == "active", 404)
		upload := scope == "attachments:write"
		if upload && public && q.publicSession(false) {
			return
		}
		if ticketAccess(q.op) || upload {
			var ref string
			err := q.row(`SELECT reporter_ref FROM reports WHERE ($1='' OR id::text=$1) AND reporter_token_hash=$2 AND deleted_at IS NULL AND created_at+interval '30 days'>clock_timestamp()`, q.r.PathValue("ticketId"), q.secret).Scan(&ref)
			if err == nil {
				q.kind = "ticket"
				q.actor = ref
				return
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				check(err)
			}
		}
		err := q.row(`SELECT o.user_id,t.kind,t.scopes FROM api_tokens t JOIN workspace_members w ON w.id=t.member_id JOIN organization_members o ON o.id=w.member_id
 JOIN users principal ON principal.id=o.user_id WHERE (t.kind='service')=(principal.kind='service') AND t.digest=$1 AND t.revoked_at IS NULL AND t.expires_at>clock_timestamp() FOR SHARE OF t`, q.secret).Scan(&q.user, &q.kind, &q.scopes)
		if errors.Is(err, pgx.ErrNoRows) {
			q.authenticate()
		} else {
			check(err)
			require(slices.Contains(q.scopes, scope), 403)
			q.actor = q.user
		}
		q.scope(q.user)
	}
	require(q.membership(), 404)
	if q.kind == "service" {
		require(slices.ContainsFunc(q.roles, func(role string) bool { return role != "reporter" }), 403)
		// Do not inherit team RLS access to drafts and internal notes.
		q.scope(id())
	}
	if state != "active" {
		require(q.admin() && (q.op == "readProject" || q.op == "updateProject"), 404)
	}
}

func startPublic(q *request) {
	state, public := q.locate()
	require(state == "active" && public, 404)
	host, _, _ := net.SplitHostPort(q.r.RemoteAddr)
	q.actor = "public:" + digest(host)
	if q.replay(q.ws) {
		return
	}
	var n int
	check(q.row(`INSERT INTO rate_limits(id,organization_id,workspace_id,subject_hash,action,window_start,count)
 VALUES($1,$2,$3,$4,$5,date_trunc('minute',now()),1)
 ON CONFLICT(organization_id,workspace_id,subject_hash,action,window_start) DO UPDATE SET count=rate_limits.count+1 RETURNING count`, id(), q.org, q.ws, q.actor, q.op).Scan(&n))
	require(n <= 20, 429)
	raw := token()
	var expires time.Time
	check(q.row("UPDATE operation_receipts SET external_ref=$1,checked_at=now()+interval '15 minutes' WHERE id=$2 RETURNING checked_at", digest(raw), q.receipt).Scan(&expires))
	q.output = object{"accessToken": raw, "expiresAt": expires}
	q.finish(true)
}

func (q *request) publicSession(consume bool) bool {
	if consume {
		q.bearer()
		state, public := q.locate()
		require(state == "active" && public, 404)
	}
	var lease string
	var consumed bool
	err := q.row(`SELECT id,state='accepted' FROM operation_receipts WHERE action='startPublicReport' AND external_ref=$1 AND checked_at>clock_timestamp() FOR UPDATE`, q.secret).Scan(&lease, &consumed)
	if !consume && errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	require(!consumed, 409)
	q.actor = "anonymous:" + lease
	q.kind = "public"
	if consume {
		q.exec("UPDATE operation_receipts SET state='accepted' WHERE id=$1", lease)
	}
	return true
}

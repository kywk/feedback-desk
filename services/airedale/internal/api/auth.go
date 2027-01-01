package api

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"airedale/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerAuth(add routes) {
	add("POST /api/v1/auth/local", "loginLocal", login)
	add("GET /api/v1/auth/session", "readSession", session)
	add("DELETE /api/v1/auth/session", "logout", session)
	add("POST /api/v1/auth/session/workspace", "switchWorkspace", switchWorkspace)
	add("GET /api/v1/me", "readPrincipal", session)
	add("POST /api/v1/auth/oidc/start", "startOidc", startOIDC)
	add("POST /api/v1/auth/oidc/callback", "finishOidc", finishOIDC)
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
		require(slugPattern.MatchString(s.Slug), 422)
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
	q.systemAuditChange(actor, target, nil)
}
func (q *request) systemAuditChange(actor, target string, change object) {
	q.exec("INSERT INTO system_audit(id,actor_ref,action,target_ref,trace_id,outcome,membership_change) VALUES($1,$2,$3,$4,$5,'recorded',$6)", q.receipt, actor, q.op, target, q.trace, change)
}

func login(q *request) {
	fields(q.input, "login password", "")
	require(len(q.input["password"].(string)) <= 4096, 401)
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
	q.issueSession()
}
func (q *request) issueSession() {
	q.scope(q.user)
	key := hash(q.user, q.key)
	var used bool
	check(q.row("SELECT EXISTS(SELECT FROM system_audit WHERE actor_ref=$1 AND action=$3 AND target_ref=$2)", q.user, key, q.op).Scan(&used))
	require(!used, 409)
	raw := token()
	var expires time.Time
	check(q.row("INSERT INTO credentials(id,user_id,kind,digest,expires_at) VALUES($1,$2,'session',$3,now()+interval '12 hours') RETURNING expires_at", id(), q.user, digest(raw)).Scan(&expires))
	q.systemAudit(q.user, key)
	q.output = object{"userId": q.user, "accessToken": raw, "expiresAt": expires}
}

func (q *request) bearer() {
	raw, ok := strings.CutPrefix(q.r.Header.Get("Authorization"), "Bearer ")
	require(ok && len(raw) == 64, 401)
	q.secret = digest(raw)
}

func (q *request) authenticate() {
	q.bearer()
	session, err := identity.Authenticate(q.ctx, q.tx, q.secret, q.op == "switchWorkspace" || q.op == "logout" || q.op == "revokeDevice")
	require(!errors.Is(err, pgx.ErrNoRows), 401)
	check(err)
	q.session, q.user, q.platformAdmin = session.ID, session.UserID, session.PlatformAdmin
	q.selectedOrg, q.selectedWS = session.OrganizationID, session.WorkspaceID
	q.kind = "session"
	q.actor = q.user
	deviceID := q.authenticateDevice()
	if q.op == "switchWorkspace" || q.op == "readPrincipal" || q.op == "readSession" || q.op == "logout" {
		q.output = object{"userId": q.user, "displayName": session.DisplayName, "kind": "human", "platformAdmin": q.platformAdmin}
		if q.v2 {
			q.output["deviceSessionId"] = deviceID
		}
		if q.selectedWS != "" {
			q.output["organizationId"] = q.selectedOrg
			q.output["workspaceId"] = q.selectedWS
		}
		q.tag(q.session, session.Version, q.output)
	}
}

func switchWorkspace(q *request) {
	fields(q.input, "workspaceId", "")
	q.authenticate()
	q.precondition()
	q.ws = strings.ToLower(q.input["workspaceId"].(string))
	require(uuid7.MatchString(q.ws), 400)
	q.enter()
	raw := token()
	var expires time.Time
	check(q.row(`WITH old AS (UPDATE credentials SET revoked_at=clock_timestamp() WHERE id=$1 AND revoked_at IS NULL AND expires_at>clock_timestamp() RETURNING user_id,expires_at,coalesce(device_session_id,id) AS root_id,client_type)
 INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id,created_at,device_session_id,client_type)
 SELECT $2,user_id,'session',$3,expires_at,$4,$5,clock_timestamp(),root_id,client_type FROM old RETURNING expires_at`, q.session, id(), digest(raw), q.org, q.ws).Scan(&expires))
	q.systemAudit(q.user, q.session)
	q.output = object{"accessToken": raw, "userId": q.user, "expiresAt": expires}
}
func session(q *request) {
	if q.op == "readPrincipal" && strings.Count(q.r.Header.Get("Authorization"), ".") == 3 {
		q.tokenPrincipal()
		return
	}
	q.authenticate()
	if q.op == "logout" {
		q.precondition()
		q.exec("UPDATE credentials SET revoked_at=now() WHERE id=$1", q.session)
		q.systemAudit(q.user, q.session)
		q.record(q.session)
	}
}

// All tenant settings are transaction local, including on pooled connections.
func (q *request) scope(user string) {
	// Requests are short. Compiling a plan costs more than running it.
	q.exec("SELECT set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true),set_config('app.route_id','',true),set_config('jit','off',true)", q.org, q.ws, user)
}

func (q *request) organizations() []string {
	return q.candidates("organization", "")
}

func (q *request) admin() bool { return slices.Contains(q.roles, "workspace_admin") }

func (q *request) team() bool {
	return q.kind != "service" && (slices.Contains(q.roles, "developer") || slices.Contains(q.roles, "reviewer") || slices.Contains(q.roles, "viewer"))
}

func (q *request) editor() bool { return q.kind != "service" && slices.Contains(q.roles, "developer") }

func (q *request) membership() bool {
	err := q.row(`SELECT w.id,ARRAY(SELECT role FROM member_roles WHERE member_id=w.id ORDER BY role)
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.id=$1 AND u.disabled_at IS NULL AND o.state='active' AND w.state='active' FOR SHARE OF w,o,u`, q.user).Scan(&q.member, &q.roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	check(err)
	return len(q.roles) > 0
}

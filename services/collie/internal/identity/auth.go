package identity

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Principal struct {
	UserID, OrganizationID, WorkspaceID, CredentialID, Kind string
	PlatformAdmin                                           bool
	Scopes                                                  []string
}
type subject struct {
	Principal
	name, kind  string
	version     int64
	userVersion int64
}

func Authenticate(r *http.Request, pool *pgxpool.Pool) (Principal, error) {
	ctx := r.Context()
	tx, e := begin(ctx, pool)
	if e != nil {
		return Principal{}, e
	}
	defer tx.Rollback(ctx)
	p, e := authenticate(ctx, tx, r)
	if e != nil {
		return Principal{}, e
	}
	return p.Principal, nil
}

func authenticate(ctx context.Context, tx pgx.Tx, r *http.Request) (subject, error) {
	var p subject
	a := strings.Fields(r.Header.Get("Authorization"))
	if len(r.Header.Values("Authorization")) != 1 || len(a) != 2 || !strings.EqualFold(a[0], "Bearer") {
		return p, status(401)
	}
	parts := strings.Split(a[1], ".")
	if len(parts) == 1 {
		p.Kind = "session"
		lock := " for share"
		if r.Method == "DELETE" && r.URL.Path == "/api/v1/auth/session" {
			lock = " for update of c for share of u"
		}
		e := tx.QueryRow(ctx, `select u.id,u.display_name,u.kind,u.platform_admin,u.row_version,c.id,c.row_version
 from credentials c join users u on u.id=c.user_id where c.kind='session' and c.digest=$1 and c.revoked_at is null and c.expires_at>clock_timestamp()
 and u.disabled_at is null and u.kind='human'`+lock, digest(a[1])).Scan(&p.UserID, &p.name, &p.kind, &p.PlatformAdmin, &p.userVersion, &p.CredentialID, &p.version)
		return p, e
	}
	// Routing hints are covered by the digest and checked against the actual member.
	if len(parts) != 4 || !valid(parts[0]) || !valid(parts[1]) || !valid(parts[2]) {
		return p, status(401)
	}
	p.OrganizationID, p.WorkspaceID, p.UserID = parts[0], parts[1], parts[2]
	if e := scope(ctx, tx, p.UserID, p.OrganizationID, p.WorkspaceID); e != nil {
		return p, e
	}
	var memberID string
	e := tx.QueryRow(ctx, `select id,kind,scopes,row_version,member_id from api_tokens where digest=$1 and revoked_at is null and expires_at>clock_timestamp() for share`, digest(a[1])).Scan(&p.CredentialID, &p.Kind, &p.Scopes, &p.version, &memberID)
	if e != nil {
		return p, e
	}
	m, e := membership(ctx, tx, p.UserID, p.WorkspaceID)
	if e != nil {
		return p, e
	}
	if m.id != memberID || (m.kind == "service") != (p.Kind == "service") {
		return p, status(401)
	}
	// Only authenticated routing hints may determine whether to hide the target.
	if w := r.PathValue("workspaceId"); w != "" && !strings.EqualFold(w, p.WorkspaceID) {
		return p, status(404)
	}
	if o := r.PathValue("organizationId"); o != "" && !strings.EqualFold(o, p.OrganizationID) {
		return p, status(404)
	}
	p.name, p.kind, p.userVersion = m.name, m.kind, m.version
	p.Scopes = m.allowed(p.Kind, p.Scopes)
	if len(p.Scopes) == 0 {
		return p, status(403)
	}
	return p, nil
}

func local(q *request) (object, error) {
	var in struct{ Login, Password string }
	if q.read(&in, "login", "password") != nil || blank(in.Login) || blank(in.Password) {
		return nil, status(400)
	}
	var u, h string
	e := q.tx.QueryRow(q, `select id,password_hash from users where login=$1 and kind='human' and disabled_at is null and password_hash is not null for share`, in.Login).Scan(&u, &h)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return nil, e
	}
	if !matches(in.Password, h) {
		return nil, status(401)
	}
	return q.issueSession(u, "local", q.browser())
}

func (q *request) browser() string {
	const name = "__Host-collie-browser"
	if c, e := q.r.Cookie(name); e == nil && len(c.Value) == 43 {
		return c.Value
	}
	// A lost first response has no cookie. A retry with the same high-entropy
	// operation key must still collide. This value never authenticates a user.
	v := digest("initial-browser:" + q.key)
	http.SetCookie(q.w, &http.Cookie{Name: name, Value: v, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	return v
}

// V1 has no global receipts. Serialize the hashed operation key and record it
// in the append-only system audit in the same transaction as the credential.
func (q *request) once(actor, action, target, partition string) error {
	trace := digest(actor + "\x00" + action + "\x00" + partition + "\x00" + q.key)
	if _, e := q.tx.Exec(q, "select pg_advisory_xact_lock(hashtextextended($1,0))", trace); e != nil {
		return e
	}
	var exists bool
	if e := q.tx.QueryRow(q, "select exists(select from system_audit where trace_id=$1)", trace).Scan(&exists); e != nil {
		return e
	}
	if exists {
		return status(409)
	}
	return audit(q, q.tx, actor, action, target, trace)
}

func (q *request) issueSession(u, action, partition string) (object, error) {
	token, c := secret(), id()
	if e := q.once(u, action, c, partition); e != nil {
		return nil, e
	}
	var expiry time.Time
	e := q.tx.QueryRow(q, `insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,clock_timestamp()+interval '8 hours') returning expires_at`, c, u, digest(token)).Scan(&expiry)
	return object{"userId": u, "expiresAt": expiry, "accessToken": token}, e
}

func me(q *request) (object, error) {
	p, e := authenticate(q, q.tx, q.r)
	if e != nil {
		return nil, e
	}
	if p.Kind != "session" && q.r.URL.Path != "/api/v1/me" {
		return nil, status(403)
	}
	tag := fmt.Sprintf("\"%s-%d-%d\"", p.CredentialID, p.version, p.userVersion)
	if q.r.Method != "DELETE" {
		q.w.Header().Set("ETag", tag)
		return object{"userId": p.UserID, "kind": p.kind, "displayName": p.name, "platformAdmin": p.PlatformAdmin}, nil
	}
	if e = q.match(tag); e != nil {
		return nil, e
	}
	if _, e = q.tx.Exec(q, "update credentials set revoked_at=clock_timestamp() where id=$1", p.CredentialID); e != nil {
		return nil, e
	}
	op := id()
	return receipt(p.CredentialID, op), audit(q, q.tx, p.UserID, "logout", p.CredentialID, op)
}

func receipt(resource, op string) object {
	return object{"resourceId": resource, "operationId": op, "state": "recorded"}
}

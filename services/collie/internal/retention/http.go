package retention

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"

	"collie/internal/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object map[string]any
type problem int

func (p problem) Error() string { return http.StatusText(int(p)) }

var codes = map[problem]string{400: "invalid_request", 403: "forbidden", 404: "not_found", 409: "conflict", 503: "unavailable"}

func id() string { return uuid.Must(uuid.NewV7()).String() }
func valid(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u.String() == s && u.Version() == 7 && u.Variant() == uuid.RFC4122
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func random() string         { var b [32]byte; rand.Read(b[:]); return fmt.Sprintf("%x", b) }

type request struct {
	context.Context
	pgx.Tx
	actor                       identity.Principal
	org, ws, action, key, trace string
	orgAdmin                    bool
}

// All request fields are scalar or string arrays. Match names exactly and
// reject duplicate keys before decoding values.
func decode(r *http.Request, fields map[string]any) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8192))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return problem(400)
	}
	for d.More() {
		k, e := d.Token()
		name, ok := k.(string)
		if e != nil || !ok || fields[name] == nil {
			return problem(400)
		}
		var raw json.RawMessage
		if d.Decode(&raw) != nil || string(raw) == "null" || json.Unmarshal(raw, fields[name]) != nil {
			return problem(400)
		}
		delete(fields, name)
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') || len(fields) != 0 {
		return problem(400)
	}
	if _, e := d.Token(); e != io.EOF {
		return problem(400)
	}
	return nil
}

func (s *request) scope() error {
	_, e := s.Exec(s.Context, `select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true),set_config('app.route_id','',true)`, s.org, s.ws, s.actor.UserID)
	return e
}
func (s *request) row(q string, args ...any) pgx.Row { return s.QueryRow(s.Context, q, args...) }
func (s *request) resolve() error {
	rows, e := s.Query(s.Context, "select id::text from organizations where state='active'")
	if e != nil {
		return e
	}
	ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	for _, org := range ids {
		s.org = org
		if e = s.scope(); e != nil {
			return e
		}
		var found bool
		if e = s.row("select exists(select from workspaces where id=$1 and organization_id=$2 and state='active')", s.ws, org).Scan(&found); e != nil {
			return e
		}
		if found {
			return nil
		}
	}
	return problem(404)
}

var keyPattern = regexp.MustCompile("^[!-~]{1,128}$")

func Register(m *http.ServeMux, pool *pgxpool.Pool) {
	const root = "/api/v1/workspaces/{workspaceId}/retention"
	for pattern, action := range map[string]string{
		"GET " + root:                          "read",
		"PUT " + root + "/policy":              "policy",
		"PUT " + root + "/organization-policy": "organization-policy",
		"PUT " + root + "/hold":                "hold",
		"POST " + root + "/preview":            "preview",
		"POST " + root + "/execute":            "execute",
	} {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			actor, err := identity.Authenticate(r, pool)
			if err != nil {
				identity.WriteError(w, err)
				return
			}
			s := request{Context: r.Context(), actor: actor, ws: r.PathValue("workspaceId"), action: action, trace: id()}
			result, err := s.run(pool, r)
			if err != nil {
				var p problem
				switch {
				case errors.As(err, &p):
				case errors.Is(err, pgx.ErrNoRows):
					p = 404
				default:
					p = 503
				}
				w.WriteHeader(int(p))
				result = object{"code": codes[p]}
			}
			json.NewEncoder(w).Encode(result)
		})
	}
}

func (s *request) run(pool *pgxpool.Pool, r *http.Request) (object, error) {
	if s.actor.Kind != "session" {
		return nil, problem(403)
	}
	if !valid(s.ws) {
		return nil, problem(404)
	}
	if s.action != "read" {
		k := r.Header.Get("Idempotency-Key")
		typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || typ != "application/json" || len(r.Header.Values("Idempotency-Key")) != 1 || !keyPattern.MatchString(k) {
			return nil, problem(400)
		}
		s.key = digest(k)
	}
	tx, e := pool.Begin(s.Context)
	if e != nil {
		return nil, e
	}
	s.Tx = tx
	defer tx.Rollback(s.Context)
	if e = s.resolve(); e != nil {
		return nil, e
	}
	if e = s.authorize(); e != nil {
		return nil, e
	}
	if s.action == "read" {
		return s.summary()
	}
	var replay bool
	if e = s.row("select exists(select from audit_logs where workspace_id=$1 and action like 'retention.%' and before_digest=$2)", s.ws, s.key).Scan(&replay); e != nil {
		return nil, e
	}
	if replay {
		return nil, problem(409)
	}
	result, e := s.change(r)
	if e != nil {
		return nil, e
	}
	if e = s.authorize(); e != nil {
		return nil, e
	}
	return result, tx.Commit(s.Context)
}

// Serialize preview consumption, holds and policy edits across replicas.
func (s *request) authorize() error {
	if _, e := s.Exec(s.Context, "select pg_advisory_xact_lock(hashtextextended($1,0))", "retention:"+s.org); e != nil {
		return e
	}
	var active bool
	if e := s.row("select true from organizations where id=$1 and state='active' for share", s.org).Scan(&active); e != nil {
		return e
	}
	var admin bool
	e := s.row(`select m.role='admin',exists(select from member_roles where member_id=w.id and role='admin')
 from users u join organization_members m on m.user_id=u.id and m.state='active'
 join workspace_members w on w.member_id=m.id and w.state='active'
 join workspaces ws on ws.id=w.workspace_id and ws.state='active'
 where u.id=$1 and u.kind='human' and u.disabled_at is null and ws.id=$2 and m.organization_id=$3 for share of u,m,w,ws`, s.actor.UserID, s.ws, s.org).Scan(&s.orgAdmin, &admin)
	if e != nil {
		return e
	}
	if !admin || (s.action == "organization-policy" && !s.orgAdmin) {
		return problem(403)
	}
	if s.action != "scheduled" {
		if e = s.row("select true from credentials where id=$1 and user_id=$2 and kind='session' and revoked_at is null and expires_at>clock_timestamp() for share", s.actor.CredentialID, s.actor.UserID).Scan(&active); e != nil {
			return e
		}
	}
	return nil
}

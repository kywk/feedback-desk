// Package template publishes immutable, organization-scoped policy versions.
package template

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"collie/internal/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type problem string

func (p problem) Error() string { return string(p) }

const (
	invalid      problem = "invalid_request"
	badInput     problem = "invalid_input"
	denied       problem = "forbidden"
	hidden       problem = "not_found"
	unauthorized problem = "unauthorized"
	conflict     problem = "idempotency_conflict"
)

var statuses = map[problem]int{invalid: 400, badInput: 422, denied: 403, hidden: 404, unauthorized: 401, conflict: 409, "unavailable": 503}
var idPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

func newID() string { return uuid.Must(uuid.NewV7()).String() }
func hash(values ...any) string {
	b, _ := json.Marshal(values)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func Register(mux *http.ServeMux, pool *pgxpool.Pool) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		actor, e := identity.Authenticate(r, pool)
		if e != nil {
			identity.WriteError(w, e)
			return
		}
		data, e := run(r, pool, actor)
		if e != nil {
			var p problem
			if errors.Is(e, pgx.ErrNoRows) {
				p = hidden
			} else if !errors.As(e, &p) {
				p = "unavailable"
			}
			code := statuses[p]
			w.WriteHeader(code)
			data = map[string]any{"code": p, "message": http.StatusText(code), "requestId": newID()}
		} else if r.PathValue("templateId") != "" {
			w.Header().Set("ETag", strconv.Quote(hash(data)))
		}
		json.NewEncoder(w).Encode(data)
	}
	const list = "GET /api/v1/organizations/{organizationId}/templates"
	mux.HandleFunc(list, handler)
	mux.HandleFunc(list+"/{templateId}", handler)
	mux.HandleFunc("POST /api/v1/workspaces/{workspaceId}/templates", handler)
}

type request struct {
	context.Context
	pgx.Tx
	actor   identity.Principal
	org, ws string
}

func run(r *http.Request, pool *pgxpool.Pool, actor identity.Principal) (any, error) {
	s := request{Context: r.Context(), actor: actor, org: strings.ToLower(r.PathValue("organizationId")), ws: strings.ToLower(r.PathValue("workspaceId"))}
	id := strings.ToLower(r.PathValue("templateId"))
	for _, v := range []string{s.org, s.ws, id} {
		if v != "" && !idPattern.MatchString(v) {
			return nil, invalid
		}
	}
	if actor.Kind != "session" {
		if s.org != "" && s.org != actor.OrganizationID || s.ws != "" && s.ws != actor.WorkspaceID {
			return nil, hidden
		}
		return nil, denied
	}
	var body input
	var e error
	key := r.Header.Get("Idempotency-Key")
	if s.ws != "" {
		if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(key) == "" {
			return nil, invalid
		}
		body, e = parse(r)
		if e != nil {
			return nil, e
		}
	}
	s.Tx, e = pool.Begin(s.Context)
	if e != nil {
		return nil, e
	}
	defer s.Rollback(context.Background())
	if e = s.authorize(); e != nil {
		return nil, e
	}
	var data any
	switch {
	case s.ws != "":
		data, e = s.publish(body, key)
	case id != "":
		data, e = s.read(id)
	default:
		q := r.URL.Query()
		limit := 50
		cursor := strings.ToLower(q.Get("cursor"))
		if q.Has("limit") {
			limit, e = strconv.Atoi(q.Get("limit"))
		}
		if e != nil || limit < 1 || limit > 100 || q.Has("cursor") && !idPattern.MatchString(cursor) {
			return nil, invalid
		}
		data, e = s.list(cursor, limit)
	}
	if e != nil {
		return nil, e
	}
	return data, s.Commit(s.Context)
}

func (s *request) scope(org, ws string) error {
	_, e := s.Exec(s.Context, `select set_config('app.user_id',$1,true),set_config('app.organization_id',$2,true),
 set_config('app.workspace_id',$3,true),set_config('app.route_id','',true)`, s.actor.UserID, org, ws)
	return e
}

func (s *request) ids(query string) ([]string, error) {
	rows, e := s.Query(s.Context, query)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *request) resolve() error {
	ids, e := s.ids("select id::text from organizations where state='active'")
	if e != nil {
		return e
	}
	for _, org := range ids {
		if e = s.scope(org, ""); e != nil {
			return e
		}
		var ok bool
		if e = s.QueryRow(s.Context, `select exists(select from workspaces where organization_id=$1 and id=$2 and state='active')`, org, s.ws).Scan(&ok); e != nil {
			return e
		}
		if ok {
			s.org = org
			return nil
		}
	}
	return hidden
}

// Use the same organization lock as workspace membership changes. Recheck the
// session after waiting for it, before looking up even a replayed receipt.
func (s *request) authorize() error {
	lock := " for share"
	if s.ws != "" {
		if e := s.resolve(); e != nil {
			return e
		}
		lock = " for update"
	}
	if e := s.scope(s.org, s.ws); e != nil {
		return e
	}
	var ok bool
	if e := s.QueryRow(s.Context, "select true from organizations where id=$1 and state='active'"+lock, s.org).Scan(&ok); e != nil {
		return e
	}
	if e := s.QueryRow(s.Context, `select true from credentials c join users u on c.user_id=u.id
 where c.id=$1 and u.id=$2 and c.kind='session' and c.revoked_at is null and c.expires_at>clock_timestamp()
 and u.kind='human' and u.disabled_at is null for share`, s.actor.CredentialID, s.actor.UserID).Scan(&ok); e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return unauthorized
		}
		return e
	}
	var member string
	var admin bool
	if e := s.QueryRow(s.Context, `select id::text,role='admin' from organization_members
 where organization_id=$1 and user_id=$2 and state='active' for share`, s.org, s.actor.UserID).Scan(&member, &admin); e != nil {
		return e
	}
	if s.ws != "" {
		if e := s.QueryRow(s.Context, "select true from workspaces where id=$1 and state='active' for share", s.ws).Scan(&ok); e != nil {
			return e
		}
		return s.workspaceAdmin(member)
	}
	if admin {
		return nil
	}
	ids, e := s.ids("select id::text from workspaces where state='active'")
	if e != nil {
		return e
	}
	for _, ws := range ids {
		if e = s.scope(s.org, ws); e != nil {
			return e
		}
		e = s.workspaceAdmin(member)
		if e == nil {
			return s.scope(s.org, "")
		}
		if !errors.Is(e, pgx.ErrNoRows) && e != denied {
			return e
		}
	}
	return denied
}

func (s *request) workspaceAdmin(member string) error {
	var admin bool
	e := s.QueryRow(s.Context, `select exists(select from member_roles where member_id=w.id and role='admin')
 from workspace_members w where w.member_id=$1 and w.state='active' for share`, member).Scan(&admin)
	if e != nil {
		return e
	}
	if !admin {
		return denied
	}
	return nil
}

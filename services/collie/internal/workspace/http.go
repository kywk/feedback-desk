// Package workspace implements Collie's session-only management endpoints.
// The V1 token scopes authorize tickets or inspection, never administration.
package workspace

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"collie/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object map[string]any
type problem string

func (p problem) Error() string { return string(p) }

const (
	invalid   problem = "invalid_request"
	badInput  problem = "invalid_input"
	denied    problem = "forbidden"
	hidden    problem = "not_found"
	conflict  problem = "conflict"
	lastAdmin problem = "last_admin"
)

var statuses = map[problem]int{invalid: 400, "unauthorized": 401, denied: 403, hidden: 404, conflict: 409, lastAdmin: 409, "already_bound": 409, "duplicate_slug": 409, "idempotency_conflict": 409, "stale_version": 412, badInput: 422, "unverified_identity": 422, "precondition_required": 428, "unavailable": 503}

func fail(w http.ResponseWriter, err error) {
	var p problem
	var dbErr *pgconn.PgError
	switch {
	case errors.As(err, &p):
	case errors.Is(err, pgx.ErrNoRows):
		p = hidden
	case errors.As(err, &dbErr) && dbErr.Code == "23505":
		p = conflict
		if strings.Contains(dbErr.ConstraintName, "slug") {
			p = "duplicate_slug"
		}
	default:
		p = "unavailable"
	}
	w.WriteHeader(statuses[p])
	json.NewEncoder(w).Encode(object{"code": p, "message": http.StatusText(statuses[p]), "requestId": uuid()})
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	binary.BigEndian.PutUint64(b[:8], uint64(time.Now().UnixMilli())<<16|uint64(b[6]&15)<<8|uint64(b[7]))
	b[6] |= 0x70
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
func digest(parts ...any) string {
	b, _ := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

var idPattern = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
var slugPattern = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

type request struct {
	ctx                           context.Context
	tx                            pgx.Tx
	actor                         identity.Principal
	resource, org, ws, id, member string
	orgAdmin, platformAdmin       bool
	roles                         []string
	fields                        map[string]string
	assigned                      []string
	limit                         int
	cursor, key, match            string
}

func (s *request) row(sql string, args ...any) pgx.Row { return s.tx.QueryRow(s.ctx, sql, args...) }
func (s *request) exec(sql string, args ...any) error {
	_, e := s.tx.Exec(s.ctx, sql, args...)
	return e
}

func Register(mux *http.ServeMux, pool *pgxpool.Pool) {
	register(mux, pool, identity.Authenticate)
}

func register(mux *http.ServeMux, pool *pgxpool.Pool, authenticate func(*http.Request, *pgxpool.Pool) (identity.Principal, error)) {
	const o = "/organizations/{organizationId}"
	const w = "/workspaces/{workspaceId}"
	route := func(path, resource, methods string) {
		for _, method := range strings.Fields(methods) {
			mux.HandleFunc(method+" /api/v1"+path, func(out http.ResponseWriter, r *http.Request) {
				out.Header().Set("Content-Type", "application/json")
				out.Header().Set("Cache-Control", "no-store")
				p, e := authenticate(r, pool)
				if e != nil {
					fail(out, problem("unauthorized"))
					return
				}
				s := request{ctx: r.Context(), actor: p, resource: resource, org: strings.ToLower(r.PathValue("organizationId")), ws: strings.ToLower(r.PathValue("workspaceId")), id: strings.ToLower(r.PathValue("userId") + r.PathValue("accountId"))}
				if resource == "org" {
					s.id = s.org
				}
				if resource == "workspace" {
					s.id = s.ws
				}
				data, tag, e := s.run(pool, r, method)
				if e != nil {
					fail(out, e)
					return
				}
				if tag != "" {
					out.Header().Set("ETag", tag)
				}
				json.NewEncoder(out).Encode(data)
			})
		}
	}
	route("/organizations", "org", "GET POST")
	route(o, "org", "GET PUT")
	route(o+"/users", "user", "POST")
	route(o+"/members", "orgMember", "GET")
	route(o+"/members/{userId}", "orgMember", "GET PUT DELETE")
	route(o+"/service-accounts", "service", "GET POST")
	route(o+"/service-accounts/{userId}", "service", "GET PUT")
	route(o+"/workspaces", "workspace", "GET POST")
	route(w, "workspace", "GET PUT")
	route(w+"/members", "member", "GET")
	route(w+"/members/{userId}", "member", "GET PUT DELETE")
	route(w+"/external-accounts", "external", "GET POST")
	route(w+"/external-accounts/{accountId}", "external", "GET DELETE")
}

func (s *request) run(pool *pgxpool.Pool, r *http.Request, method string) (object, string, error) {
	for _, v := range []string{s.org, s.ws, s.id} {
		if v != "" && !idPattern.MatchString(v) {
			return nil, "", invalid
		}
	}
	if s.actor.Kind != "session" {
		if s.org != "" && s.org != s.actor.OrganizationID || s.ws != "" && s.ws != s.actor.WorkspaceID {
			return nil, "", hidden
		}
		return nil, "", denied
	}
	if e := s.parse(r, method); e != nil {
		return nil, "", e
	}
	tx, e := pool.Begin(s.ctx)
	if e != nil {
		return nil, "", e
	}
	s.tx = tx
	defer tx.Rollback(context.Background())
	if e = s.authorize(method); e != nil {
		return nil, "", e
	}
	var data object
	var tag string
	if method == "GET" {
		if s.id == "" {
			data, e = s.list()
		} else {
			data, tag, e = s.read()
		}
	} else {
		data, e = s.write(method)
	}
	if e != nil {
		return nil, "", e
	}
	return data, tag, tx.Commit(s.ctx)
}

func (s *request) parse(r *http.Request, method string) error {
	if method == "GET" {
		q := r.URL.Query()
		s.limit = 50
		if q.Has("limit") {
			n, e := strconv.Atoi(q.Get("limit"))
			if e != nil || n < 1 || n > 100 {
				return invalid
			}
			s.limit = n
		}
		s.cursor = strings.ToLower(q.Get("cursor"))
		if q.Has("cursor") && !idPattern.MatchString(s.cursor) {
			return invalid
		}
		return nil
	}
	if method == "POST" {
		s.key = r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(s.key) == "" {
			return invalid
		}
	} else {
		s.match = r.Header.Get("If-Match")
		if s.match == "" {
			return problem("precondition_required")
		}
		if len(r.Header.Values("If-Match")) != 1 {
			return invalid
		}
		if method == "DELETE" {
			return nil
		}
	}
	schema := map[string]string{"org": "slug name", "workspace": "slug name", "orgMember": "role state", "member": "roles", "service": "displayName", "user": "login password displayName", "external": "connectionId externalUserId proof"}[s.resource]
	if method == "PUT" {
		switch s.resource {
		case "org", "workspace":
			schema = "name state"
		case "service":
			schema = "state"
		}
	}
	required := strings.Fields(schema)
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return invalid
	}
	s.fields = map[string]string{}
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if e != nil || !ok || s.fields[k] != "" {
			return invalid
		}
		if !slices.Contains(required, k) && !(method == "POST" && s.resource == "workspace" && k == "templateId") {
			return badInput
		}
		if k == "roles" {
			if d.Decode(&s.assigned) != nil || len(s.assigned) == 0 {
				return badInput
			}
			for i, v := range s.assigned {
				if !slices.Contains([]string{"workspace_admin", "developer", "reviewer", "viewer", "reporter"}, v) || slices.Contains(s.assigned[:i], v) {
					return badInput
				}
			}
			s.fields[k] = "set"
			continue
		}
		var v string
		if d.Decode(&v) != nil || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
			return badInput
		}
		switch k {
		case "slug":
			if !slugPattern.MatchString(v) {
				return badInput
			}
		case "role":
			if v != "member" && v != "organization_admin" {
				return badInput
			}
		case "state":
			if v != "active" && v != "disabled" {
				return badInput
			}
		case "connectionId", "templateId":
			if !idPattern.MatchString(v) {
				return badInput
			}
			v = strings.ToLower(v)
		}
		s.fields[k] = v
	}
	if _, e := d.Token(); e != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	for _, k := range required {
		if s.fields[k] == "" {
			return badInput
		}
	}
	return nil
}

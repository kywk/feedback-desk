// Package agentadmin persists workspace AI settings and plans authorized routes.
package agentadmin

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"collie/internal/agent"
	"collie/internal/identity"
	"collie/internal/platform"
	"collie/internal/source"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object map[string]any
type problem int

func (p problem) Error() string { return http.StatusText(int(p)) }

var codes = map[problem]string{400: "invalid_request", 401: "unauthorized", 403: "forbidden", 404: "not_found", 409: "conflict", 412: "stale_version", 422: "invalid_input", 428: "precondition_required", 503: "unavailable"}

func id() string { return uuid.Must(uuid.NewV7()).String() }
func valid(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u.String() == s && u.Version() == 7 && u.Variant() == uuid.RFC4122
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func random() string         { var b [32]byte; rand.Read(b[:]); return fmt.Sprintf("%x", b) }

type Services struct {
	Reader    source.Reader
	Discovery Discovery
	Trials    TrialRunner
}
type request struct {
	Services
	pool      *pgxpool.Pool
	scheduled bool
	conflict  bool
	input     ticketInput
	selection *choice
	context.Context
	pgx.Tx
	actor                                     identity.Principal
	org, ws, target, action, key, match, etag string
	result                                    object
}

// Register mounts session-only administration and a separate one-time exchange.
func Register(m *http.ServeMux, pool *pgxpool.Pool) { RegisterServices(m, pool, Services{}) }
func RegisterServices(m *http.ServeMux, pool *pgxpool.Pool, services Services) {
	const base = "/api/v1/workspaces/{workspaceId}/"
	for pattern, action := range map[string]string{
		"GET " + base + "agent-providers/{id}":          "providerView",
		"POST " + base + "agent-providers/{id}/binding": "binding",
		"POST " + base + "agent-providers/{id}/sync":    "sync",
		"GET " + base + "agent-providers/{id}/catalog":  "catalog",
		"POST " + base + "agent-rules":                  "save",
		"GET " + base + "agent-rules":                   "rules",
		"POST " + base + "agent-rules/activate":         "activate",
		"GET " + base + "tickets/{id}/agent-selection":  "selection",
		"POST " + base + "tickets/{id}/agent-selection": "selection",
		"POST " + base + "agent-trials":                 "trial",
		"GET " + base + "tasks/{id}/events":             "events",
		"GET " + base + "agent-usage":                   "usage",
		"GET " + base + "agent-audit":                   "audit",
		"POST " + base + "agent-providers":              "provider",
		"POST " + base + "agents":                       "define",
		"GET " + base + "agents":                        "list",
		"GET " + base + "agents/{id}":                   "definition",
		"POST " + base + "agents/{id}/pairings":         "pair",
		"GET " + base + "agent-instances/{id}":          "instance",
		"DELETE " + base + "agent-instances/{id}":       "revoke",
		"POST /api/v1/agent-pairings/exchange":          "exchange",
	} {
		m.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			s := &request{pool: pool, Services: services, Context: r.Context(), ws: r.PathValue("workspaceId"), target: r.PathValue("id"), action: action, match: r.Header.Get("If-Match")}
			if action != "exchange" {
				actor, err := identity.Authenticate(r, pool)
				if err != nil {
					identity.WriteError(w, err)
					return
				}
				s.actor = actor
			}
			err := s.run(r, pool)
			if err != nil {
				var p problem
				var db *pgconn.PgError
				switch {
				case errors.As(err, &p):
				case errors.Is(err, pgx.ErrNoRows):
					p = 404
				case errors.As(err, &db) && db.Code == "23505":
					p = 409
				default:
					p = 503
				}
				code := codes[p]
				if s.conflict {
					code = "idempotency_conflict"
				}
				w.WriteHeader(int(p))
				json.NewEncoder(w).Encode(object{"code": code, "message": p.Error(), "requestId": id()})
				return
			}
			if s.etag != "" {
				w.Header().Set("ETag", s.etag)
			}
			json.NewEncoder(w).Encode(s.result)
		})
	}
}

// Match field names exactly and
// reject duplicate keys before decoding values.
func decode(r *http.Request, fields map[string]any) error { return decodeOptional(r, fields) }
func decodeOptional(r *http.Request, fields map[string]any, optional ...string) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 262144))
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
	for _, k := range optional {
		delete(fields, k)
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') || len(fields) != 0 {
		return problem(400)
	}
	if _, e := d.Token(); e != io.EOF {
		return problem(400)
	}
	return nil
}

func (s *request) run(r *http.Request, pool *pgxpool.Pool) error {
	if s.action == "exchange" {
		return s.exchange(r, pool)
	}
	if s.actor.Kind != "session" {
		return problem(403)
	}
	if !valid(s.ws) || s.target != "" && !valid(s.target) {
		return problem(404)
	}
	if r.Method == "POST" {
		s.key = r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(s.key) == "" || len(s.key) > 200 {
			return problem(400)
		}
	}
	if len(r.Header.Values("If-Match")) > 1 {
		return problem(400)
	}
	tx, err := pool.Begin(s.Context)
	if err != nil {
		return err
	}
	defer func() { _ = s.Tx.Rollback(s.Context) }()
	s.Tx = tx
	if err = s.resolve(); err != nil {
		return err
	}
	if s.action == "revoke" {
		// Store owns the transaction, including the current authorization and audit.
		if err = tx.Rollback(s.Context); err != nil {
			return err
		}
		var scope platform.Scope
		if scope.OrganizationID.Scan(s.org) != nil || scope.WorkspaceID.Scan(s.ws) != nil || scope.UserID.Scan(s.actor.UserID) != nil {
			return problem(404)
		}
		return (agent.Store{DB: pool, Auth: revocation{s}}).RevokeInstance(s.Context, scope, s.target)
	}
	if err = s.admin(); err != nil {
		return err
	}
	switch s.action {
	case "providerView", "catalog", "binding", "sync", "rules", "save", "activate", "selection", "trial", "events", "usage", "audit":
		err = s.handle(r)
	default:
		if r.Method == "GET" {
			err = s.read()
		} else {
			err = s.create(r)
		}
	}
	if err != nil {
		return err
	}
	return s.Tx.Commit(s.Context)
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
func (s *request) admin() error {
	// Same organization lock as workspace membership edits, before checking roles.
	var ok bool
	if e := s.row("select true from organizations where id=$1 and state='active' for share", s.org).Scan(&ok); e != nil {
		return e
	}
	if s.scheduled {
		return s.row(`select true from users u join organization_members m on m.user_id=u.id and m.state='active'
 join workspace_members w on w.member_id=m.id and w.state='active'
 join workspaces ws on ws.id=w.workspace_id and ws.state='active'
 join member_roles r on r.member_id=w.id and r.role='admin'
 where u.id=$1 and u.disabled_at is null and ws.id=$2 and m.organization_id=$3 for share of u,m,w,ws`, s.actor.UserID, s.ws, s.org).Scan(&ok)
	}
	e := s.row(`select exists(select from member_roles where member_id=w.id and (role='admin' or ($5 and role in ('developer','reviewer'))))
 from credentials c join users u on u.id=c.user_id
 join organization_members m on m.user_id=u.id and m.state='active'
 join workspace_members w on w.member_id=m.id and w.state='active'
 join workspaces ws on ws.id=w.workspace_id and ws.state='active'
 where c.id=$1 and u.id=$2 and c.kind='session' and c.revoked_at is null and c.expires_at>clock_timestamp()
 and u.kind='human' and u.disabled_at is null and ws.id=$3 and m.organization_id=$4 for share of c,u,m,w,ws`, s.actor.CredentialID, s.actor.UserID, s.ws, s.org, s.action == "events" || s.action == "selection").Scan(&ok)
	if e != nil {
		return e
	}
	if !ok {
		return problem(403)
	}
	return nil
}

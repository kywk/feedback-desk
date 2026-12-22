package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"collie/internal/identity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type connectionRequest struct {
	request
	probe                  bool
	enabled                bool
	probeURL, probeOutcome string
	probeAI                bool
}

// RegisterConnections mounts session-only organization connections and workspace grants.
func RegisterConnections(mux *http.ServeMux, pool *pgxpool.Pool) {
	const c = "/api/v1/organizations/{organizationId}/connections"
	const g = "/api/v1/workspaces/{workspaceId}/connection-grants"
	for _, pattern := range []string{
		"GET " + c, "POST " + c,
		"GET " + c + "/{connectionId}", "PUT " + c + "/{connectionId}",
		"POST " + c + "/{connectionId}/probe",
		"GET " + g, "POST " + g,
		"GET " + g + "/{grantId}", "DELETE " + g + "/{grantId}",
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			p, e := identity.Authenticate(r, pool)
			if e != nil {
				identity.WriteError(w, e)
				return
			}
			s := connectionRequest{request: request{
				ctx: r.Context(), actor: p, resource: "connection",
				org: strings.ToLower(r.PathValue("organizationId")),
				ws:  strings.ToLower(r.PathValue("workspaceId")),
				id:  strings.ToLower(r.PathValue("connectionId") + r.PathValue("grantId")),
			}, probe: strings.HasSuffix(pattern, "/probe")}
			data, tag, e := s.handle(pool, r)
			if e != nil {
				var db *pgconn.PgError
				if errors.As(e, &db) && db.Code == "23503" {
					e = hidden
				}
				if e == problem("endpoint_denied") {
					w.WriteHeader(422)
					json.NewEncoder(w).Encode(object{"code": "endpoint_denied", "message": "Unprocessable Entity", "requestId": uuid()})
					return
				}
				fail(w, e)
				return
			}
			if tag != "" {
				w.Header().Set("ETag", tag)
			}
			json.NewEncoder(w).Encode(data)
		})
	}
}

func (s *connectionRequest) handle(pool *pgxpool.Pool, r *http.Request) (object, string, error) {
	for _, id := range []string{s.org, s.ws, s.id} {
		if id != "" && !idPattern.MatchString(id) {
			return nil, "", invalid
		}
	}
	if s.actor.Kind != "session" {
		if s.org != "" && s.org != s.actor.OrganizationID || s.ws != "" && s.ws != s.actor.WorkspaceID {
			return nil, "", hidden
		}
		return nil, "", denied
	}
	if e := s.input(r); e != nil {
		return nil, "", e
	}
	data, tag, err := s.transaction(pool, r.Method)
	if err != nil || s.probeURL == "" {
		return data, tag, err
	}
	// Release all locks and the pool slot before DNS, TLS or HTTP. The second
	// transaction repeats authorization, replay lookup and If-Match validation.
	s.probeOutcome = probeEndpoint(s.ctx, s.probeURL, probeTransport(s.probeAI))
	return s.transaction(pool, r.Method)
}

func (s *connectionRequest) transaction(pool *pgxpool.Pool, method string) (object, string, error) {
	tx, e := pool.Begin(s.ctx)
	if e != nil {
		return nil, "", e
	}
	defer tx.Rollback(context.Background())
	s.tx = tx
	// Organization admins need not be workspace members.
	if s.ws != "" {
		s.resource = "workspace"
	}
	if e = s.authorize(method); e != nil {
		return nil, "", e
	}
	if s.ws != "" {
		if !s.orgAdmin && (method != "GET" || !slices.Contains(s.roles, "workspace_admin")) {
			return nil, "", denied
		}
		var active bool
		lock := "for share"
		if method == "DELETE" {
			lock = "for update"
		}
		if e = s.row("select state='active' from workspaces where id=$1 "+lock, s.ws).Scan(&active); e != nil {
			return nil, "", e
		}
		if !active && method == "POST" {
			return nil, "", hidden
		}
	}
	var ok bool
	if e = s.row(`select true from credentials where id=$1 and user_id=$2 and kind='session' and revoked_at is null and expires_at>clock_timestamp() for share`, s.actor.CredentialID, s.actor.UserID).Scan(&ok); errors.Is(e, pgx.ErrNoRows) {
		return nil, "", problem("unauthorized")
	} else if e != nil {
		return nil, "", e
	}
	var data object
	var tag string
	if method == "GET" {
		data, tag, e = s.fetch()
	} else {
		data, e = s.change(method)
	}
	if e != nil {
		return nil, "", e
	}
	if s.probeURL != "" && s.probeOutcome == "" {
		return nil, "", nil
	}
	return data, tag, tx.Commit(s.ctx)
}

func (s *connectionRequest) input(r *http.Request) error {
	if r.Method == "GET" {
		if s.id != "" && r.URL.RawQuery != "" {
			return invalid
		}
		return s.parse(r, "GET")
	}
	if r.Method == "POST" {
		s.key = r.Header.Get("Idempotency-Key")
		if len(r.Header.Values("Idempotency-Key")) != 1 || strings.TrimSpace(s.key) == "" {
			return invalid
		}
	}
	if s.id != "" {
		if e := s.parse(r, "DELETE"); e != nil {
			return e
		}
		if s.probe || r.Method == "DELETE" {
			if b, e := io.ReadAll(io.LimitReader(r.Body, 1)); e != nil || len(b) != 0 {
				return invalid
			}
			return nil
		}
	}
	required := "name kind endpoint secretRef"
	optional := "privateWorkspaceId authScheme"
	if s.ws != "" {
		required = "connectionId resourceRef actions"
		optional = "mode"
	} else if s.id != "" {
		required = "name endpoint secretRef enabled"
		optional = "authScheme"
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return invalid
	}
	f := map[string]string{}
	s.fields = f
	for d.More() {
		t, e := d.Token()
		k, ok := t.(string)
		if e != nil || !ok || f[k] != "" {
			return invalid
		}
		if !slices.Contains(strings.Fields(required+" "+optional), k) {
			return badInput
		}
		switch k {
		case "enabled":
			v, e := d.Token()
			b, ok := v.(bool)
			if e != nil || !ok {
				return badInput
			}
			s.enabled = b
			f[k] = "set"
		case "actions":
			if d.Decode(&s.assigned) != nil || len(s.assigned) == 0 {
				return badInput
			}
			for i, a := range s.assigned {
				if !slices.Contains(strings.Fields("read webhook sync comment update push merge_request invoke discover cancel create_subproject"), a) || slices.Contains(s.assigned[:i], a) {
					return badInput
				}
			}
			f[k] = "set"
		default:
			var v string
			if d.Decode(&v) != nil || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
				return badInput
			}
			switch k {
			case "connectionId", "privateWorkspaceId", "secretRef":
				if !idPattern.MatchString(v) {
					return badInput
				}
				v = strings.ToLower(v)
			case "kind":
				if !slices.Contains(strings.Fields("airedale jira gitlab git llm mcp bridge corgi a2a whippet"), v) {
					return badInput
				}
			case "authScheme":
				if v != "bearer" && v != "api_key" {
					return badInput
				}
			case "mode":
				if !slices.Contains([]string{"webhook", "api", "hybrid"}, v) {
					return badInput
				}
			}
			f[k] = v
		}
	}
	if _, e := d.Token(); e != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	for _, k := range strings.Fields(required) {
		if f[k] == "" {
			return badInput
		}
	}
	if s.id == "" && (f["kind"] == "a2a") != (f["authScheme"] != "") {
		return badInput
	}
	if s.ws != "" && f["mode"] == "" {
		f["mode"] = "hybrid"
	}
	return nil
}

// Operators approve exact HTTPS URLs, including port and path. Empty denies all.
func approvedConnection(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil || !strings.HasPrefix(raw, "https://") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return false
	}
	for endpoint := range strings.SplitSeq(os.Getenv("COLLIE_CONNECTION_ENDPOINTS"), ",") {
		if raw == strings.TrimSpace(endpoint) {
			return true
		}
	}
	return false
}

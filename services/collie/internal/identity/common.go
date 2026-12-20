package identity

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/argon2"
)

type object = map[string]any
type status int

func (s status) Error() string { return http.StatusText(int(s)) }

var codes = map[status]string{400: "invalid_request", 401: "unauthorized", 403: "forbidden", 404: "not_found", 409: "conflict", 412: "stale_version", 422: "invalid_input", 428: "precondition_required", 429: "rate_limited", 503: "unavailable"}

func id() string { return uuid.Must(uuid.NewV7()).String() }

func valid(s string) bool {
	v, e := uuid.Parse(s)
	return len(s) == 36 && e == nil && v.Version() == 7 && v.Variant() == uuid.RFC4122
}

var enc = base64.RawURLEncoding

func secret() string { b := make([]byte, 32); rand.Read(b); return enc.EncodeToString(b) }

func digest(s string) string { v := sha256.Sum256([]byte(s)); return enc.EncodeToString(v[:]) }

func blank(s string) bool { return strings.TrimSpace(s) == "" }

// Bound concurrent memory usage for password processing.
var slots = make(chan struct{}, 4)

func derive(password string, salt []byte) []byte {
	slots <- struct{}{}
	defer func() { <-slots }()
	return argon2.IDKey([]byte(password), salt, 3, 65536, 2, 32)
}

const prefix = "$argon2id$v=19$m=65536,t=3,p=2$"

func HashPassword(password string) (string, error) {
	if blank(password) || len(password) > 4096 {
		return "", status(422)
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	b := base64.RawStdEncoding
	return prefix + b.EncodeToString(salt) + "$" + b.EncodeToString(derive(password, salt)), nil
}

func matches(password, hash string) bool {
	a, b, _ := strings.Cut(strings.TrimPrefix(hash, prefix), "$")
	salt, _ := base64.RawStdEncoding.DecodeString(a)
	want, _ := base64.RawStdEncoding.DecodeString(b)
	ok := strings.HasPrefix(hash, prefix) && len(salt) == 16 && len(want) == 32
	if !ok {
		salt = make([]byte, 16)
	}
	return subtle.ConstantTimeCompare(derive(password, salt), want) == 1 && ok
}

func begin(ctx context.Context, p *pgxpool.Pool) (pgx.Tx, error) {
	tx, e := p.Begin(ctx)
	if e != nil {
		return nil, e
	}
	var ok bool
	e = tx.QueryRow(ctx, "select current_user='collie_app' and session_user=current_user and row_security_active('api_tokens')").Scan(&ok)
	if e != nil || !ok {
		tx.Rollback(ctx)
		return nil, status(503)
	}
	return tx, nil
}

func scope(ctx context.Context, tx pgx.Tx, u, o, w string) error {
	_, e := tx.Exec(ctx, "select set_config('app.user_id',$1,true),set_config('app.organization_id',$2,true),set_config('app.workspace_id',$3,true)", u, o, w)
	return e
}

func audit(ctx context.Context, tx pgx.Tx, actor, action, target, trace string) error {
	_, e := tx.Exec(ctx, "insert into system_audit(id,actor_ref,action,target_ref,trace_id,outcome) values($1,$2,$3,$4,$5,'recorded')", id(), actor, action, target, trace)
	return e
}

type request struct {
	context.Context
	tx   pgx.Tx
	r    *http.Request
	w    http.ResponseWriter
	key  string
	body []byte
}

func (q *request) match(tag string) error {
	h := q.r.Header.Values("If-Match")
	if len(h) == 0 {
		return status(428)
	}
	if len(h) != 1 || h[0] != tag {
		return status(412)
	}
	return nil
}

// All identity inputs are flat objects (scopes is a string array).
func (q *request) read(dst any, fields ...string) error {
	b := q.body
	if !utf8.Valid(b) || json.Unmarshal(b, dst) != nil {
		return status(400)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	t, _ := d.Token()
	if t != json.Delim('{') {
		return status(400)
	}
	left := map[string]bool{}
	for _, f := range fields {
		left[f] = true
	}
	for d.More() {
		k, _ := d.Token()
		s, _ := k.(string)
		if !left[s] {
			return status(400)
		}
		delete(left, s)
		var v json.RawMessage
		if d.Decode(&v) != nil || string(v) == "null" {
			return status(400)
		}
	}
	if len(left) > 0 {
		return status(400)
	}
	return nil
}

// WriteError writes the Collie error response for a failed Authenticate call.
func WriteError(w http.ResponseWriter, e error) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	s := status(503)
	var pg *pgconn.PgError
	if errors.Is(e, pgx.ErrNoRows) {
		s = 401
	} else if errors.As(e, &pg) && pg.Code == "23505" {
		s = 409
	} else if v, ok := e.(status); ok {
		s = v
	}
	w.Header().Del("ETag")
	w.Header().Del("Set-Cookie")
	if s == 429 || s == 503 {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(int(s))
	json.NewEncoder(w).Encode(object{"code": codes[s], "message": s.Error(), "requestId": id()})
}

func Register(mux *http.ServeMux, pool *pgxpool.Pool) {
	provider := newProvider()
	handle := func(pattern string, f func(*request) (object, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			ctx := r.Context()
			run := func() (object, error) {
				key := r.Header.Get("Idempotency-Key")
				if r.Method == "POST" && (blank(key) || len(r.Header.Values("Idempotency-Key")) != 1) {
					return nil, status(400)
				}
				var body []byte
				if r.Method == "POST" {
					var err error
					body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 16384))
					if err != nil {
						return nil, status(400)
					}
				}
				tx, e := begin(ctx, pool)
				if e != nil {
					return nil, e
				}
				defer tx.Rollback(ctx)
				out, e := f(&request{ctx, tx, r, w, key, body})
				if e != nil {
					return nil, e
				}
				return out, tx.Commit(ctx)
			}
			out, e := run()
			if e != nil {
				WriteError(w, e)
				return
			}
			json.NewEncoder(w).Encode(out)
		})
	}
	handle("POST /api/v1/auth/local", local)
	handle("POST /api/v1/auth/oidc/start", provider.start)
	handle("POST /api/v1/auth/oidc/callback", provider.finish)
	handle("GET /api/v1/me", me)
	handle("GET /api/v1/auth/session", me)
	handle("DELETE /api/v1/auth/session", me)
	const path = "/api/v1/workspaces/{workspaceId}/tokens"
	for _, pattern := range []string{"GET " + path, "POST " + path, "GET " + path + "/{tokenId}", "DELETE " + path + "/{tokenId}"} {
		handle(pattern, tokens)
	}
}

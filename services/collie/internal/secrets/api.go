package secrets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/identity"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type request struct {
	User, Credential, Proof, Org, ID, Operation, Key, Match, Cursor string
	Limit                                                           int
	Body                                                            json.RawMessage
}

type result struct {
	Status int
	Tag    string
	Data   json.RawMessage
}

func id() string { return uuid.Must(uuid.NewV7()).String() }
func digest(v string) string {
	h := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

var codes = map[int]string{400: "invalid_request", 401: "unauthorized", 403: "forbidden", 404: "not_found", 409: "idempotency_conflict", 412: "stale_version", 422: "invalid_input", 428: "precondition_required", 503: "unavailable"}

func reply(w http.ResponseWriter, res result) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	if res.Status == 200 && len(res.Data) > 0 {
		if res.Tag != "" {
			w.Header().Set("ETag", res.Tag)
		}
		w.Write(res.Data)
		return
	}
	if codes[res.Status] == "" {
		res.Status = 503
	}
	w.WriteHeader(res.Status)
	json.NewEncoder(w).Encode(map[string]string{"code": codes[res.Status], "message": http.StatusText(res.Status), "requestId": id()})
}

// Register keeps the app pool and all vault key material in separate processes.
func Register(mux *http.ServeMux, pool *pgxpool.Pool) {
	socket := os.Getenv("COLLIE_VAULT_SOCKET")
	client := http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}}
	const base = "/api/v1/organizations/{organizationId}/secrets"
	for pattern, op := range map[string]string{
		"GET " + base:                         "list",
		"POST " + base:                        "create",
		"GET " + base + "/{secretId}":         "read",
		"POST " + base + "/{secretId}/rotate": "rotate",
		"GET /api/v1/master-key":              "master",
		"POST /api/v1/master-key/rotate":      "switch",
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			p, err := identity.Authenticate(r, pool)
			if err != nil {
				status := 401
				var db *pgconn.PgError
				if errors.As(err, &db) || err.Error() == http.StatusText(503) {
					status = 503
				}
				reply(w, result{Status: status})
				return
			}
			if p.Kind != "session" {
				reply(w, result{Status: 403})
				return
			}
			q := request{User: p.UserID, Credential: p.CredentialID, Proof: digest(strings.Fields(r.Header.Get("Authorization"))[1]), Operation: op, Limit: 50}
			if !q.parse(r) {
				reply(w, result{Status: 400})
				return
			}
			b, err := json.Marshal(q)
			if err != nil {
				reply(w, result{Status: 400})
				return
			}
			req, _ := http.NewRequestWithContext(r.Context(), "POST", "http://vault/", bytes.NewReader(b))
			resp, err := client.Do(req)
			var res result
			if err == nil {
				defer resp.Body.Close()
				if json.NewDecoder(resp.Body).Decode(&res) != nil {
					res = result{}
				}
			}
			reply(w, res)
		})
	}
}

func (q *request) parse(r *http.Request) bool {
	for field, dest := range map[string]*string{"organizationId": &q.Org, "secretId": &q.ID} {
		if s := r.PathValue(field); s != "" {
			u, e := uuid.Parse(s)
			if e != nil || len(s) != 36 {
				return false
			}
			*dest = u.String()
		}
	}
	args, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return false
	}
	if args.Has("limit") {
		q.Limit, e = strconv.Atoi(args.Get("limit"))
		if e != nil || q.Limit < 1 || q.Limit > 100 || len(args["limit"]) != 1 {
			return false
		}
	}
	if args.Has("cursor") {
		q.Cursor = args.Get("cursor")
		if q.Cursor == "" || len(args["cursor"]) != 1 {
			return false
		}
	}
	if r.Method == "POST" {
		q.Key = r.Header.Get("Idempotency-Key")
		q.Match = r.Header.Get("If-Match")
		if strings.TrimSpace(q.Key) == "" || len(r.Header.Values("Idempotency-Key")) != 1 || len(r.Header.Values("If-Match")) > 1 {
			return false
		}
		q.Body, e = io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
		return e == nil && json.Valid(q.Body) && utf8.Valid(q.Body)
	}
	return true
}

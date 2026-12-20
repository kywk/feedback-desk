package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"airedale/internal/platform"
	"airedale/internal/retention"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object = map[string]any
type request struct {
	rpcID                            any
	binary                           []byte
	ctx                              context.Context
	tx                               pgx.Tx
	r                                *http.Request
	input, output                    object
	query                            url.Values
	op, org, ws, user, member        string
	actor, kind, session, secret     string
	trace, key, match, receipt, etag string
	roles, scopes                    []string
	limit, status                    int
}
type endpoint func(*request)

func New(ctx context.Context, p *pgxpool.Pool) (http.Handler, error) {
	if err := platform.CheckSchema(ctx, p); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", platform.Readiness(p))
	route := func(pattern, op string, fn endpoint) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			q := &request{ctx: r.Context(), r: r, trace: id(), receipt: id(), op: op, status: 200, limit: 50}
			err := transaction(q, p, func() { fn(q) }, w)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				q.status = statusOf(err)
				if q.status == 429 || q.status == 503 {
					w.Header().Set("Retry-After", "60")
				}
				q.output = object{"requestId": q.trace, "code": strconv.Itoa(q.status), "message": http.StatusText(q.status)}
				if q.rpcID != nil && (q.status == 409 || q.status == 412 || q.status == 422 || q.status == 428) {
					q.output = object{"jsonrpc": "2.0", "id": q.rpcID, "error": object{"code": -32000 - q.status, "message": http.StatusText(q.status)}}
					q.status = 200
				}
			} else if q.op == "downloadAttachment" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Content-Disposition", "attachment")
				w.Header().Set("ETag", strconv.Quote(digest(string(q.binary))))
				w.Write(q.binary)
				return
			} else if r.Method == "GET" || q.etag != "" {
				if q.etag == "" {
					q.tag(q.output)
				}
				w.Header().Set("ETag", q.etag)
			}
			w.WriteHeader(q.status)
			if q.output != nil {
				json.NewEncoder(w).Encode(q.output)
			}
		})
	}
	retention.Register(mux, p)
	registerAuth(route)
	registerProjects(route)
	registerTickets(route)
	registerConversation(route)
	registerUploads(route)
	registerWorkflow(route)
	return mux, nil
}

const workspace = "/api/v1/workspaces/{workspaceId}"
const ticket = workspace + "/tickets/{ticketId}"

type routes func(string, string, endpoint)

// Abort only the current transaction. pgx rolls back before this boundary
// translates expected failures. Programming errors propagate unchanged.
type failure struct{ err error }
type problem int

func (p problem) Error() string { return http.StatusText(int(p)) }

func require(ok bool, status int) {
	if !ok {
		panic(failure{problem(status)})
	}
}

func check(err error) {
	if err != nil {
		panic(failure{err})
	}
}

func transaction(q *request, p *pgxpool.Pool, fn func(), writer ...http.ResponseWriter) (err error) {
	defer func() {
		if v := recover(); v != nil {
			if f, ok := v.(failure); ok {
				err = f.err
			} else {
				panic(v)
			}
		}
	}()
	if len(writer) > 0 {
		q.parse(writer[0])
	}
	return pgx.BeginTxFunc(q.ctx, p, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q.tx = tx
		q.exec("SET LOCAL TIME ZONE 'UTC'")
		fn()
		return nil
	})
}

func statusOf(err error) int {
	if s, ok := err.(problem); ok {
		return int(s)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return 404
	}
	var e *pgconn.PgError
	if errors.As(err, &e) {
		switch e.Code {
		case "23505":
			return 409
		case "23514", "23503":
			return 422
		case "22P02", "22021":
			return 400
		}
	}
	return 503
}

func (q *request) exec(sql string, args ...any) { _, err := q.tx.Exec(q.ctx, sql, args...); check(err) }

func (q *request) row(sql string, args ...any) pgx.Row { return q.tx.QueryRow(q.ctx, sql, args...) }

func (q *request) one(sql string, args ...any) object {
	var m object
	check(q.row(sql, args...).Scan(&m))
	return m
}

func collect[T any](q *request, sql string, args ...any) []T {
	rows, err := q.tx.Query(q.ctx, sql, args...)
	check(err)
	items, err := pgx.CollectRows(rows, pgx.RowTo[T])
	check(err)
	return items
}

func id() string { return platform.NewID().String() }

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func hash(values ...any) string { b, e := json.Marshal(values); check(e); return digest(string(b)) }

func (q *request) tag(values ...any) { q.etag = strconv.Quote(hash(values...)) }

func (q *request) precondition() {
	require(q.match != "", 428)
	require(q.match == q.etag, 412)
	q.etag = ""
}

var strongTag = regexp.MustCompile(`^"[^"\s]+"$`)
var uuid = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")

func (q *request) parse(w http.ResponseWriter) {
	r := q.r
	require(r.Method != "HEAD", 405)
	for _, k := range []string{"workspaceId", "organizationId", "memberId", "tokenId", "ticketId", "commentId", "draftId", "attachmentId"} {
		if v := r.PathValue(k); v != "" {
			require(uuid.MatchString(v), 400)
			r.SetPathValue(k, strings.ToLower(v))
		}
	}
	q.ws = r.PathValue("workspaceId")
	for _, k := range []string{"Authorization", "Upload-Token", "Idempotency-Key", "If-Match"} {
		require(len(r.Header.Values(k)) <= 1, 400)
	}
	q.key = r.Header.Get("Idempotency-Key")
	q.match = r.Header.Get("If-Match")
	require(q.match == "" || strongTag.MatchString(q.match), 400)
	if r.Method != "GET" && q.op != "reportMcp" {
		require(strings.TrimSpace(q.key) != "", 400)
	}
	query, e := url.ParseQuery(r.URL.RawQuery)
	require(e == nil, 400)
	q.query = query
	for k, v := range query {
		require(len(v) == 1 && strings.TrimSpace(v[0]) != "", 400)
		switch k {
		case "limit":
			n, e := strconv.Atoi(v[0])
			require(e == nil && n >= 1 && n <= 100, 400)
			q.limit = n
			require(strings.HasPrefix(q.op, "list") || q.op == "inspectTickets", 400)
		case "cursor":
			require(strings.HasPrefix(q.op, "list") || q.op == "inspectTickets" || q.op == "readChanges", 400)
		case "keyword", "status", "assigneeId", "unread", "replyNeeded":
			require(q.op == "listTickets", 400)
		default:
			require(false, 400)
		}
	}
	if q.op == "uploadContent" {
		require(r.Header.Get("Content-Type") == "application/octet-stream" && r.Header.Get("Upload-Token") != "", 400)
		q.binary, e = io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
		require(e == nil, 413)
		q.input = object{"digest": digest(string(q.binary))}
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	require(e == nil && utf8.Valid(b), 400)
	switch q.op {
	case "reportMcp", "actOnTicket", "acceptTicket", "inspectTicketAction", "postMessage", "editMessage", "createDraft", "updateDraft", "actOnDraft", "markRead", "startUpload", "completeUpload", "login", "createProject", "updateProject", "setMember", "issueToken", "createTicket", "updateTicket", "createPublicTicket":
		dec := json.NewDecoder(bytes.NewReader(b))
		q.input = readObject(dec, 0)
		_, e = dec.Token()
		require(e == io.EOF, 400)
	default:
		require(len(b) == 0, 400)
	}
}

// The contract has nested objects and string arrays only.
func readObject(d *json.Decoder, depth int) object {
	t, e := d.Token()
	require(depth < 6 && e == nil && t == json.Delim('{'), 400)
	m := object{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		require(e == nil && ok && m[k] == nil, 400)
		var raw json.RawMessage
		require(d.Decode(&raw) == nil, 400)
		if k == "capabilities" && depth == 1 && raw[0] == '{' {
			m[k] = object{}
			continue
		}
		if k == "size" || k == "limit" || (k == "id" && raw[0] != '"') {
			n, err := strconv.ParseInt(string(raw), 10, 64)
			require(err == nil && (n > 0 || k == "id"), 400)
			m[k] = n
			continue
		}
		switch raw[0] {
		case '{':
			m[k] = readObject(json.NewDecoder(bytes.NewReader(raw)), depth+1)
		case '[':
			var a []string
			require(json.Unmarshal(raw, &a) == nil, 400)
			for _, s := range a {
				require(strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0), 400)
			}
			m[k] = a
		case '"':
			var s string
			require(json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0), 400)
			m[k] = s
		case 't', 'f':
			m[k] = string(raw) == "true"
		default:
			require(false, 400)
		}
	}
	t, e = d.Token()
	require(e == nil && t == json.Delim('}'), 400)
	return m
}

func fields(m object, required, optional string) {
	for _, k := range strings.Fields(required) {
		require(m[k] != nil, 400)
	}
	allowed := strings.Fields(required + " " + optional)
	for k, v := range m {
		require(slices.Contains(allowed, k), 400)
		switch k {
		case "roles", "scopes", "labels", "attachmentIds":
			_, ok := v.([]string)
			require(ok, 400)
		case "size", "limit":
			_, ok := v.(int64)
			require(ok, 400)
		case "environment", "params", "arguments", "report", "acceptance", "clientInfo", "capabilities":
			_, ok := v.(object)
			require(ok, 400)
		case "shared", "publicReporting":
			_, ok := v.(bool)
			require(ok, 400)
		default:
			_, ok := v.(string)
			require(ok, 400)
		}
	}
}

func choices(a []string, allowed string) {
	require(len(a) > 0, 400)
	for i, s := range a {
		require(slices.Contains(strings.Fields(allowed), s) && !slices.Contains(a[:i], s), 400)
	}
}

func (q *request) cursor() string {
	s := q.query.Get("cursor")
	require(s == "" || uuid.MatchString(s), 400)
	return s
}

func (q *request) page(items []object, key string) {
	var next any
	if len(items) > q.limit {
		items = items[:q.limit]
		next = items[q.limit-1][key]
	}
	if items == nil {
		items = []object{}
	}
	q.output = object{"items": items, "nextCursor": next}
}

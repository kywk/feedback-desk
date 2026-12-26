package ticket

import (
	"collie/internal/cases"
	"collie/internal/identity"
	"collie/internal/objectstore"
	"collie/internal/source"
	"collie/internal/workbench"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

type obj = map[string]any
type status int

func (s status) Error() string { return http.StatusText(int(s)) }

const (
	bad      = status(400)
	hidden   = status(404)
	denied   = status(403)
	conflict = status(409)
	invalid  = status(422)
)

type Config struct {
	Lifecycle         cases.Lifecycle
	Reviews           ReviewPort
	Reader            source.Reader
	Origin, UploadDir string
	evidence          *objectstore.Store
}
type request struct {
	context.Context
	reviewer bool
	query    url.Values
	Config
	pool                                                                             *pgxpool.Pool
	tx                                                                               pgx.Tx
	r                                                                                *http.Request
	org, ws, user, member, action, id, tid, op, key, digest, etag, match, sourceETag string
	admin, team, staff, write, canPost, manage                                       bool
	in, detail, task, event                                                          obj
	binding                                                                          binding
	content                                                                          []byte
}

const root = "/api/v1/workspaces/{workspaceId}"

func Register(m *http.ServeMux, p *pgxpool.Pool, c Config) {
	evidence, err := objectstore.Open(objectstore.Evidence)
	if err != nil {
		c.UploadDir = "" // Never fall back to disk on invalid S3 configuration.
	}
	c.evidence = evidence
	u, e := url.Parse(c.Origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || c.Origin != "https://"+u.Host {
		c.Origin = ""
	}
	const t = "/tickets/{ticketId}"
	for route, action := range map[string]string{
		"GET " + t + "/events":                                     "listTicketEvents",
		"GET " + t + "/jobs":                                       "listTicketJobs",
		"POST " + t + "/actions":                                   "controlTicket",
		"POST " + t + "/acceptance":                                "acceptTicket",
		"GET /tasks/{taskId}":                                      "readTask",
		"POST /tasks/{taskId}/cancel":                              "cancelTask",
		"GET /tickets":                                             "listTickets",
		"POST /tickets":                                            "createTicket",
		"GET " + t:                                                 "readTicket",
		"POST " + t + "/messages":                                  "postMessage",
		"GET " + t + "/messages":                                   "listMessages",
		"GET /sources":                                             "listSources",
		"POST /sources":                                            "createSource",
		"GET /sources/{connectionId}":                              "readSource",
		"PUT /sources/{connectionId}":                              "updateSource",
		"DELETE /sources/{connectionId}":                           "deleteSource",
		"POST /sources/{connectionId}/imports":                     "importSource",
		"GET /workbench":                                           "readWorkbench",
		"GET /workbench/sources":                                   "listVisibleSources",
		"GET " + t + "/receipts":                                   "listTicketReceipts",
		"GET /operations/{operationId}":                            "readOperation",
		"POST /attachments":                                        "createAttachment",
		"POST /attachments/{attachmentId}/complete":                "completeAttachment",
		"GET " + t + "/attachments":                                "listAttachments",
		"GET " + t + "/attachments/{attachmentId}":                 "downloadAttachment",
		"PUT /uploads/{attachmentId}/{grant}":                      "upload",
		"GET " + t + "/attachments/{attachmentId}/content/{grant}": "content",
	} {
		method, path, _ := strings.Cut(route, " ")
		m.HandleFunc(method+" "+root+path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			a, err := identity.Authenticate(r, p)
			if err != nil {
				identity.WriteError(w, err)
				return
			}
			s := request{Context: r.Context(), Config: c, r: r, user: a.UserID, action: action, ws: strings.ToLower(r.PathValue("workspaceId")), op: newID()}
			out, err := s.run(p, a)
			if err != nil {
				failure(w, err)
				return
			}
			if s.etag != "" {
				w.Header().Set("ETag", s.etag)
			}
			if action == "content" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", "attachment")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Write(s.content)
				return
			}
			if one(action, "createTicket postMessage controlTicket acceptTicket cancelTask") {
				w.WriteHeader(202)
			}
			json.NewEncoder(w).Encode(out)
		})
	}
}
func failure(w http.ResponseWriter, e error) {
	code := status(503)
	var pe *pgconn.PgError
	switch {
	case errors.Is(e, cases.Denied):
		code = denied
	case errors.Is(e, cases.Conflict):
		code = conflict
	case errors.Is(e, cases.Stale):
		code = 412
	case errors.Is(e, cases.Invalid):
		code = invalid
	case errors.Is(e, cases.Hidden), errors.Is(e, pgx.ErrNoRows), errors.Is(e, source.Hidden):
		code = hidden
	case errors.As(e, &pe) && pe.Code == "23505":
		code = conflict
	case errors.As(e, &code):
	default:
		code = 503
		w.Header().Set("Retry-After", "5")
	}
	names := map[status]string{400: "invalid_request", 403: "forbidden", 404: "not_found", 409: "conflict", 412: "stale_version", 413: "payload_too_large", 422: "invalid_input", 428: "precondition_required", 503: "unavailable"}
	w.WriteHeader(int(code))
	json.NewEncoder(w).Encode(obj{"code": names[code], "message": code.Error(), "requestId": newID()})
}
func newID() string                                    { return uuid.Must(uuid.NewV7()).String() }
func valid(v string) bool                              { return len(v) == 36 && uuid.Validate(v) == nil }
func hash(v any) string                                { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (s *request) row(sql string, args ...any) pgx.Row { return s.tx.QueryRow(s, sql, args...) }
func (s *request) exec(sql string, args ...any) error  { _, e := s.tx.Exec(s, sql, args...); return e }
func (s *request) ids(sql string, args ...any) ([]string, error) {
	rows, e := s.tx.Query(s, sql, args...)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (s *request) page(items []obj, key string) (obj, error) {
	out, ok := workbench.Page(s.r.URL.Query(), s.user, s.r.URL.Path, items, key)
	if !ok {
		return nil, bad
	}
	return out, nil
}
func (s *request) authorize(a identity.Principal) error {
	orgs, e := s.ids("select id::text from organizations where state='active'")
	if e != nil {
		return e
	}
	for _, org := range orgs {
		if a.OrganizationID != "" && org != a.OrganizationID {
			continue
		}
		if e = s.exec(`select set_config('app.organization_id',$1,true),set_config('app.workspace_id',$2,true),set_config('app.user_id',$3,true),set_config('app.route_id','',true)`, org, s.ws, s.user); e != nil {
			return e
		}
		var roles []string
		var human bool
		lock := "for share"
		if s.write {
			lock = "for update of w for share of o,m,u,wm"
		}
		e = s.row(`select wm.id::text,u.kind='human',array(select role from member_roles where member_id=wm.id)
 from workspace_members wm join organization_members m on wm.member_id=m.id join organizations o on o.id=m.organization_id
 join users u on u.id=m.user_id join workspaces w on w.id=wm.workspace_id
 where u.id=$1 and u.disabled_at is null and o.state='active' and wm.state='active' and w.id=$2 and w.state='active' and m.state='active' `+lock, s.user, s.ws).Scan(&s.member, &human, &roles)
		if errors.Is(e, pgx.ErrNoRows) {
			continue
		}
		if e != nil {
			return e
		}
		s.org = org
		// Recheck the credential inside the same transaction as the operation.
		var live bool
		if a.Kind == "session" {
			e = s.row("select true from credentials where id=$1 and user_id=$2 and kind='session' and revoked_at is null and expires_at>clock_timestamp() for share", a.CredentialID, s.user).Scan(&live)
		} else {
			e = s.row("select true,scopes from api_tokens where id=$1 and member_id=$2 and revoked_at is null and expires_at>clock_timestamp() for share", a.CredentialID, s.member).Scan(&live, &a.Scopes)
		}
		if e != nil {
			return e
		}
		scope := "tickets:read"
		if s.write {
			scope = "tickets:write"
		}
		if len(roles) == 0 || a.Kind != "session" && !slices.Contains(a.Scopes, scope) {
			return denied
		}
		s.admin = human && slices.Contains(roles, "admin")
		s.staff = s.admin || slices.Contains(roles, "developer")
		s.team = s.staff || slices.Contains(roles, "viewer") || slices.Contains(roles, "reviewer")
		s.canPost = (s.staff || slices.Contains(roles, "reporter")) && (a.Kind == "session" || slices.Contains(a.Scopes, "tickets:write"))
		s.reviewer = human && a.Kind == "session" && slices.Contains(roles, "reviewer")
		s.manage = s.admin && a.Kind == "session"
		if strings.Contains(s.action, "Source") && s.action != "listVisibleSources" && !s.manage {
			return denied
		}
		if s.write && !s.canPost && !(s.action == "controlTicket" && s.reviewer) {
			return denied
		}
		return nil
	}
	return hidden
}

var strong = regexp.MustCompile(`^"[^"\s]+"$`)

func (s *request) run(p *pgxpool.Pool, a identity.Principal) (obj, error) {
	r := s.r
	s.write = r.Method != "GET" && r.Method != "HEAD"
	if !valid(s.ws) {
		return nil, bad
	}
	for _, k := range []string{"taskId", "ticketId", "operationId", "connectionId", "attachmentId"} {
		if id := r.PathValue(k); id != "" {
			if !valid(id) {
				return nil, bad
			}
			s.id = strings.ToLower(id)
			if k == "ticketId" {
				s.tid = s.id
			}
		}
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil {
		return nil, bad
	}
	for k, v := range q {
		if len(v) != 1 || strings.TrimSpace(v[0]) == "" || !queryOK(s.action, k, v[0]) {
			return nil, bad
		}
	}
	s.query = q
	tx, e := p.Begin(s)
	if e != nil {
		return nil, e
	}
	s.pool = p
	s.tx = tx
	defer tx.Rollback(s)
	if e = s.authorize(a); e != nil {
		return nil, e
	}
	if one(s.action, "readTask cancelTask") {
		if e = s.loadTask(); e != nil {
			return nil, e
		}
	}
	if s.tid != "" {
		if e = s.load(s.tid); e != nil {
			return nil, e
		}
	}
	if one(s.action, "cancelTask controlTicket") && !s.staff && !(s.action == "controlTicket" && s.reviewer) {
		return nil, denied
	}
	if s.action == "acceptTicket" && !s.reporter() {
		return nil, denied
	}
	var out obj
	if !s.write {
		out, e = s.read()
	} else if s.action == "upload" {
		out, e = s.upload()
	} else {
		out, e = s.mutate()
	}
	if e != nil {
		return nil, e
	}
	if s.write {
		if e = s.exec(`insert into audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome) values($1,$2,$3,$4,$5,$6,$7,'success')`, newID(), s.org, s.ws, s.user, s.action, s.id, s.op); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(s); e != nil {
		return nil, e
	}
	if !s.write && !strings.HasPrefix(s.action, "list") && s.etag == "" {
		s.etag = `"` + hash(out) + `"`
	}
	return out, nil
}
func (s *request) read() (obj, error) {
	switch s.action {
	case "readTask":
		s.etag = fmt.Sprintf("%q", s.task["version"])
		delete(s.task, "version")
		return s.task, nil
	case "listTicketEvents", "listTicketJobs":
		return s.track()
	case "readTicket":
		return s.detail, nil
	case "listTickets":
		return s.tickets()
	case "listMessages":
		return s.messages()
	case "readWorkbench":
		return s.workbench()
	case "readSource", "listSources", "listVisibleSources":
		return s.sources()
	case "readOperation", "listTicketReceipts":
		return s.receipts()
	default:
		return s.attachments()
	}
}
func (s *request) mutate() (obj, error) {
	r := s.r
	if r.Method != "DELETE" {
		d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
		v, e := parse(d, 0)
		var ok bool
		s.in, ok = v.(obj)
		if e != nil || !ok || d.Decode(&v) != io.EOF {
			return nil, bad
		}
	} else if n, e := io.Copy(io.Discard, io.LimitReader(r.Body, 1)); n != 0 || e != nil {
		return nil, bad
	}
	if s.action == "controlTicket" {
		if one(str(s.in, "action"), "approve reject") {
			if !s.reviewer || s.Reviews == nil {
				return nil, denied
			}
		} else if !s.staff || !s.canPost {
			return nil, denied
		}
	}
	if !strings.HasPrefix(s.action, "create") {
		s.match = r.Header.Get("If-Match")
		if s.match == "" {
			return nil, status(428)
		}
		if !strong.MatchString(s.match) || len(r.Header.Values("If-Match")) != 1 {
			return nil, bad
		}
	}
	if r.Method == "POST" {
		k := r.Header.Get("Idempotency-Key")
		if strings.TrimSpace(k) == "" || len(r.Header.Values("Idempotency-Key")) != 1 {
			return nil, bad
		}
		s.key = hash([]string{s.action, s.id, k})
		s.digest = hash([]any{s.in, s.match})
		var digest string
		var out obj
		e := s.row(`select id::text,request_digest,result->'response',target_ref from operation_receipts where actor_ref=$1 and operation_key=$2`, s.user, s.key).Scan(&s.op, &digest, &out, &s.id)
		if e == nil {
			// A changed request must not reveal an operation after revocation.
			switch s.action {
			case "createTicket":
				if e = s.load(s.id); e != nil {
					return nil, e
				}
			case "createSource":
				s.id = str(out, "connectionId")
				b, err := s.getBinding(s.id)
				if err != nil {
					return nil, err
				}
				if !b.authorized {
					return nil, hidden
				}
				out = s.view(b, false)
			case "createAttachment":
				if digest != s.digest {
					return nil, conflict
				}
				s.etag = `"v1"`
				return s.uploadGrant(s.id)
			case "importSource":
				b, err := s.getBinding(s.id)
				if err != nil {
					return nil, err
				}
				if !b.enabled || !b.authorized || !slices.Contains(b.actions, "sync") {
					return nil, hidden
				}
			case "postMessage":
				if !s.mayComment(str(s.in, "visibility")) {
					return nil, hidden
				}
			}
			if digest != s.digest {
				return nil, conflict
			}
			s.etag = ""
			return out, nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
	} else {
		s.key = s.op
		s.digest = hash(s.in)
	}
	var out obj
	var e error
	switch s.action {
	case "createTicket":
		out, e = s.create()
	case "controlTicket", "acceptTicket", "cancelTask":
		out, e = s.control()
	case "postMessage":
		out, e = s.message()
	case "createAttachment", "completeAttachment":
		out, e = s.fileWrite()
	default:
		out, e = s.changeSource()
	}
	if e != nil {
		return nil, e
	}
	state := "recorded"
	if one(str(out, "state"), "accepted reconciling") {
		state = str(out, "state")
	}
	result := obj{"resourceId": s.id, "response": out}
	if s.action == "createAttachment" {
		delete(result, "response")
	}
	if s.tid != "" {
		result["ticketId"] = s.tid
	}
	if s.action == "acceptTicket" {
		if e = s.insertReceipt(state, result); e != nil {
			return nil, e
		}
		if e = s.accept(); e != nil {
			return nil, e
		}
	}
	if s.tid != "" {
		if e = s.recordEvent(result); e != nil {
			return nil, e
		}
	}
	if s.action == "importSource" {
		result["range"] = s.in
	}
	if s.action == "acceptTicket" {
		return out, s.exec("update operation_receipts set result=$2 where id=$1", s.op, result)
	}
	return out, s.insertReceipt(state, result)
}
func (s *request) insertReceipt(state string, result obj) error {
	return s.exec(`insert into operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state,result)
 values($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),$10,$11)`, s.op, s.org, s.ws, s.user, s.key, s.action, s.id, s.digest, s.match, state, result)
}
func (s *request) receipt(state string) obj {
	return obj{"operationId": s.op, "resourceId": s.id, "state": state}
}
func (s *request) check(version string) error {
	if s.match != `"`+version+`"` {
		return status(412)
	}
	return nil
}

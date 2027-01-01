package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"airedale/internal/platform"
	"airedale/internal/secrets"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object = map[string]any
type request struct {
	board                            *boardBatch
	v2                               bool
	importIndex                      int
	location, oauthError, mediaType  string
	stream                           []byte
	operations                       map[string]bool
	external                         *externalTicket
	afterCommit                      func()
	postCommitError                  error
	leaseLost                        bool
	adminConflict                    string
	now                              func() time.Time
	vault                            *secrets.Vault
	secretProof                      string
	array                            []object
	platformAdmin                    bool
	product, boundTicket, binding    string
	selectedOrg, selectedWS          string
	cookie                           *http.Cookie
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
	return NewWithVault(ctx, p, nil)
}

func NewWithVault(ctx context.Context, p *pgxpool.Pool, v *secrets.Vault) (http.Handler, error) {
	if err := platform.CheckSchema(ctx, p); err != nil {
		return nil, err
	}
	return handlerWithVault(p, v), nil
}

func handler(p *pgxpool.Pool) http.Handler {
	return handlerWithVault(p, nil)
}

func handlerWithVault(p *pgxpool.Pool, vault *secrets.Vault) http.Handler {
	return handlerWithClock(p, vault, nil)
}
func handlerWithClock(p *pgxpool.Pool, vault *secrets.Vault, now func() time.Time) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", platform.Readiness(p))
	operations := make(map[string]bool)
	route := func(pattern, op string, fn endpoint) {
		if op == "readClientCapabilities" {
			// Handle every method here so even HEAD and 405 responses are no-store.
			pattern = strings.TrimPrefix(pattern, "GET ")
			mux.HandleFunc(pattern, capabilitiesHandler(fn))
			return
		}
		operations[op] = true
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			q := &request{now: now, operations: operations, vault: vault, ctx: r.Context(), r: r, trace: id(), receipt: id(), op: businessOperation(op), v2: strings.HasPrefix(pattern, "POST /oauth/") || strings.HasPrefix(pattern, "GET /oauth/") || strings.Contains(pattern, " /api/v2/"), status: 200, limit: 50}
			err := transaction(q, p, func() { fn(q) }, w)
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				q.status = statusOf(err)
				if q.status == 429 || q.status == 503 {
					w.Header().Set("Retry-After", "60")
				}
				q.output = object{"requestId": q.trace, "code": errorCodes[q.status], "message": http.StatusText(q.status)}
				if (membershipWrite(q.op) || groupWrite(q.op)) && q.status < 500 {
					slog.Warn("membership denied", "reason", errorCodes[q.status], "requestId", q.trace)
					if q.status == 409 && q.adminConflict != "" {
						q.output["message"] = q.adminConflict
					}
				}
				if q.leaseLost && q.status == 409 {
					q.output["code"] = "lease_lost"
				}
			} else if r.Method == "GET" || q.etag != "" {
				if q.etag == "" {
					if q.array != nil {
						q.tag(q.array)
					} else if q.op == "downloadAttachment" {
						q.tag(q.binary)
					} else {
						q.tag(q.output)
					}
				}
				w.Header().Set("ETag", q.etag)
			}
			if err == nil && q.cookie != nil {
				http.SetCookie(w, q.cookie)
			}
			if q.v2 && q.writeDuke(w, err) {
				return
			}
			if err == nil && q.op == "downloadAttachment" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", "attachment")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(q.status)
				w.Write(q.binary)
				return
			}
			w.WriteHeader(q.status)
			if q.status == http.StatusNotModified {
				return
			}
			if err == nil && q.array != nil {
				json.NewEncoder(w).Encode(q.array)
			} else if q.output != nil {
				json.NewEncoder(w).Encode(q.output)
			}
		})
	}
	registerCapabilities(route)
	registerDuke(route)
	registerDesktop(route)
	registerActionsV2(route)
	registerThread(route)
	registerReview(route)
	registerDispatchV2(route)
	registerAuth(route)
	registerVault(route)
	registerConnections(route)
	registerRepositories(route)
	registerProjects(route)
	registerHub(route)
	registerMCP(route)
	registerPairing(route)
	registerProvider(route)
	registerRouting(route)
	registerAnalysis(route)
	registerResolution(route)
	registerDeliveries(route)
	registerQueue(route)
	registerInspection(route)
	registerAssist(route)
	registerClaims(route)
	registerControl(route)
	registerTickets(route)
	registerSDLC(route)
	registerContext(route)
	registerDispatch(route)
	registerWorkflowEditor(route)
	registerUploads(route)
	registerRetention(route)
	registerConversation(route)
	registerWorkflow(route)
	registerNotifications(route)
	registerSources(route)
	registerExternalAccounts(route)
	registerChanges(route)
	registerCases(route)
	registerKnowledge(route)
	registerReporting(route)
	registerTemplates(route)
	return mux
}

var errorCodes = map[int]string{400: "bad_request", 401: "unauthenticated", 403: "denied", 404: "hidden", 405: "method_not_allowed", 409: "conflict", 410: "cursor_expired", 412: "stale", 413: "too_large", 422: "invalid", 428: "precondition_required", 429: "rate_limited", 503: "unavailable"}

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
	run := func(step func()) error {
		isolation := pgx.ReadCommitted
		if directoryRead(q.op) || q.op == "readBoard" || q.op == "readOverview" || q.op == "readFavorites" || q.op == "lookupFavoritesReceipt" {
			isolation = pgx.RepeatableRead
		}
		return pgx.BeginTxFunc(q.ctx, p, pgx.TxOptions{IsoLevel: isolation}, func(tx pgx.Tx) error {
			q.tx = tx
			q.exec("SET LOCAL TIME ZONE 'UTC'")
			step()
			return nil
		})
	}
	// Persist the outbound intent before attempting delivery. The second
	// transaction must establish its own tenant scope and recheck access.
	if err := run(fn); err != nil {
		return err
	}
	if q.postCommitError != nil {
		return q.postCommitError
	}
	if next := q.afterCommit; next != nil {
		q.afterCommit = nil
		return run(next)
	}
	return nil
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

var operationKey = regexp.MustCompile(`^[!-~]{1,128}$`)
var strongTag = regexp.MustCompile(`^"[^"\s]+"$`)
var uuid = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")

func (q *request) parse(w http.ResponseWriter) {
	r := q.r
	require(r.Method != "HEAD", 405)
	for _, k := range []string{"workspaceId", "organizationId", "groupId", "operationId", "userId", "tokenId", "ticketId", "commentId", "draftId", "attachmentId", "subscriptionId", "eventId", "taskId", "providerId", "connectionId", "grantId", "repositoryId", "secretId", "accountId", "knowledgeId", "templateId", "id"} {
		if v := r.PathValue(k); v != "" {
			require(uuid7.MatchString(v), 400)
			r.SetPathValue(k, strings.ToLower(v))
		}
	}
	q.ws = r.PathValue("workspaceId")
	if q.v2 {
		q.validateDukeHeaders()
	}
	for _, k := range []string{"Authorization", "Upload-Token", "Idempotency-Key", "If-Match"} {
		require(len(r.Header.Values(k)) <= 1, 400)
	}
	q.key = r.Header.Get("Idempotency-Key")
	q.match = r.Header.Get("If-Match")
	require(q.match == "" || strongTag.MatchString(q.match), 400)
	rpc := q.op == "reportMcp" || q.op == "claimMcp"
	if rpc || q.op == "lookupOperationReceipt" || q.op == "lookupOrganizationGroupReceipt" || q.op == "lookupFavoritesReceipt" || membershipLookup(q.op) {
		// MCP carries keys in arguments. Lookup only accepts the original key in its body.
		require(len(r.Header.Values("Idempotency-Key")) == 0 && len(r.Header.Values("If-Match")) == 0, 400)
	} else if r.Method != "GET" {
		if q.v2 || deliveryOperation(q.op) || q.op == "replaceFavorites" || q.op == "setNotificationPreferences" {
			require(q.key != "", 428)
		}
		require(operationKey.MatchString(q.key), 400)
	}
	query, e := url.ParseQuery(r.URL.RawQuery)
	require(e == nil, 400)
	require((q.op != "listRepositories" && !membershipLookup(q.op)) || len(query) == 0, 400)
	q.query = query
	for k, v := range query {
		require(len(v) == 1 && strings.TrimSpace(v[0]) != "", 400)
		if q.v2 && q.dukeQuery(k, v[0]) {
			continue
		}
		switch k {
		case "view":
			require(q.op == "readMemory", 400)
			choices(v, "search review")
		case "q":
			require(q.op == "readMemory" && utf8.ValidString(v[0]) && utf8.RuneCountInString(v[0]) <= 256 && !strings.ContainsRune(v[0], 0), 400)
		case "compareVersionId":
			require(q.op == "readWorkflowDraft" && uuid7.MatchString(v[0]), 400)
		case "includeSdlc":
			require(q.op == "readReport", 400)
			choices(v, "true false")
		case "from", "until":
			require(q.op == "readReport", 400)
		case "limit":
			n, e := strconv.Atoi(v[0])
			require(e == nil && n >= 1 && n <= 100, 400)
			q.limit = n
			require(q.op == "readAccessMatrix" || q.op == "readOverview" || strings.HasPrefix(q.op, "list") || q.op == "inspectTickets" || q.op == "searchKnowledge" || q.op == "readAudit", 400)
		case "cursor":
			require(q.op == "readAccessMatrix" || q.op == "readOverview" || strings.HasPrefix(q.op, "list") || q.op == "inspectTickets" || q.op == "readChanges" || q.op == "searchKnowledge" || q.op == "readAudit", 400)
		case "kind", "sort", "decisionKind":
			if k == "kind" && q.op == "readOverview" {
				choices(v, "direct escalated required_vote reply execute review")
				continue
			}
			require(q.op == "listDecisions", 400)
		case "role", "phase":
			require(q.op == "readAgentRules", 400)
		case "state":
			if q.op == "readAgentRules" {
				choices(v, "draft active")
				continue
			}
			require(q.op == "listTicketJobs", 400)
			choices(v, "pending leased completed failed cancelled reconciling quarantined")
		case "eventId":
			require(q.op == "listTicketJobs", 400)
		case "operationId":
			require(q.op == "listTicketReceipts" && uuid7.MatchString(v[0]), 400)
		case "filter":
			require(q.op == "readBoard", 400)
			choices(v, "all mine exception requires_me")
		case "include":
			if q.op == "readOverview" {
				require(v[0] == "alerts", 400)
			} else {
				require(q.op == "readBoard", 400)
				choices(strings.Split(v[0], ","), "responsibility health")
			}
		case "groupId", "workspaceIds":
			require(q.op == "readAccessMatrix", 400)
		case "search":
			if q.op == "readAccessMatrix" || q.op == "listOrganizationGroups" {
				require(utf8.ValidString(v[0]) && utf8.RuneCountInString(v[0]) <= 128 && !strings.ContainsRune(v[0], 0), 400)
				continue
			}
			require(q.op == "readBoard" && utf8.RuneCountInString(v[0]) <= 200 && utf8.ValidString(v[0]) && !strings.ContainsRune(v[0], 0), 400)
		case "keyword":
			require(q.op == "listTickets" || q.op == "searchKnowledge", 400)
		case "reportedByMe", "overdue", "criticalOrOverdue", "awaitingHuman", "sourceKind", "connectionId", "projectRef", "sourceState", "control", "progress", "issueType", "label", "priority", "component", "status", "assigneeId", "unread", "replyNeeded":
			require(q.op == "listTickets", 400)
		default:
			require(false, 400)
		}
	}
	if q.op == "readReport" {
		q.reportWindow()
	}
	if q.op == "uploadContent" {
		q.binary, e = io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
		require(e == nil, 413)
		q.input = object{"digest": digest(string(q.binary))}
		return
	}
	b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	require(e == nil, 413)
	require(utf8.Valid(b), 400)
	if q.op == "exchangeDesktopCode" {
		q.parseExchange(b)
		return
	}
	if q.op == "probeConnection" {
		require(len(b) == 0, 400)
		return
	}
	if q.op == "startPublicReport" {
		require(len(b) == 0 && len(r.Header.Values("Authorization")) == 0, 400)
		return
	}
	if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" {
		dec := json.NewDecoder(bytes.NewReader(b))
		switch q.op {
		case "setNotificationPreferences":
			dec.UseNumber()
			q.input = workflowObject(decodeValue(dec, 0, true))
		case "decideDesktopGrant", "actOnWorkItemV2", "voteDecisionV2", "lookupOperationReceipt", "postThreadMessage", "createAnnotation", "importAnnotations", "updateAnnotation", "actOnAnnotation", "replaceReviewProgress", "claimWorkItemV2", "confirmAgentAcceptanceV2", "reportRunEventV2",
			"planDelivery", "actOnDelivery", "decideDelivery", "reportDeliveryEvidence", "previewRuleChange", "applyRuleChange", "proposeMemory", "reviewMemory", "exportMarkdown", "supplementRunContext", "recordRunHandoff", "controlRun", "reportRunEvent", "previewAgentChange", "applyAgentChange", "trialAgentBinding", "createSkillVersion", "claimWorkItem", "confirmAgentAcceptance",
			"saveWorkflowDraft", "validateWorkflowDraft", "publishWorkflowVersion", "previewWorkflowTransfer", "transferTicketWorkflow":
			dec.UseNumber()
			q.input = workflowObject(workflowValue(dec, 0))
		default:
			q.input = readObject(dec, 0, rpc)
		}
		_, e = dec.Token()
		require(e == io.EOF, 400)
	} else {
		require(len(b) == 0, 400)
	}
}

// Decode each key once, including nested confirmation policy fields.
func readObject(d *json.Decoder, depth int, rpc bool) object {
	t, e := d.Token()
	require(depth < 6 && e == nil && t == json.Delim('{'), 400)
	m := object{}
	for d.More() {
		key, e := d.Token()
		k, ok := key.(string)
		_, exists := m[k]
		require(e == nil && ok && !exists, 400)
		var raw json.RawMessage
		require(d.Decode(&raw) == nil, 400)
		integer := depth == 0 && slices.Contains([]string{"deliveryRevision", "days", "intervalSeconds", "size", "instructionRevision", "concurrency", "leaseToken", "exitCode",
			"version", "policyVersion", "maxTokens", "maxCost", "maxRounds", "questionsPerRound", "autoScore", "maxRisk", "maxAttempts", "minutes", "maxParallel", "tokenBudget", "costLimit", "tokenLimit", "priority"}, k) ||
			(depth == 2 || depth == 3) && k == "sequence" || depth == 1 && k == "revision" || depth == 2 && (k == "controlVersion" || k == "round") ||
			(depth == 2 || depth == 3) && k == "revision" ||
			depth == 1 && (k == "controlVersion" || k == "round" || k == "riskFloor" || k == "priority" || k == "tokenLimit" || k == "costLimit")
		rpcInteger := rpc && (depth == 0 && k == "id" ||
			depth == 2 && (k == "leaseToken" || k == "limit") ||
			depth == 5 && k == "score")
		if depth == 0 && k == "engineering" {
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			m[k] = workflowObject(workflowValue(decoder, 0))
			continue
		}
		if (integer || rpcInteger) && raw[0] != '"' {
			var n *int64
			require(json.Unmarshal(raw, &n) == nil && n != nil, 400)
			m[k] = *n
			continue
		}
		if rpc && depth == 2 && k == "cursor" && string(raw) == `""` {
			m[k] = ""
			continue
		}
		if depth == 1 && k == "minimumConfidence" {
			var confidence *float64
			require(json.Unmarshal(raw, &confidence) == nil && confidence != nil, 400)
			m[k] = *confidence
			continue
		}
		if depth == 1 && k == "reminderDays" {
			var days []int
			require(raw[0] == '[' && json.Unmarshal(raw, &days) == nil, 400)
			seen := map[int]bool{}
			for _, day := range days {
				require(day > 0 && !seen[day], 400)
				seen[day] = true
			}
			m[k] = days
			continue
		}
		if depth == 1 && k == "expireAfterDays" {
			var days *int
			require(json.Unmarshal(raw, &days) == nil && (days == nil || *days > 0), 400)
			m[k] = days
			continue
		}
		switch raw[0] {
		case '{':
			m[k] = readObject(json.NewDecoder(bytes.NewReader(raw)), depth+1, rpc)
		case '[':
			if depth == 0 && (k == "rules" || k == "routes" || k == "candidates" || k == "bases") || depth == 1 && (k == "routes" || k == "results" || k == "repositoryBases" || k == "publicResults") {
				arr := json.NewDecoder(bytes.NewReader(raw))
				_, err := arr.Token()
				check(err)
				items := []object{}
				for arr.More() {
					items = append(items, readObject(arr, depth+1, rpc))
				}
				m[k] = items
				continue
			}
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
		case "bases", "rules":
			a, ok := v.([]object)
			require(ok && len(a) > 0, 400)
		case "userIds", "workspaceIds", "coverage", "actions", "stack", "dependencies", "sources", "modules", "keywords", "roles", "scopes", "labels", "publicResultIds", "attachmentIds", "ticketIds", "sourceRefs":
			_, ok := v.([]string)
			require(ok, 400)
		case "days", "intervalSeconds", "size", "limit", "riskFloor":
			_, ok := v.(int64)
			require(ok, 400)
		case "defaults", "manual", "environment", "params", "arguments", "report", "acceptance", "delivery", "clientInfo", "capabilities":
			_, ok := v.(object)
			require(ok, 400)
		case "confirmationPolicy":
			policy, ok := v.(object)
			require(ok && len(policy) == 2 && policy["expireAfterDays"] != nil && policy["reminderDays"] != nil, 400)
		case "held", "enabled", "preventAutoClose", "shared", "publicReporting", "autoTriage":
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

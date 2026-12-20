package airedale_test

import (
	"airedale/crossqa"
	"bytes"
	"collie/internal/intake"
	"collie/internal/integration/airedale"
	"collie/internal/queue"
	"collie/internal/source"
	"collie/internal/ticket"
	"collie/internal/workspace"
	"crypto/sha256"
	"dbcheck"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type messageAttempt struct {
	key, etag, receipt, commentID string
	body                          [32]byte
	status                        int
	truncated                     bool
}

// Capture the real R3 response and truncate it once, after the handler has
// committed the operation. All requests travel over the original HTTPS path.
// Comparisons use in-memory values; logs contain only outcomes and counts.
type commentTrace struct {
	mu       sync.Mutex
	dropKey  string
	attempts []messageAttempt
}

func (c *commentTrace) arm(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropKey = key
}

func (c *commentTrace) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.attempts)
}

func (c *commentTrace) forKey(key string) []messageAttempt {
	c.mu.Lock()
	defer c.mu.Unlock()
	var result []messageAttempt
	for _, a := range c.attempts {
		if a.key == key {
			result = append(result, a)
		}
	}
	return result
}

func (c *commentTrace) wrap(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/messages") {
			handler.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "QA request read failed", 500)
			return
		}
		r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, r)
		attempt := messageAttempt{
			key:    r.Header.Get("Idempotency-Key"),
			etag:   r.Header.Get("If-Match"),
			body:   sha256.Sum256(body),
			status: out.Code,
		}
		if out.Code == http.StatusAccepted {
			var receipt struct{ OperationID, ResourceID string }
			if json.Unmarshal(out.Body.Bytes(), &receipt) == nil {
				attempt.receipt, attempt.commentID = receipt.OperationID, receipt.ResourceID
			}
		}
		c.mu.Lock()
		if c.dropKey == attempt.key && attempt.receipt != "" {
			attempt.truncated = true
			c.dropKey = ""
		}
		c.attempts = append(c.attempts, attempt)
		c.mu.Unlock()
		for name, values := range out.Header() {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		payload := out.Body.Bytes()
		if attempt.truncated {
			// A partial 202 response prevents an implicit transport retry
			// and forces the durable Outbox reconciliation path.
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.Header().Set("Connection", "close")
			payload = payload[:len(payload)/2]
		}
		w.WriteHeader(out.Code)
		w.Write(payload)
	})
}

type collieAPI struct {
	server             *httptest.Server
	workspace, session string
}

func (c collieAPI) call(t *testing.T, want int, method, path, key, tag string, input object) response {
	t.Helper()
	var body bytes.Buffer
	if input != nil {
		must(t, "encode Collie request", json.NewEncoder(&body).Encode(input))
	}
	req, err := http.NewRequestWithContext(t.Context(), method, c.server.URL+"/api/v1/workspaces/"+c.workspace+path, &body)
	must(t, "build Collie request", err)
	req.Header.Set("Authorization", "Bearer "+c.session)
	if method != "GET" {
		if key == "" {
			key = newID()
		}
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Content-Type", "application/json")
	}
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	res, err := c.server.Client().Do(req)
	must(t, "Collie HTTPS request", err)
	defer res.Body.Close()
	result := response{tag: res.Header.Get("ETag")}
	must(t, "decode Collie response", json.NewDecoder(res.Body).Decode(&result.body))
	if res.StatusCode != want {
		code, _ := result.body["code"].(string)
		t.Fatalf("Collie %s: HTTP %d (%s), expected %d", method, res.StatusCode, code, want)
	}
	return result
}

type outboxObservation struct {
	revision, etag, input, state, remote string
	attempts, comments, rows             int
	delivered                            bool
	available                            time.Time
}

func observeOutbox(t *testing.T, scope source.Scope, op string) outboxObservation {
	t.Helper()
	var o outboxObservation
	must(t, "read real Outbox and receipt", scope.Within(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "select o.payload->>'sourceRevision',o.payload->>'sourceETag',o.payload->>'inputRevision',r.state,coalesce(r.external_ref,''),o.attempts,o.delivered_at is not null,o.available_at,(select count(*) from ticket_comments where comment_ref=$1),(select count(*) from outbox_events where event_key=$1) from operation_receipts r join outbox_events o on o.event_key=r.id::text where r.id::text=$1", op).
			Scan(&o.revision, &o.etag, &o.input, &o.state, &o.remote, &o.attempts, &o.delivered, &o.available, &o.comments, &o.rows)
	}))
	return o
}

type queuedReply struct {
	comment       source.Comment
	key, localTag string
	path          string
}

func (q queuedReply) input() object {
	return object{"body": q.comment.Body, "visibility": "public"}
}

func enqueueReply(t *testing.T, c collieAPI, scope source.Scope, localID string, ref source.Reference, snap source.Snapshot, body string) queuedReply {
	t.Helper()
	path := "/tickets/" + localID
	current := c.call(t, 200, "GET", path, "", "", nil)
	require(t, current.body["sourceRevision"] == snap.Version && source.StrongETag(current.tag) && current.tag != snap.ETag, "Collie local precondition / source revision")
	q := queuedReply{
		comment:  source.Comment{Reference: ref, Version: snap.Version, ETag: snap.ETag, Body: body, Staff: true},
		key:      newID(),
		localTag: current.tag,
		path:     path,
	}
	accepted := c.call(t, 202, "POST", path+"/messages", q.key, q.localTag, q.input())
	require(t, accepted.body["state"] == "accepted" && accepted.body["resourceId"] == localID, "Collie accepted receipt")
	q.comment.Operation = field(t, accepted.body, "operationId")
	o := observeOutbox(t, scope, q.comment.Operation)
	require(t, o.revision == snap.Version && o.etag == snap.ETag && o.input == current.body["inputRevision"] &&
		o.state == "accepted" && o.attempts == 0 && !o.delivered && o.comments == 1 && o.rows == 1,
		"Outbox stored original source revision and quoted ETag")
	return q
}

func readFixedSnapshot(t *testing.T, api sourceAPI, reader airedale.Reader, ref source.Reference, path, delegated, revision string) source.Snapshot {
	t.Helper()
	raw := api.call(t, 200, "GET", path, delegated, "", nil)
	snap, err := reader.Read(t.Context(), ref)
	must(t, "read actual source ticket", err)
	require(t, snap.TicketID == ref.ExternalID && snap.Version == revision && snap.Version == raw.body["version"] &&
		snap.ETag == raw.tag && source.StrongETag(snap.ETag) && snap.ETag != strconv.Quote(snap.Version) &&
		snap.Description == raw.body["description"] && snap.Control == raw.body["control"], "separate business revision and wire ETag")
	t.Logf("HTTP 200; source revision=%s; original quoted ETag length=%d and distinct from revision", snap.Version, len(snap.ETag))
	return snap
}

func pollPage(t *testing.T, sync intake.Sync, reader airedale.Reader, ref source.Reference, cursor string, kinds, revisions []string) (source.Page, []intake.Result) {
	t.Helper()
	page, err := reader.Changes(t.Context(), ref, cursor)
	must(t, "read actual changes", err)
	require(t, len(page.Changes) == len(kinds) && len(kinds) == len(revisions) && page.NextCursor != "", "source changes page size and cursor")
	for i, change := range page.Changes {
		require(t, change.TicketID == ref.ExternalID && change.Kind == kinds[i] && change.SourceRevision == revisions[i] &&
			change.EventID != "" && !change.OccurredAt.IsZero(), "real change fields")
	}
	must(t, "Pull actual source changes", sync.Pull(t.Context(), ""))
	var results []intake.Result
	for _, change := range page.Changes {
		result, err := sync.Lookup(t.Context(), intake.Poll, change)
		must(t, "lookup durable event receipt", err)
		require(t, result.Receipt != "" && result.Ticket != "" && result.Version != "" && result.Job == "", "durable manual intake")
		results = append(results, result)
	}
	var saved string
	must(t, "read persisted cursor", sync.Scope.Within(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "select cursor from source_cursors where binding_id=$1 and stream='changes'", sync.Binding).Scan(&saved)
	}))
	require(t, saved == page.NextCursor, "cursor committed after event receipts")
	t.Logf("Pull and durable receipt lookup succeeded; events=%d, source revisions=%v", len(results), revisions)
	return page, results
}

func collieCurrent(t *testing.T, c collieAPI, localID string, snap source.Snapshot, inputRevision string) response {
	t.Helper()
	res := c.call(t, 200, "GET", "/tickets/"+localID, "", "", nil)
	require(t, res.body["externalId"] == snap.TicketID && res.body["sourceRevision"] == snap.Version &&
		res.body["inputRevision"] == inputRevision && res.body["description"] == snap.Description &&
		res.body["reporterRef"] == snap.ReporterRef, "Collie current source snapshot")
	return res
}

func expectFailedDelivery(t *testing.T, worker queue.Store, adapter airedale.Reader, trace *commentTrace, reply queuedReply, want error) {
	t.Helper()
	before := trace.count()
	err := worker.Deliver(t.Context(), adapter)
	o := observeOutbox(t, worker.Scope, reply.comment.Operation)
	kind := errorKind(err)
	if errors.Is(err, queue.ErrFenced) {
		kind = "queue.ErrFenced"
	}
	t.Logf("Deliver=%s; receipt=%s; attempts=%d; additional source POST=%d", kind, o.state, o.attempts, trace.count()-before)
	require(t, errors.Is(err, want) && o.state == "failed" && o.attempts == 1 && !o.delivered && o.remote == "" && trace.count() == before, "stale or unauthorized delivery was not fenced")
}

func expectNoDelivery(t *testing.T, worker queue.Store, adapter airedale.Reader, wire *wire) {
	t.Helper()
	before := wire.calls.Load()
	err := worker.Deliver(t.Context(), adapter)
	t.Logf("Deliver no eligible row=%t; additional source HTTPS=%d", errors.Is(err, pgx.ErrNoRows), wire.calls.Load()-before)
	require(t, errors.Is(err, pgx.ErrNoRows) && wire.calls.Load() == before, "unexpected eligible Outbox delivery")
}

func TestR3R4FixedCross(t *testing.T) {
	require(t, os.Getenv("R4_CROSS_QA_FRESH") == "1", "run only through reproduce.sh")
	ctx := t.Context()
	airDB, err := pgxpool.New(ctx, "host=127.0.0.1 user=airedale_app dbname=airedale sslmode=disable")
	must(t, "open Airedale app database", err)
	defer airDB.Close()
	collieDB, err := pgxpool.New(ctx, "host=127.0.0.1 user=collie_app dbname=collie sslmode=disable")
	must(t, "open Collie app database", err)
	defer collieDB.Close()
	t.Setenv("DB_MANIFEST", "air-manifest.json")
	must(t, "Airedale pinned manifest", dbcheck.Verify(ctx, airDB, "airedale", "air-manifest.json"))
	must(t, "Collie pinned manifest", dbcheck.Verify(ctx, collieDB, "collie", "collie-manifest.json"))
	t.Log("both app roles passed pinned Flyway V1 history, schema and privilege checks")

	adminPass, reporterPass := uuid.NewString(), uuid.NewString()
	fixture, err := crossqa.New(ctx, airDB, adminPass, reporterPass)
	must(t, "R3 bootstrap and handler", err)
	w := &wire{}
	trace := &commentTrace{}
	server := httptest.NewTLSServer(w.wrap(trace.wrap(fixture.Handler)))
	defer server.Close()
	certPath := filepath.Join(t.TempDir(), "loopback-ca.pem")
	must(t, "write loopback trust anchor", os.WriteFile(certPath,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	t.Setenv("SSL_CERT_FILE", certPath)
	t.Setenv("SSL_CERT_DIR", t.TempDir())
	air := sourceAPI{server}
	login := func(name, pass string) string {
		return field(t, air.call(t, 200, "POST", "/auth/local", "", "", object{"login": name, "password": pass}).body, "accessToken")
	}
	admin, reporter := login("qa-admin", adminPass), login("qa-reporter", reporterPass)
	airWorkspace := "/workspaces/" + fixture.Workspace
	memberPath := airWorkspace + "/members/" + fixture.ServiceMember
	member := air.call(t, 200, "GET", memberPath, admin, "", nil)
	actor := field(t, member.body, "memberId")
	air.call(t, 200, "PUT", memberPath, admin, member.tag, object{"state": "active", "roles": []string{"viewer"}})
	grant := air.call(t, 200, "POST", airWorkspace+"/tokens", admin, "", object{
		"kind": "service", "memberId": actor,
		"scopes": []string{"changes:read", "tickets:read", "messages:write"}, "expiresAt": time.Now().Add(time.Hour).UTC(),
	})
	delegated := field(t, grant.body, "accessToken")
	scope, binding, grantID, ref := seedCollie(t, collieDB, server.URL, fixture.Workspace, actor)
	adapter := airedale.Reader{Origin: server.URL, TokenDir: t.TempDir()}
	tokenDir := filepath.Join(adapter.TokenDir, ref.Connection)
	must(t, "private delegated account directory", os.Mkdir(tokenDir, 0700))
	must(t, "private delegated credential", os.WriteFile(filepath.Join(tokenDir, fmt.Sprintf("%x", sha256.Sum256([]byte(actor)))), []byte(delegated), 0600))
	// Synthetic administrator session. All ticket, Outbox and grant mutations
	// below use the actual Collie handlers or worker entry points.
	session := uuid.NewString()
	hash := sha256.Sum256([]byte(session))
	must(t, "seed Collie QA administrator session", scope.Within(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "update organization_members set role='admin' where user_id=$1", scope.User); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "insert into credentials(id,user_id,kind,digest,expires_at) values($1,$2,'session',$3,now()+interval '15 minutes')",
			newID(), scope.User, base64.RawURLEncoding.EncodeToString(hash[:]))
		return err
	}))
	mux := http.NewServeMux()
	ticket.Register(mux, collieDB, ticket.Config{Reader: adapter, UploadDir: t.TempDir()})
	workspace.RegisterConnections(mux, collieDB)
	collieServer := httptest.NewTLSServer(mux)
	defer collieServer.Close()
	collie := collieAPI{server: collieServer, workspace: scope.Workspace, session: session}
	sync := intake.Sync{Scope: scope, Binding: binding, Reader: adapter}
	worker := queue.Store{Scope: scope, Reader: adapter, TTL: 10 * time.Second, MaxAttempts: 2}

	created := air.call(t, 202, "POST", airWorkspace+"/tickets", reporter, "", object{"summary": "Synthetic report", "description": "Initial evidence"})
	ref.ExternalID = field(t, created.body, "resourceId")
	path := airWorkspace + "/tickets/" + ref.ExternalID
	var cursor, localID string
	var snap source.Snapshot
	require(t, t.Run("read_intake_and_replay", func(t *testing.T) {
		snap = readFixedSnapshot(t, air, adapter, ref, path, delegated, "1")
		page, results := pollPage(t, sync, adapter, ref, "", []string{"ticket.created"}, []string{"1"})
		cursor, localID = page.NextCursor, results[0].Ticket
		replay, err := adapter.Changes(t.Context(), ref, "")
		must(t, "same source changes page", err)
		require(t, reflect.DeepEqual(page, replay), "same source event page")
		duplicate, err := sync.Receive(t.Context(), intake.Poll, page.Changes[0], false)
		must(t, "duplicate intake event", err)
		require(t, duplicate == results[0], "source event receipt changed")
		must(t, "empty continuation Pull", sync.Pull(t.Context(), ""))
		require(t, countIntake(t, scope) == (counts{tickets: 1, versions: 1, events: 1, receipts: 1, cursors: 1}), "one ticket/version/event/receipt/cursor")
		collieCurrent(t, collie, localID, snap, "i1")
		t.Log("source event and intake receipt replay unchanged; persisted counts=1/1/1/1/1; Collie ticket HTTP 200")
	}), "intake prerequisite")

	t.Run("same_revision_changed_etag", func(t *testing.T) {
		pending := enqueueReply(t, collie, scope, localID, ref, snap, "Waiting on original ETag")
		current := air.call(t, 200, "GET", path, admin, "", nil)
		air.call(t, 202, "POST", path+"/messages", admin, current.tag, object{"body": "Synthetic private note", "visibility": "internal"})
		changed := readFixedSnapshot(t, air, adapter, ref, path, delegated, "1")
		require(t, changed.ETag != snap.ETag && changed.Version == snap.Version, "ETag drift without business revision")
		empty, err := adapter.Changes(t.Context(), ref, cursor)
		must(t, "internal activity changes stream", err)
		require(t, len(empty.Changes) == 0 && empty.NextCursor == cursor, "internal note leaked source event")
		expectFailedDelivery(t, worker, adapter, trace, pending, queue.ErrFenced)
		require(t, len(air.messages(t, path, reporter)) == 0, "stale ETag produced a public message")
		snap = changed
		t.Log("same source revision, distinct new ETag, zero public source events/writes")
	})

	require(t, t.Run("supplement_invalidates_pending", func(t *testing.T) {
		pending := enqueueReply(t, collie, scope, localID, ref, snap, "Waiting on original revision")
		current := air.call(t, 200, "GET", path, reporter, "", nil)
		air.call(t, 200, "PATCH", path, reporter, current.tag, object{"summary": "Synthetic report", "description": "Additional evidence"})
		snap = readFixedSnapshot(t, air, adapter, ref, path, delegated, "2")
		expectFailedDelivery(t, worker, adapter, trace, pending, queue.ErrFenced)
		page, results := pollPage(t, sync, adapter, ref, cursor, []string{"ticket.updated"}, []string{"2"})
		require(t, results[0].Ticket == localID, "supplement created another ticket")
		cursor = page.NextCursor
		collieCurrent(t, collie, localID, snap, "i2")

		pending = enqueueReply(t, collie, scope, localID, ref, snap, "Waiting before public supplement")
		current = air.call(t, 200, "GET", path, reporter, "", nil)
		added := air.call(t, 202, "POST", path+"/messages", reporter, current.tag, object{"body": "Reporter supplement", "visibility": "public"})
		snap = readFixedSnapshot(t, air, adapter, ref, path, delegated, "3")
		page, results = pollPage(t, sync, adapter, ref, cursor, []string{"comment.created"}, []string{"3"})
		require(t, results[0].Ticket == localID && page.Changes[0].CommentID == added.body["resourceId"], "supplement event linkage")
		cursor = page.NextCursor
		collieCurrent(t, collie, localID, snap, "i3")
		o := observeOutbox(t, scope, pending.comment.Operation)
		require(t, o.state == "failed" && o.attempts == 0 && !o.delivered, "input change did not stop pending receipt")
		expectNoDelivery(t, worker, adapter, w)
		require(t, len(air.messages(t, path, reporter)) == 1, "supplement produced unexpected source reply")
		t.Log("business revisions 1->2->3 and input revisions i1->i2->i3; pending replies failed before and after Pull")
	}), "supplement prerequisite")

	var posted queuedReply
	require(t, t.Run("outbox_reconcile_same_key", func(t *testing.T) {
		before := len(air.messages(t, path, reporter))
		posted = enqueueReply(t, collie, scope, localID, ref, snap, "QA reply delivered through Outbox")
		repeated := collie.call(t, 202, "POST", posted.path+"/messages", posted.key, posted.localTag, posted.input())
		require(t, repeated.body["operationId"] == posted.comment.Operation, "Collie client replay changed receipt")
		o := observeOutbox(t, scope, posted.comment.Operation)
		require(t, o.rows == 1 && o.comments == 1 && o.state == "accepted", "Collie client replay duplicated Outbox")
		require(t, len(air.messages(t, path, reporter)) == before, "acceptance wrote source before worker delivery")
		trace.arm(posted.comment.Operation)
		err := worker.Deliver(t.Context(), adapter)
		first := observeOutbox(t, scope, posted.comment.Operation)
		require(t, errors.Is(err, source.Unknown) && first.state == "reconciling" && first.attempts == 1 && !first.delivered, "lost response not durably reconciling")
		require(t, len(air.messages(t, path, reporter)) == before+1, "source write did not commit before response loss")
		records := trace.forKey(posted.comment.Operation)
		require(t, len(records) == 1 && records[0].status == 202 && records[0].truncated && records[0].receipt != "" &&
			records[0].etag == posted.comment.ETag, "first committed source request")
		t.Log("Collie HTTP 202 replay shared one Outbox row; original sourceRevision and ETag persisted; first source HTTP 202 committed, response truncated; receipt reconciling attempts=1")

		// The source has advanced, while the persisted Outbox still holds the
		// original precondition. A fresh worker uses the actual retry schedule.
		advanced := readFixedSnapshot(t, air, adapter, ref, path, delegated, "4")
		require(t, advanced.ETag != posted.comment.ETag, "source advanced after first write")
		if delay := time.Until(first.available) + 50*time.Millisecond; delay > 0 {
			time.Sleep(delay)
		}
		restart := queue.Store{Scope: scope, Reader: adapter, TTL: 10 * time.Second, MaxAttempts: 2}
		must(t, "new worker reconciles original key", restart.Deliver(t.Context(), adapter))
		finished := observeOutbox(t, scope, posted.comment.Operation)
		records = trace.forKey(posted.comment.Operation)
		require(t, len(records) == 2 && records[0].key == records[1].key &&
			records[0].etag == records[1].etag && records[0].etag == posted.comment.ETag &&
			records[0].body == records[1].body && records[0].receipt == records[1].receipt &&
			records[0].commentID == records[1].commentID && records[1].status == 202 && !records[1].truncated, "same-key source replay wire and receipt")
		require(t, finished.state == "recorded" && finished.attempts == 2 && finished.delivered &&
			finished.remote == records[0].receipt && finished.revision == posted.comment.Version &&
			finished.etag == posted.comment.ETag && finished.comments == 1 && finished.rows == 1, "durable recorded Outbox receipt")
		messages := air.messages(t, path, reporter)
		require(t, len(messages) == before+1, "replay duplicated source message")
		linked := false
		for _, item := range messages {
			message := item.(map[string]any)
			if message["operationId"] == finished.remote {
				require(t, message["commentId"] == records[0].commentID && message["body"] == posted.comment.Body &&
					message["visibility"] == "public" && message["authorKind"] == "service", "visible source reply linked to receipt")
				linked = true
			}
		}
		require(t, linked, "recorded receipt absent from source")
		expectNoDelivery(t, restart, adapter, w)
		page, results := pollPage(t, sync, adapter, ref, cursor, []string{"comment.created"}, []string{"4"})
		require(t, page.Changes[0].CommentID == records[0].commentID && results[0].Ticket == localID, "source echo linkage")
		cursor, snap = page.NextCursor, advanced
		collieCurrent(t, collie, localID, snap, "i4")
		receipt := collie.call(t, 200, "GET", "/operations/"+posted.comment.Operation, "", "", nil)
		require(t, receipt.body["state"] == "recorded" && receipt.body["externalRef"] == finished.remote &&
			receipt.body["deliveryAttempts"] == float64(2) && receipt.body["deliveredAt"] != nil, "public Collie recorded receipt")
		changed := posted.comment
		changed.Body = "Different synthetic body"
		denied(t, "same key, different body", send(t, adapter, w, changed, true), 409)
		stale := posted.comment
		stale.Operation = newID()
		denied(t, "new key, old strong ETag", send(t, adapter, w, stale, false), 412)
		require(t, len(air.messages(t, path, reporter)) == before+1, "negative replay wrote extra message")
		t.Logf("new worker returned same source receipt; key/body/original quoted ETag match; attempts=2, delivered=true; source public messages=%d->%d, one linked event", before, len(messages))
	}), "successful Outbox prerequisite")

	require(t, t.Run("source_takeover", func(t *testing.T) {
		before := len(air.messages(t, path, reporter))
		pending := enqueueReply(t, collie, scope, localID, ref, snap, "Waiting before source takeover")
		current := air.call(t, 200, "GET", path, admin, "", nil)
		air.call(t, 200, "POST", path+"/actions", admin, current.tag, object{"action": "takeover"})
		taken := readFixedSnapshot(t, air, adapter, ref, path, delegated, "5")
		require(t, taken.Control == "manual_takeover", "source manual takeover projection")
		expectFailedDelivery(t, worker, adapter, trace, pending, queue.ErrFenced)
		fresh := source.Comment{Reference: ref, Operation: newID(), Version: taken.Version, ETag: taken.ETag, Body: "Blocked source reply", Staff: true}
		denied(t, "fresh write after source takeover", send(t, adapter, w, fresh, false), 409)
		denied(t, "old receipt after source takeover", send(t, adapter, w, posted.comment, true), 409)
		require(t, len(air.messages(t, path, reporter)) == before, "takeover changed source message count")

		// Test source-side fencing before the notification is pulled. Release
		// the source and then catch up both real change events.
		current = air.call(t, 200, "GET", path, admin, "", nil)
		air.call(t, 200, "POST", path+"/actions", admin, current.tag, object{"action": "release"})
		snap = readFixedSnapshot(t, air, adapter, ref, path, delegated, "6")
		require(t, snap.Control == "active", "source released")
		page, results := pollPage(t, sync, adapter, ref, cursor, []string{"ticket.updated", "ticket.updated"}, []string{"5", "6"})
		require(t, results[0].Ticket == localID && results[1].Ticket == localID, "source control events changed ticket")
		cursor = page.NextCursor
		collieCurrent(t, collie, localID, snap, "i5")
		t.Log("source takeover fenced queued reply before sync; source release and both changes consumed")
	}), "active source prerequisite")

	t.Run("collie_takeover", func(t *testing.T) {
		// A second actual source report allows local takeover to remain in
		// effect while the first ticket is used for independent revocation.
		created := air.call(t, 202, "POST", airWorkspace+"/tickets", reporter, "", object{"summary": "Synthetic takeover", "description": "Second synthetic report"})
		secondRef := ref
		secondRef.ExternalID = field(t, created.body, "resourceId")
		secondPath := airWorkspace + "/tickets/" + secondRef.ExternalID
		secondSnap := readFixedSnapshot(t, air, adapter, secondRef, secondPath, delegated, "1")
		page, results := pollPage(t, sync, adapter, secondRef, cursor, []string{"ticket.created"}, []string{"1"})
		cursor = page.NextCursor
		secondID := results[0].Ticket
		require(t, secondID != localID, "distinct Collie ticket")
		pending := enqueueReply(t, collie, scope, secondID, secondRef, secondSnap, "Waiting before Collie takeover")
		current := collie.call(t, 200, "GET", pending.path, "", "", nil)
		collie.call(t, 202, "POST", pending.path+"/actions", "", current.tag, object{"action": "takeover"})
		taken := collie.call(t, 200, "GET", pending.path, "", "", nil)
		o := observeOutbox(t, scope, pending.comment.Operation)
		require(t, taken.body["control"] == "manual_takeover" && o.state == "failed" && o.attempts == 0 && !o.delivered, "Collie takeover did not stop accepted receipt")
		expectNoDelivery(t, worker, adapter, w)
		collie.call(t, 409, "POST", pending.path+"/messages", "", taken.tag, object{"body": "Blocked Collie reply", "visibility": "public"})
		require(t, len(air.messages(t, secondPath, reporter)) == 0, "local takeover wrote to source")
		t.Log("Collie takeover HTTP 202, control=manual_takeover; pending receipt failed, attempts=0; subsequent write HTTP 409")
	})

	var grantPending queuedReply
	require(t, t.Run("source_token_revoked", func(t *testing.T) {
		before := len(air.messages(t, path, reporter))
		pending := enqueueReply(t, collie, scope, localID, ref, snap, "Waiting before token revocation")
		grantPending = enqueueReply(t, collie, scope, localID, ref, snap, "Waiting before grant revocation")
		tokenPath := airWorkspace + "/tokens/" + field(t, grant.body, "tokenId")
		token := air.call(t, 200, "GET", tokenPath, admin, "", nil)
		air.call(t, 200, "DELETE", tokenPath, admin, token.tag, nil)
		calls := w.calls.Load()
		expectFailedDelivery(t, worker, adapter, trace, pending, source.Hidden)
		require(t, w.calls.Load() == calls+1 && w.status.Load() == 401, "worker did not reach actual revoked source read")
		require(t, observeOutbox(t, scope, grantPending.comment.Operation).state == "accepted", "second independent pending reply")
		_, err := adapter.Read(t.Context(), ref)
		t.Logf("Read HTTP=%d, adapter=%s", w.status.Load(), errorKind(err))
		require(t, errors.Is(err, source.Hidden) && w.status.Load() == 401, "revoked source read")
		beforePull := countIntake(t, scope)
		calls = w.calls.Load()
		err = sync.Pull(t.Context(), "")
		t.Logf("Pull HTTP=%d, adapter=%s", w.status.Load(), errorKind(err))
		require(t, errors.Is(err, source.Unknown) && w.status.Load() == 401 && w.calls.Load() == calls+1 &&
			countIntake(t, scope) == beforePull, "revoked source changes / cursor")
		fresh := source.Comment{Reference: ref, Operation: newID(), Version: snap.Version, ETag: snap.ETag, Body: "Blocked revoked reply", Staff: true}
		denied(t, "fresh write after source revocation", send(t, adapter, w, fresh, false), 401)
		denied(t, "old receipt after source revocation", send(t, adapter, w, posted.comment, true), 401)
		collie.call(t, 404, "GET", posted.path, "", "", nil)
		collie.call(t, 404, "GET", "/operations/"+posted.comment.Operation, "", "", nil)
		collie.call(t, 404, "POST", posted.path+"/messages", posted.key, posted.localTag, posted.input())
		require(t, len(air.messages(t, path, reporter)) == before, "source revocation changed source message count")
		t.Log("Collie ticket, receipt lookup and original client operation replay HTTP 404 after source Token revocation")
	}), "source revocation prerequisite")

	t.Run("collie_grant_revoked", func(t *testing.T) {
		before := w.calls.Load()
		path := "/connection-grants/" + grantID
		current := collie.call(t, 200, "GET", path, "", "", nil)
		revoked := collie.call(t, 200, "DELETE", path, "", current.tag, nil)
		require(t, revoked.body["state"] == "recorded", "public grant revocation receipt")
		after := collie.call(t, 200, "GET", path, "", "", nil)
		require(t, after.body["revokedAt"] != nil, "grant revoked projection")
		expectFailedDelivery(t, worker, adapter, trace, grantPending, queue.ErrFenced)
		err := sync.Pull(t.Context(), "")
		require(t, errors.Is(err, source.Hidden), "revoked grant allowed Pull")
		collie.call(t, 404, "GET", grantPending.path, "", "", nil)
		require(t, w.calls.Load() == before, "revoked Collie grant reached source")
		t.Log("grant revocation HTTP 200; queued receipt failed and Pull denied; additional source HTTPS=0")
	})
	t.Log("Completed revised independent protocol QA")
}

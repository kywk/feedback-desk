package airedale_test

import (
	"airedale/crossqa"
	"bytes"
	"collie/internal/intake"
	"collie/internal/integration/airedale"
	"collie/internal/source"
	"crypto/sha256"
	"dbcheck"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type object = map[string]any

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func errorKind(err error) string {
	var pgerr *pgconn.PgError
	switch {
	case err == nil:
		return "nil"
	case errors.Is(err, source.Hidden):
		return "source.Hidden"
	case errors.Is(err, source.Unknown):
		return "source.Unknown"
	case errors.As(err, &pgerr):
		return "SQLSTATE " + pgerr.Code
	default:
		return fmt.Sprintf("%T", err)
	}
}

func must(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %s", step, errorKind(err))
	}
}

func require(t *testing.T, ok bool, reason string) {
	t.Helper()
	if !ok {
		t.Fatal(reason)
	}
}

// Record only HTTP status and count. The production handler receives the
// original request, and the adapter uses its default TLS-verifying transport.
type wire struct {
	calls  atomic.Int64
	status atomic.Int32
}

type statusWriter struct {
	http.ResponseWriter
	wire *wire
}

func (w statusWriter) WriteHeader(code int) {
	w.wire.status.Store(int32(code))
	w.ResponseWriter.WriteHeader(code)
}

func (w *wire) wrap(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		w.calls.Add(1)
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if r.TLS == nil || err != nil || !net.ParseIP(host).IsLoopback() {
			http.Error(out, "loopback TLS required", 403)
			return
		}
		handler.ServeHTTP(statusWriter{out, w}, r)
	})
}

type response struct {
	body object
	tag  string
}

type sourceAPI struct {
	server *httptest.Server
}

func (s sourceAPI) call(t *testing.T, want int, method, path, bearer, tag string, input object) response {
	t.Helper()
	var body bytes.Buffer
	if input != nil {
		must(t, "encode fixture", json.NewEncoder(&body).Encode(input))
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.server.URL+"/api/v1"+path, &body)
	must(t, "build request", err)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if method != "GET" {
		req.Header.Set("Idempotency-Key", newID())
		req.Header.Set("Content-Type", "application/json")
	}
	if tag != "" {
		req.Header.Set("If-Match", tag)
	}
	res, err := s.server.Client().Do(req)
	must(t, "TLS fixture request", err)
	defer res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("fixture %s: HTTP %d, expected %d", method, res.StatusCode, want)
	}
	result := response{tag: res.Header.Get("ETag")}
	must(t, "decode fixture", json.NewDecoder(res.Body).Decode(&result.body))
	return result
}

func field(t *testing.T, body object, key string) string {
	t.Helper()
	v, ok := body[key].(string)
	require(t, ok && v != "", "missing field "+key)
	return v
}

func (s sourceAPI) messages(t *testing.T, path, bearer string) []any {
	t.Helper()
	res := s.call(t, 200, "GET", path+"/messages", bearer, "", nil)
	items, ok := res.body["items"].([]any)
	require(t, ok, "missing message list")
	return items
}

func seedCollie(t *testing.T, p *pgxpool.Pool, origin, project, actor string) (source.Scope, string, string, source.Reference) {
	t.Helper()
	ctx := t.Context()
	var fresh bool
	must(t, "empty Collie database", p.QueryRow(ctx, "select not exists(select from organizations) and not exists(select from users)").Scan(&fresh))
	require(t, fresh, "fresh database required")
	org, ws, user, om, wm, conn, grant, binding := newID(), newID(), newID(), newID(), newID(), newID(), newID(), newID()
	scope := source.Scope{Pool: p, Org: org, Workspace: ws, User: user}
	// The synthetic verified account, grant and manual-trigger source are
	// prerequisites. All ticket and event data must come from Airedale.
	rows := []struct {
		sql  string
		args []any
	}{
		{"insert into organizations(id,slug,name,state) values($1,'qa','QA','active')", []any{org}},
		{"insert into workspaces(id,organization_id,slug,name,state,key_prefix,next_number,public_reporting) values($1,$2,'qa','QA','active','QA',1,false)", []any{ws, org}},
		{"insert into users(id,kind,display_name,platform_admin) values($1,'human','QA',false)", []any{user}},
		{"insert into organization_members(id,organization_id,user_id,role,state) values($1,$2,$3,'member','active')", []any{om, org, user}},
		{"insert into workspace_members(id,organization_id,workspace_id,member_id,state) values($1,$2,$3,$4,'active')", []any{wm, org, ws, om}},
		{"insert into member_roles(id,organization_id,workspace_id,member_id,role) values($1,$2,$3,$4,'admin')", []any{newID(), org, ws, wm}},
		{"insert into external_accounts(id,organization_id,workspace_id,member_id,instance_key,external_user_id,verified_at) values($1,$2,$3,$4,'qa-site',$5,now())", []any{newID(), org, ws, wm, actor}},
		{"insert into connections(id,organization_id,kind,name,endpoint,instance_key,enabled,health) values($1,$2,'airedale','QA',$3,'qa-site',true,'healthy')", []any{conn, org, origin}},
		{"insert into connection_grants(id,organization_id,workspace_id,connection_id,resource_ref,actions) values($1,$2,$3,$4,$5,'{read,sync,comment}')", []any{grant, org, ws, conn, project}},
		{"insert into source_bindings(id,organization_id,workspace_id,grant_id,kind,sync_mode,trigger_mode,filters,allowed_actions,enabled_at,writer_epoch) values($1,$2,$3,$4,'airedale','poll','manual','{}','{read,sync,comment}',now(),1)", []any{binding, org, ws, grant}},
	}
	must(t, "seed Collie binding", scope.Within(ctx, func(tx pgx.Tx) error {
		for i, row := range rows {
			if _, err := tx.Exec(ctx, row.sql, row.args...); err != nil {
				t.Logf("fixture row %d: %s", i+1, errorKind(err))
				return err
			}
		}
		return nil
	}))
	ref := source.Reference{Kind: "airedale", Connection: conn, Endpoint: origin, Project: project, Actor: actor}
	return scope, binding, grant, ref
}

type counts struct {
	tickets, versions, events, receipts, cursors int
}

func countIntake(t *testing.T, scope source.Scope) counts {
	t.Helper()
	var c counts
	must(t, "read persisted intake counts", scope.Within(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "select (select count(*) from tickets),(select count(*) from ticket_versions),(select count(*) from ticket_events),(select count(*) from operation_receipts),(select count(*) from source_cursors)").
			Scan(&c.tickets, &c.versions, &c.events, &c.receipts, &c.cursors)
	}))
	return c
}

func checkPull(t *testing.T, sync intake.Sync, w *wire, revision string, eventCount int) {
	t.Helper()
	before := countIntake(t, sync.Scope)
	err := sync.Pull(t.Context(), "")
	after := countIntake(t, sync.Scope)
	t.Logf("Pull=%s, last HTTP=%d; tickets/versions/events/receipts/cursors=%d/%d/%d/%d/%d",
		errorKind(err), w.status.Load(), after.tickets, after.versions, after.events, after.receipts, after.cursors)
	if err != nil {
		require(t, before == after, "failed pull persisted unexpected records")
		t.Error("authorized source change did not reach Collie")
		return
	}
	require(t, after.tickets == 1 && after.events == eventCount && after.receipts == eventCount && after.cursors == 1, "intake counts")
	var actual string
	must(t, "read persisted source revision", sync.Scope.Within(t.Context(), func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "select v.source_revision from tickets t join ticket_versions v on v.ticket_id=t.id and v.revision=t.current_revision").Scan(&actual)
	}))
	require(t, actual == revision, "persisted wrong source revision")
}

func readSnapshot(t *testing.T, a airedale.Reader, ref source.Reference, w *wire, raw response) {
	t.Helper()
	revision := field(t, raw.body, "version")
	snap, err := a.Read(t.Context(), ref)
	t.Logf("read HTTP=%d, version=%s, ETag length=%d, equals quoted version=%t, adapter=%s",
		w.status.Load(), revision, len(raw.tag), raw.tag == strconv.Quote(revision), errorKind(err))
	if err != nil {
		t.Error("authorized source ticket read failed")
		return
	}
	require(t, snap.TicketID == ref.ExternalID && snap.Version == revision && snap.Description == raw.body["description"], "source snapshot")
}

type postResult struct {
	receipt string
	err     error
	status  int32
}

func send(t *testing.T, a airedale.Reader, w *wire, c source.Comment, lookup bool) postResult {
	t.Helper()
	before := w.calls.Load()
	var result postResult
	if lookup {
		result.receipt, result.err = a.Lookup(t.Context(), c)
	} else {
		result.receipt, result.err = a.Post(t.Context(), c)
	}
	require(t, w.calls.Load() == before+1, "expected one real HTTPS request")
	result.status = w.status.Load()
	return result
}

func denied(t *testing.T, label string, result postResult, status int32) {
	t.Helper()
	t.Logf("%s HTTP=%d, adapter=%s", label, result.status, errorKind(result.err))
	require(t, result.status == status && errors.Is(result.err, source.Hidden) && result.receipt == "", "source write was not denied")
}

func TestR3R4Cross(t *testing.T) {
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
	server := httptest.NewTLSServer(w.wrap(fixture.Handler))
	defer server.Close()
	certDir := t.TempDir()
	certPath := filepath.Join(certDir, "loopback-ca.pem")
	must(t, "write loopback trust anchor", os.WriteFile(certPath,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600))
	t.Setenv("SSL_CERT_FILE", certPath)
	t.Setenv("SSL_CERT_DIR", t.TempDir())

	api := sourceAPI{server}
	login := func(name, pass string) string {
		result := api.call(t, 200, "POST", "/auth/local", "", "", object{"login": name, "password": pass})
		return field(t, result.body, "accessToken")
	}
	admin, reporter := login("qa-admin", adminPass), login("qa-reporter", reporterPass)
	workspace := "/workspaces/" + fixture.Workspace
	memberPath := workspace + "/members/" + fixture.ServiceMember
	member := api.call(t, 200, "GET", memberPath, admin, "", nil)
	actor := field(t, member.body, "memberId")
	api.call(t, 200, "PUT", memberPath, admin, member.tag, object{"state": "active", "roles": []string{"viewer"}})
	grant := api.call(t, 200, "POST", workspace+"/tokens", admin, "", object{
		"kind": "service", "memberId": actor,
		"scopes": []string{"changes:read", "tickets:read", "messages:write"}, "expiresAt": time.Now().Add(time.Hour).UTC(),
	})
	delegated := field(t, grant.body, "accessToken")
	scope, binding, grantID, ref := seedCollie(t, collieDB, server.URL, fixture.Workspace, actor)
	adapter := airedale.Reader{Origin: server.URL, TokenDir: t.TempDir()}
	tokenDir := filepath.Join(adapter.TokenDir, ref.Connection)
	must(t, "private delegated account directory", os.Mkdir(tokenDir, 0700))
	must(t, "private delegated credential", os.WriteFile(filepath.Join(tokenDir, fmt.Sprintf("%x", sha256.Sum256([]byte(actor)))), []byte(delegated), 0600))
	sync := intake.Sync{Scope: scope, Binding: binding, Reader: adapter}

	created := api.call(t, 202, "POST", workspace+"/tickets", reporter, "", object{"summary": "Synthetic report", "description": "Initial evidence"})
	ref.ExternalID = field(t, created.body, "resourceId")
	path := workspace + "/tickets/" + ref.ExternalID
	raw := api.call(t, 200, "GET", path, delegated, "", nil)
	require(t, raw.body["version"] == "1" && raw.body["control"] == "active", "initial source revision/control")
	var cursor string
	t.Run("changes", func(t *testing.T) {
		page, err := adapter.Changes(t.Context(), ref, "")
		must(t, "read actual changes", err)
		require(t, len(page.Changes) == 1 && page.NextCursor != "", "initial event count")
		c := page.Changes[0]
		require(t, c.TicketID == ref.ExternalID && c.Kind == "ticket.created" && c.SourceRevision == "1" && c.EventID != "" && c.CommentID == "" && !c.OccurredAt.IsZero(), "created event fields")
		replay, err := adapter.Changes(t.Context(), ref, "")
		must(t, "re-read page", err)
		require(t, reflect.DeepEqual(page, replay), "event replay changed")
		empty, err := adapter.Changes(t.Context(), ref, page.NextCursor)
		must(t, "read next page", err)
		require(t, len(empty.Changes) == 0 && empty.NextCursor == page.NextCursor, "cursor continuation")
		cursor = page.NextCursor
		t.Log("HTTP 200; created revision=1; identical page replay; subsequent page empty")
	})
	t.Run("read_ticket", func(t *testing.T) { readSnapshot(t, adapter, ref, w, raw) })
	t.Run("intake", func(t *testing.T) { checkPull(t, sync, w, "1", 1) })

	// A real reporter edits the original description and posts a supplement.
	customer := api.call(t, 200, "GET", path, reporter, "", nil)
	api.call(t, 200, "PATCH", path, reporter, customer.tag, object{"summary": "Synthetic report", "description": "Additional evidence"})
	customer = api.call(t, 200, "GET", path, reporter, "", nil)
	added := api.call(t, 202, "POST", path+"/messages", reporter, customer.tag, object{"body": "Reporter supplement", "visibility": "public"})
	raw = api.call(t, 200, "GET", path, delegated, "", nil)
	require(t, raw.body["version"] == "3" && raw.body["description"] == "Additional evidence", "supplemented source snapshot")
	t.Run("supplement_changes", func(t *testing.T) {
		require(t, cursor != "", "initial changes cursor required")
		page, err := adapter.Changes(t.Context(), ref, cursor)
		must(t, "read actual supplement changes", err)
		require(t, len(page.Changes) == 2, "supplement event count")
		edit, msg := page.Changes[0], page.Changes[1]
		require(t, edit.Kind == "ticket.updated" && edit.SourceRevision == "2" && edit.TicketID == ref.ExternalID &&
			msg.Kind == "comment.created" && msg.SourceRevision == "3" && msg.TicketID == ref.ExternalID &&
			msg.CommentID == added.body["resourceId"], "supplement event linkage")
		cursor = page.NextCursor
		t.Log("HTTP 200; ticket.updated revision=2; comment.created revision=3; comment ID matches")
	})
	t.Run("read_supplement", func(t *testing.T) { readSnapshot(t, adapter, ref, w, raw) })
	t.Run("intake_supplement", func(t *testing.T) { checkPull(t, sync, w, "3", 3) })

	normal := source.Comment{Reference: ref, Operation: newID(), Version: field(t, raw.body, "version"), Body: "QA source reply", Staff: true}
	t.Run("write_and_lookup_with_source_revision", func(t *testing.T) {
		before := len(api.messages(t, path, reporter))
		first := send(t, adapter, w, normal, false)
		replay := send(t, adapter, w, normal, true)
		after := len(api.messages(t, path, reporter))
		t.Logf("Post HTTP=%d %s; Lookup HTTP=%d %s; source messages=%d->%d",
			first.status, errorKind(first.err), replay.status, errorKind(replay.err), before, after)
		if first.err != nil && replay.err != nil {
			require(t, after == before, "rejected writes created a message")
		}
		require(t, first.err == nil && replay.err == nil && first.receipt != "" && first.receipt == replay.receipt && after == before+1, "ordinary comment and receipt replay failed")
	})

	// Diagnostic only: supply the exact ETag from an independent real GET.
	// The adapter and the HTTP handler are untouched; this cannot establish
	// that adapter.Read or the Collie intake/outbox path is operational.
	raw = api.call(t, 200, "GET", path, delegated, "", nil)
	opaque, err := strconv.Unquote(raw.tag)
	must(t, "unquote source strong ETag", err)
	diagnostic := source.Comment{Reference: ref, Operation: newID(), Version: opaque, Body: "QA ETag diagnostic", Staff: true}
	var confirmed string
	t.Run("write_and_lookup_with_observed_etag", func(t *testing.T) {
		before := len(api.messages(t, path, reporter))
		first := send(t, adapter, w, diagnostic, false)
		replay := send(t, adapter, w, diagnostic, true)
		t.Logf("Post HTTP=%d %s; Lookup HTTP=%d %s; same receipt=%t", first.status, errorKind(first.err), replay.status, errorKind(replay.err), first.receipt != "" && first.receipt == replay.receipt)
		require(t, first.status == 202 && replay.status == 202 && first.err == nil && replay.err == nil &&
			first.receipt != "" && first.receipt == replay.receipt, "ETag diagnostic replay")
		messages := api.messages(t, path, reporter)
		require(t, len(messages) == before+1, "duplicate source message")
		var commentID string
		for _, item := range messages {
			m := item.(map[string]any)
			if m["operationId"] == first.receipt {
				require(t, m["authorKind"] == "service" && m["visibility"] == "public" && m["body"] == diagnostic.Body, "source message fields")
				commentID = field(t, m, "commentId")
			}
		}
		require(t, commentID != "", "receipt not linked to visible message")
		confirmed = first.receipt
		page, err := adapter.Changes(t.Context(), ref, cursor)
		must(t, "read post changes", err)
		require(t, len(page.Changes) == 1 && page.Changes[0].Kind == "comment.created" && page.Changes[0].CommentID == commentID, "one source message event")
		empty, err := adapter.Changes(t.Context(), ref, page.NextCursor)
		must(t, "read post continuation", err)
		require(t, len(empty.Changes) == 0, "duplicate comment event")
		cursor = page.NextCursor
		changed := diagnostic
		changed.Body = "Different synthetic body"
		denied(t, "same key, different body", send(t, adapter, w, changed, true), 409)
		stale := diagnostic
		stale.Operation = newID()
		denied(t, "new key, old ETag", send(t, adapter, w, stale, false), 412)
		require(t, len(api.messages(t, path, reporter)) == before+1, "negative write changed message count")
		t.Logf("source messages=%d->%d; exactly one comment.created linked to receipt", before, len(messages))
	})

	t.Run("source_takeover", func(t *testing.T) {
		before := len(api.messages(t, path, reporter))
		current := api.call(t, 200, "GET", path, admin, "", nil)
		api.call(t, 200, "POST", path+"/actions", admin, current.tag, object{"action": "takeover"})
		taken := api.call(t, 200, "GET", path, delegated, "", nil)
		require(t, taken.body["control"] == "manual_takeover", "source takeover projection")
		version, err := strconv.Unquote(taken.tag)
		must(t, "takeover ETag", err)
		c := diagnostic
		c.Version, c.Operation = version, newID()
		denied(t, "fresh write after takeover", send(t, adapter, w, c, false), 409)
		if confirmed != "" {
			denied(t, "old receipt after takeover", send(t, adapter, w, diagnostic, true), 409)
		}
		require(t, len(api.messages(t, path, reporter)) == before, "takeover write changed message count")
		current = api.call(t, 200, "GET", path, admin, "", nil)
		api.call(t, 200, "POST", path+"/actions", admin, current.tag, object{"action": "release"})
	})

	t.Run("collie_grant_revoked", func(t *testing.T) {
		must(t, "revoke synthetic Collie grant", scope.Within(t.Context(), func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "update connection_grants set revoked_at=now() where id=$1", grantID)
			return err
		}))
		before := w.calls.Load()
		err := sync.Pull(t.Context(), "")
		t.Logf("Pull=%s; additional HTTPS requests=%d", errorKind(err), w.calls.Load()-before)
		require(t, errors.Is(err, source.Hidden) && w.calls.Load() == before, "revoked Collie grant reached source")
	})

	t.Run("source_token_revoked", func(t *testing.T) {
		before := len(api.messages(t, path, reporter))
		current := api.call(t, 200, "GET", path, delegated, "", nil)
		require(t, current.body["control"] == "active", "active source before revocation")
		version, err := strconv.Unquote(current.tag)
		must(t, "pre-revocation ETag", err)
		tokenPath := workspace + "/tokens/" + field(t, grant.body, "tokenId")
		token := api.call(t, 200, "GET", tokenPath, admin, "", nil)
		api.call(t, 200, "DELETE", tokenPath, admin, token.tag, nil)
		_, err = adapter.Read(t.Context(), ref)
		t.Logf("Read HTTP=%d, adapter=%s", w.status.Load(), errorKind(err))
		require(t, w.status.Load() == 401 && errors.Is(err, source.Hidden), "revoked source read")
		_, err = adapter.Changes(t.Context(), ref, cursor)
		t.Logf("Changes HTTP=%d, adapter=%s", w.status.Load(), errorKind(err))
		require(t, w.status.Load() == 401 && errors.Is(err, source.Unknown), "revoked changes read")
		c := diagnostic
		c.Version, c.Operation = version, newID()
		denied(t, "fresh write after revocation", send(t, adapter, w, c, false), 401)
		if confirmed != "" {
			denied(t, "old receipt after revocation", send(t, adapter, w, diagnostic, true), 401)
		}
		require(t, len(api.messages(t, path, reporter)) == before, "revocation write changed message count")
	})
	t.Log("Completed independent cases with original source and adapter code")
}

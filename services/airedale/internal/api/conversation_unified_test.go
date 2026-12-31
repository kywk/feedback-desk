package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"slices"
	"testing"
	"time"

	"airedale/internal/testfixture"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConversationVisibility(t *testing.T) {
	for _, tc := range []struct {
		kind, role   string
		rpc, private bool
	}{
		{"session", "developer", false, true}, {"api", "viewer", false, true},
		{"session", "workspace_admin", false, false}, {"session", "reporter", false, false},
		{"ticket", "", false, false}, {"service", "developer", false, false},
		{"api", "developer", true, false}, {"inspection", "reviewer", false, false},
	} {
		q := request{kind: tc.kind, roles: []string{tc.role}}
		if tc.rpc {
			q.rpcID = "test"
		}
		if q.privateConversation() != tc.private {
			t.Errorf("%+v", tc)
		}
	}
}

func TestConfirmationState(t *testing.T) {
	for _, tc := range []struct{ status, control, action, want, progress, event string }{
		{"open", "active", "resolved", "resolved", "completed", "ticket.closed"},
		{"open", "active", "request_confirmation", "waiting", "waiting_confirmation", "ticket.updated"},
		{"waiting", "active", "unresolved", "reopened", "received", "ticket.reopened"},
		{"waiting", "manual_takeover", "unresolved", "reopened", "manual", "ticket.reopened"},
		{"waiting", "active", "help", "in_progress", "manual", "ticket.updated"},
		{"open", "active", "help", "in_progress", "manual", "ticket.updated"}, {"open", "active", "unresolved", "", "", ""},
		{"closed", "paused", "resolved", "", "", ""}, {"resolved", "paused", "request_confirmation", "", "", ""},
	} {
		t.Run(tc.status+"_"+tc.action, func(t *testing.T) {
			if tc.want == "" {
				defer func() {
					f, ok := recover().(failure)
					if !ok || statusOf(f.err) != 409 {
						t.Fatal("expected conflict")
					}
				}()
			}
			current := object{"status": tc.status, "control": tc.control}
			requireOpenReport(current)
			s, p, e := confirmationState(current, tc.action)
			if s != tc.want || p != tc.progress || e != tc.event {
				t.Fatal(s, p, e)
			}
		})
	}
}

func TestServiceExpiryObjection(t *testing.T) {
	q := request{kind: "service", actor: "owner", member: "owner", roles: []string{"reporter"}, scopes: []string{"tickets:write"}}
	for _, tc := range []struct {
		status, control, reporter, action string
		allowed                           bool
	}{
		{"expired", "paused", "owner", "unresolved", true},
		{"expired", "paused", "other", "unresolved", false},
		{"expired", "paused", "owner", "resolved", false},
		{"expired", "paused", "owner", "help", false},
		{"closed", "paused", "owner", "unresolved", false},
		{"expired", "manual_takeover", "owner", "unresolved", false},
		{"waiting", "manual_takeover", "owner", "unresolved", false},
		{"reopened", "paused", "owner", "supplement", false},
		{"reopened", "paused", "owner", "unresolved", false},
	} {
		t.Run(tc.status+"_"+tc.control+"_"+tc.reporter+"_"+tc.action, func(t *testing.T) {
			current := object{"sourceKind": "builtin", "status": tc.status, "control": tc.control, "reporterRef": tc.reporter}
			if tc.status == "expired" || tc.status == "closed" {
				current["sourceState"], current["completedAt"], current["progress"] = "closed", "now", "completed"
			}
			actions := q.allowedActions(current, false)
			if slices.Contains(actions, tc.action) != tc.allowed {
				t.Fatalf("unexpected actions %v", actions)
			}
			if !tc.allowed {
				want := 409
				if tc.reporter != q.member {
					want = 403
				}
				defer func() {
					f, ok := recover().(failure)
					if !ok || statusOf(f.err) != want {
						t.Fatalf("expected HTTP %d", want)
					}
				}()
			}
			q.op, q.input = "acceptTicket", object{"outcome": tc.action}
			if tc.action == "supplement" {
				q.op, q.input = "supplementTicket", object{"body": "new input"}
			}
			q.requireWorkflowState(current, q.workflowAction(current))
			if status, progress, event := confirmationState(current, tc.action); status != "reopened" || progress != "manual" || event != "ticket.reopened" {
				t.Fatal(status, progress, event)
			}
		})
	}
}

// Only point this at a dedicated empty V1 database. Bootstrap synthetic
// identities directly so no account operator secret is needed for this test.
func TestConversationPostgres(t *testing.T) {
	dsn := os.Getenv("AIREDALE_U301_DIALOG_EMPTY_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated empty U3-01 database")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal("pool")
	}
	defer pool.Close()
	account := func(name string) Account { return Account{Login: name, DisplayName: name, Password: token()} }
	admin, owner, dev := account("admin"), account("reporter"), account("developer")
	init, err := bootstrap(t.Context(), pool, Setup{Organization: "Synthetic", Project: "Synthetic", Slug: "dialog", KeyPrefix: "D", Admin: admin, Members: []Account{owner, dev}}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	h := handler(pool)
	localStorage(t)
	ws := "/workspaces/" + init["workspaceId"].(string)
	var tag string
	const data = "synthetic attachment"
	call := func(want int, method, path, auth, key, match string, body object) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&b).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		if key == "" {
			key = id()
		}
		r := httptest.NewRequest(method, "/api/v1"+path, &b)
		r.Header.Set("Idempotency-Key", key)
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		if nonce, ok := body["uploadToken"].(string); ok {
			b.Reset()
			b.WriteString(data)
			r.ContentLength = int64(b.Len())
			r.Header.Set("Content-Type", "application/octet-stream")
			r.Header.Set("Upload-Token", nonce)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		if w.Body.String() == data {
			return object{"binary": true}
		}
		var result object
		if json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid response")
		}
		return result
	}
	get := func(path, a string) object { t.Helper(); return call(200, "GET", path, a, "", "", nil) }
	login := func(a Account) string {
		t.Helper()
		raw := call(200, "POST", "/auth/local", "", "", "", object{"login": a.Login, "password": a.Password})["accessToken"].(string)
		get("/auth/session", raw)
		return call(200, "POST", "/auth/session/workspace", raw, "", tag, object{"workspaceId": init["workspaceId"]})["accessToken"].(string)
	}
	manager, reporter, team := login(admin), login(owner), login(dev)
	ownerID := get("/me", reporter)["userId"].(string)
	fixture := &request{ctx: t.Context(), org: init["organizationId"].(string), ws: init["workspaceId"].(string)}
	if err := transaction(fixture, pool, func() {
		fixture.scope(ownerID)
		fixture.exec("UPDATE workspaces SET public_reporting=true,default_product_id=$2 WHERE id=$1", fixture.ws, id())
	}); err != nil {
		t.Fatal(err)
	}
	devID := get("/me", team)["userId"].(string)
	member := ws + "/members/" + devID
	get(member, manager)
	call(200, "PUT", member, manager, "", tag, object{"roles": []string{"developer"}})
	team = login(dev)
	testQueue(t, ws, reporter, team, &tag, call)
	testReporting(t, ws, manager, reporter, team, call)
	testInspection(t, pool, fixture, devID, ws, reporter, team, &tag, call)
	testAssistant(t, ws, reporter, team, &tag, call)
	team = testKnowledge(t, ws, devID, manager, reporter, team, &tag, call, func() string { return login(dev) })
	stoppedPath := testControl(t, pool, fixture, ownerID, ws, reporter, team, &tag, call)
	report := object{"summary": "test", "description": "original"}
	created := call(202, "POST", ws+"/tickets", reporter, "", "", report)
	path := ws + "/tickets/" + created["ticketId"].(string)
	analysis := get(path+"/analysis", team)
	if analysis["inputRevision"] != "i1" || analysis["pm"] != nil || len(analysis["gaps"].([]any)) == 0 {
		t.Fatal("manual fallback")
	}
	call(403, "GET", path+"/analysis", reporter, "", "", nil)
	session := call(200, "POST", ws+"/public/sessions", "", "", "", nil)["accessToken"].(string)
	public := call(202, "POST", ws+"/public/tickets", session, "", "", report)
	single := public["ticketToken"].(string)
	other := ws + "/tickets/" + public["ticketId"].(string)
	call(404, "GET", path+"/messages", single, "", "", nil)
	get(other, single)
	comment := call(202, "POST", other+"/messages", single, "", tag, object{"body": "detail", "visibility": "public"})
	get(other, single)
	call(200, "PATCH", other+"/messages/"+comment["resourceId"].(string), single, "", tag, object{"body": "corrected"})
	manualConfirmation(t, ws, other, team, &tag, call)
	get(other, single)
	call(202, "POST", other+"/acceptance", single, "", tag, object{"outcome": "resolved"})
	if get(other, single)["publicProgress"].(object)["stage"] != "accepted" {
		t.Fatal("single ticket closure")
	}
	write := func(want int, method, suffix, a string, body object) object {
		t.Helper()
		get(path, a)
		return call(want, method, path+suffix, a, "", tag, body)
	}
	items := func(suffix, a string) []any { t.Helper(); return get(path+suffix, a)["items"].([]any) }
	call(403, "GET", path+"/drafts", reporter, "", "", nil)
	call(403, "GET", path+"/acceptance", team, "", "", nil)
	write(403, "POST", "/acceptance", team, object{"outcome": "resolved"})
	write(403, "POST", "/messages", reporter, object{"body": "private", "visibility": "internal"})
	get(path, team)
	key, version := id(), tag
	private := object{"body": "private", "visibility": "internal"}
	call(202, "POST", path+"/messages", team, key, version, private)
	call(412, "POST", path+"/messages", team, "", version, private)
	discard := write(200, "POST", "/drafts", team, object{"body": "unused", "attachmentIds": []string{}})["resourceId"].(string)
	write(200, "POST", "/drafts/"+discard+"/actions", team, object{"action": "discard"})
	write(404, "POST", "/drafts/"+discard+"/actions", team, object{"action": "publish"})
	u := call(200, "POST", ws+"/attachments", team, "", "", object{"name": "example.txt", "mediaType": "text/plain", "digest": digest(data), "size": len(data)})
	aid := u["attachmentId"].(string)
	file := "/attachments/" + aid
	call(200, "PUT", ws+file+"/content", team, "", tag, u)
	call(200, "POST", ws+file+"/complete", team, "", tag, object{"digest": digest(data)})
	draft := object{"body": "draft", "attachmentIds": []string{aid}}
	did := write(200, "POST", "/drafts", team, draft)["resourceId"].(string)
	dp := "/drafts/" + did
	draft["body"] = "answer"
	write(200, "PUT", dp, team, draft)
	if len(items("/drafts", team)) != 1 || items("/drafts", team)[0].(object)["origin"] != "human" || len(items("/messages", reporter)) != 0 || len(items("/attachments", reporter)) != 0 {
		t.Fatal("draft isolation")
	}
	call(404, "GET", path+file, reporter, "", "", nil)
	mid := write(200, "POST", dp+"/actions", team, object{"action": "publish"})["resourceId"].(string)
	if get(path+file, reporter)["binary"] != true || len(items("/attachments", reporter)) != 1 {
		t.Fatal("publish")
	}
	msg := items("/messages", reporter)[0].(object)
	if msg["body"] != "answer" || msg["origin"] != "human" {
		t.Fatalf("published draft body or origin mismatch (origin=%v)", msg["origin"])
	}
	write(422, "PUT", "/read-position", reporter, object{"through": "2099-01-01T00:00:00Z"})
	write(200, "PUT", "/read-position", reporter, object{"through": msg["occurredAt"]})
	mp := "/messages/" + mid
	write(403, "DELETE", mp, reporter, nil)
	write(200, "PATCH", mp, team, object{"body": "fixed"})
	if edited := items("/messages", reporter)[0].(object); edited["body"] != "fixed" || edited["origin"] != "human" {
		t.Fatalf("edited message body or origin mismatch (origin=%v)", edited["origin"])
	}
	write(200, "DELETE", mp, team, nil)
	call(404, "GET", path+file, reporter, "", "", nil)
	if len(items("/messages", reporter)) != 0 || len(items("/attachments", team)) != 0 {
		t.Fatal("withdraw")
	}
	claim := object{"action": "claim"}
	call(428, "POST", path+"/actions", team, "", "", claim)
	write(403, "POST", "/actions", reporter, claim)
	get(path, team)
	stale := tag
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			r := httptest.NewRequest("POST", "/api/v1"+path+"/actions", bytes.NewBufferString(`{"action":"claim"}`))
			r.Header.Set("Authorization", "Bearer "+team)
			r.Header.Set("Idempotency-Key", id())
			r.Header.Set("If-Match", stale)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			codes <- w.Code
		}()
	}
	if a, b := <-codes, <-codes; !(a == 202 && b == 412 || a == 412 && b == 202) {
		t.Fatalf("concurrent claim %d/%d", a, b)
	}
	write(409, "POST", "/actions", team, claim)
	write(404, "POST", "/actions", team, object{"action": "assign", "assigneeId": ownerID})
	write(202, "POST", "/actions", team, object{"action": "handoff", "assigneeId": devID, "body": "private"})
	call(403, "GET", path+"/handoffs", reporter, "", "", nil)
	if rows := items("/handoffs", team); len(rows) != 1 || rows[0].(object)["assigneeId"] != devID {
		t.Fatal("handoff")
	}

	// The timer loses to a newer input. If expiry commits first, an
	// objection requires the new ETag and opens a fresh round on the same ID.
	overdue := call(202, "POST", ws+"/tickets", reporter, "", "", report)
	expiredPath := ws + "/tickets/" + overdue["ticketId"].(string)
	answer := func() {
		manualConfirmation(t, ws, expiredPath, team, &tag, call)
		get(expiredPath, reporter)
	}
	sweep := func() {
		if err := runReminders(t.Context(), pool, fixture.org, fixture.ws, time.Now().Add(15*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	answer()
	call(202, "POST", expiredPath+"/supplements", reporter, "", tag, object{"body": "new input"})
	sweep()
	if get(expiredPath, reporter)["publicProgress"].(object)["stage"] == "closed" {
		t.Fatal("stale expiry")
	}
	answer()
	call(202, "POST", expiredPath+"/messages", reporter, "", tag, object{"body": "reply", "visibility": "public"})
	sweep()
	if get(expiredPath, reporter)["publicProgress"].(object)["stage"] == "closed" {
		t.Fatal("expired after reply")
	}
	answer()
	beforeExpiry := tag
	sweep()
	objection := object{"outcome": "unresolved"}
	call(412, "POST", expiredPath+"/acceptance", reporter, "", beforeExpiry, objection)
	if get(expiredPath, team)["closureReason"] != "expired" || get(expiredPath, reporter)["publicProgress"].(object)["stage"] != "closed" {
		t.Fatal("expiry")
	}
	assertExpiredNotKnowledge(t, pool, fixture, devID, overdue["ticketId"].(string))
	reopened := call(202, "POST", expiredPath+"/acceptance", reporter, "", tag, objection)
	if reopened["round"] != float64(2) || reopened["inputRevision"] != "i3" || reopened["control"] != "paused" {
		t.Fatal("expired objection")
	}
	for _, outcome := range []string{"unresolved", "help"} {
		manualConfirmation(t, ws, path, team, &tag, call)
		if outcome == "help" {
			// Simulate a claim that arrived before the reporter requested assistance.
			q := fixture
			err := transaction(q, pool, func() {
				q.scope(ownerID)
				task := id()
				q.exec(testfixture.EnableAgent, created["ticketId"])
				q.exec(testfixture.Dispatch, task, created["ticketId"], "analysis", "synthetic", "analysis")
				q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,binding_version,'synthetic',now()+interval '1 minute' FROM tasks WHERE id=$2`, id(), task)
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		get(path, reporter)
		key, version := id(), tag
		body := object{"outcome": outcome}
		first := call(202, "POST", path+"/acceptance", reporter, key, version, body)
		if first["receiptId"] == nil || first["operationId"] != call(202, "POST", path+"/acceptance", reporter, key, version, body)["operationId"] {
			t.Fatal("receipt replay")
		}
		body["comment"] = "changed"
		call(409, "POST", path+"/acceptance", reporter, key, version, body)
		if outcome == "unresolved" && (first["round"] != float64(2) || first["inputRevision"] == "i1") {
			t.Fatal("round")
		}
		if outcome == "help" && (first["control"] != "awaiting_human" || first["state"] != "stopping") {
			t.Fatal("help")
		}
		if outcome == "help" {
			if tasks := get(path, team)["tasks"].([]any); len(tasks) != 1 || tasks[0].(object)["state"] != "stopping" {
				t.Fatal("in-flight attempt")
			}
			assigned := write(202, "POST", "/actions", team, object{"action": "assign", "assigneeId": devID})
			taken := write(202, "POST", "/actions", team, object{"action": "takeover"})
			if assigned["control"] != "awaiting_human" || taken["control"] != "manual_takeover" || taken["state"] != "stopping" {
				t.Fatal("takeover fence")
			}
		}
	}
	if len(items("/acceptance", reporter)) != 2 {
		t.Fatal("acceptance history")
	}
	// A takeover with an unconfirmed stop must not be accepted as verified.
	write(409, "POST", "/acceptance", reporter, object{"outcome": "resolved"})
	write(202, "POST", "/actions", team, object{"action": "close"})
	write(409, "POST", "/messages", reporter, object{"body": "late", "visibility": "public"})
	write(409, "POST", "/drafts", team, draft)
	write(202, "POST", "/actions", team, object{"action": "reopen"})
	// A reporter supplement after reopening must invalidate the team's close request.
	get(path, team)
	beforeSupplement := tag
	write(202, "POST", "/supplements", reporter, object{"body": "follow-up after reopening"})
	call(412, "POST", path+"/actions", team, "", beforeSupplement, object{"action": "close"})
	write(202, "POST", "/actions", team, object{"action": "close"})
	row := get(path, team)
	history := row["timeline"].([]any)
	if row["closureReason"] != "manual" || len(history) < 10 ||
		history[len(history)-2].(object)["text"] != "已收到補件" || history[len(history)-1].(object)["progress"] != "completed" {
		t.Fatalf("manual history: reason=%v events=%d", row["closureReason"], len(history))
	}
	testPMDrafts(t, pool, fixture, devID, ws, manager, reporter, team, &tag, call)
	get(stoppedPath, team)
	if got := call(202, "POST", stoppedPath+"/actions", team, "", tag, object{"action": "return_ai"}); got["control"] != "active" {
		t.Fatal("verified handback")
	}
	testHumanControl(t, ws, devID, reporter, team, &tag, call)
	testReview(t, pool, fixture, devID, ws, manager, reporter, team, &tag, call, func() string { return login(dev) })
	get(member, manager)
	call(200, "PUT", member, manager, "", tag, object{"roles": []string{"reporter"}})
	call(404, "POST", path+"/messages", team, key, version, private)
	call(404, "POST", path+"/messages", login(dev), key, version, private)
}

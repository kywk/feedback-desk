package api

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"airedale/internal/source"
	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

func TestExternalBoard(t *testing.T) {
	q := &request{kind: "session", roles: []string{"developer"}}
	e := externalTicket{actor: "42", tid: id(), binding: source.Binding{ID: id(), Kind: "gitlab", ProjectRef: "7", Config: []byte(`{"permissions":{"level":"comment"}}`)},
		issue: tracker.Issue{ID: "17", Title: "synthetic", ReporterID: "42", Revision: "r1", Labels: []string{"bug"}, Components: []string{"editor"}, UpdatedAt: time.Unix(10, 0)},
		row:   object{"displayKey": "gitlab-17", "saved": "r1", "updatedAt": "1970-01-01T00:00:01Z", "critical": true, "control": "active", "blocked": false, "progress": "pending"}}
	e.binding.Grant.Actions = []string{"read", "comment"}
	m := e.project(q, false)
	if m["progress"] != "received" || !slices.Equal(m["allowedActions"].([]string), []string{"reply", "reconcile", "takeover"}) || !e.matches(m, map[string]string{"sourceKind": "gitlab", "projectRef": "7", "component": "editor", "keyword": "SYN", "label": "bug", "reportedByMe": "true", "criticalOrOverdue": "true", "overdue": "false", "unread": "true"}) {
		t.Fatal(m)
	}
	for k, v := range map[string]string{"connectionId": id(), "sourceKind": "jira", "projectRef": "8", "component": "other", "reportedByMe": "false", "criticalOrOverdue": "false", "unread": "false", "assigneeId": id()} {
		if e.matches(m, map[string]string{k: v}) {
			t.Errorf("ignored %s", k)
		}
	}
	e.actor = "7"
	if e.matches(m, map[string]string{"reportedByMe": "true"}) {
		t.Fatal("importer treated as reporter")
	}
	e.row["through"] = m["updatedAt"]
	if e.project(q, false)["unread"] != false {
		t.Fatal("read position ignored")
	}
	e.issue.Closed = true
	detail := e.project(q, true)
	if detail["closureReason"] != "source" || detail["progress"] != "completed" || !slices.Equal(detail["allowedActions"].([]string), []string{"reconcile"}) {
		t.Fatal(detail)
	}
	for _, action := range []string{"close", "reopen", "request_confirmation", "return_ai"} {
		q.op, q.input = "controlTicket", object{"action": action}
		uploadReject(t, 403, func() { q.reconcileExternalTicket(e.tid) })
	}
	e.issue.Closed = false
	e.row["blocked"] = true
	if e.commentAllowed(q) {
		t.Fatal("write fence ignored")
	}
	e.row["blocked"] = false
	e.issue.Revision = "r2"
	if e.commentAllowed(q) {
		t.Fatal("stale input")
	}
	e.row["saved"] = "r2"
	e.binding.Grant.Actions = []string{"read"}
	if e.commentAllowed(q) {
		t.Fatal("revoked comment grant")
	}
	e.binding.Grant.Actions = []string{"read", "comment"}
	q.roles = []string{"viewer"}
	if e.commentAllowed(q) {
		t.Fatal("viewer can write")
	}
}

func TestExternalAttachmentScope(t *testing.T) {
	e := &externalTicket{tid: id(), issue: tracker.Issue{Revision: "r1", Attachments: []tracker.Attachment{{ID: "10", Name: "synthetic.txt", Size: 5}, {ID: "11", Name: "next.txt"}}}}
	q := &request{op: "listAttachments", r: httptest.NewRequest("GET", "/", nil), external: e, limit: 1}
	q.query = q.r.URL.Query()
	q.externalChildren()
	first := q.output["nextCursor"].(string)
	foreign := externalChild(id(), "attachmentId", "10")
	if !uuid7.MatchString(first) || first == foreign || first == externalChild(e.tid, "commentId", "10") {
		t.Fatal("invalid attachment scope")
	}
	q.query.Set("cursor", first)
	q.externalChildren()
	if cursor, ok := q.output["nextCursor"]; !ok || cursor != nil || q.output["items"].([]object)[0]["name"] != "next.txt" {
		t.Fatal("wrong page")
	}
	q.op = "downloadAttachment"
	q.r.SetPathValue("attachmentId", foreign)
	uploadReject(t, 404, q.externalChildren)
	q.r.SetPathValue("attachmentId", first)
	uploadReject(t, 404, q.externalChildren) // metadata alone does not grant download
	if q.binary != nil {
		t.Fatal("returned private bytes")
	}
}

func TestExternalReconciliationEvidence(t *testing.T) {
	op := id()
	m := tracker.Message{AuthorID: "7", ID: "11", Operation: op, Body: "synthetic"}
	input := object{"visibility": "public", "body": m.Body}
	proof := hash(input, "etag")
	if matchingComment([]tracker.Message{m}, "7", op, "etag", proof) != "11" {
		t.Fatal("valid evidence not found")
	}
	for _, bad := range [][]tracker.Message{nil, {m, m}, {{ID: "11", Operation: op, AuthorID: "8", Body: m.Body}}, {{ID: "11", Operation: op, AuthorID: "7", Body: "changed"}}, {{ID: "11", Operation: id(), AuthorID: "7", Body: m.Body}}} {
		if matchingComment(bad, "7", op, "etag", proof) != "" {
			t.Fatal("false confirmation")
		}
	}
}

type externalReplayStore struct {
	pgx.Tx
	state, ref, proof, op string
}

func (s externalReplayStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return loginRow(func(v ...any) error {
		switch {
		case strings.Contains(sql, "request_digest,result"):
			*v[0].(*string) = s.proof
			*v[1].(*object) = object{"operationId": s.op}
		case strings.Contains(sql, "external_ref") && args[0] == s.op:
			*v[0].(*string), *v[1].(*string) = s.state, s.ref
		default:
			panic("unexpected replay query")
		}
		return nil
	})
}

func TestExternalPostNeverResends(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		state  string
	}{
		{tracker.ErrDenied, 403, "failed"}, {tracker.ErrConflict, 412, "failed"}, {tracker.ErrUnknown, 202, "reconciling"}, {nil, 202, "recorded"},
	} {
		state, ref, status := deliveryOutcome("17", tc.err)
		if state != tc.state || status != tc.status {
			t.Fatal(state, status)
		}
		q := &request{op: "postMessage", external: &externalTicket{tid: id()}, match: "old", input: object{"visibility": "public", "body": "synthetic"}}
		q.tx = externalReplayStore{state: state, ref: ref, op: id(), proof: hash(q.input, q.match)}
		replay := func() { q.externalConversation(nil) }
		if status == 202 {
			replay()
		} else {
			uploadReject(t, status, replay)
		}
		if q.afterCommit != nil {
			t.Fatal("scheduled another delivery")
		}
		q.input["body"] = "different"
		uploadReject(t, 409, replay)
	}
}

func TestExternalTakeoverScope(t *testing.T) {
	e := externalTicket{issue: tracker.Issue{Revision: "r1"}, row: object{"saved": "r1", "control": "active", "blocked": false, "updatedAt": "2026-01-01T00:00:00Z"}}
	q := request{kind: "session", roles: []string{"developer"}, op: "controlTicket", input: object{"action": "takeover"}}
	shown := func() bool { return slices.Contains(e.project(&q, false)["allowedActions"].([]string), "takeover") }
	if !shown() {
		t.Fatal("developer cannot take over")
	}
	q.roles = []string{"viewer"}
	uploadReject(t, 403, func() { q.reconcileExternalTicket(e.tid) })
	if shown() {
		t.Fatal("viewer takeover")
	}
	q.roles = []string{"developer"}
	q.kind = "token"
	q.scopes = []string{"tickets:read"}
	if shown() {
		t.Fatal("read-only takeover")
	}
	q.scopes = []string{"tickets:write"}
	e.issue.Closed = true
	if shown() {
		t.Fatal("closed takeover")
	}
	e.issue.Closed = false
	for k, v := range (object{"control": "manual_takeover", "blocked": true, "saved": "r0"}) {
		old := e.row[k]
		e.row[k] = v
		if shown() {
			t.Errorf("ignored %s", k)
		}
		e.row[k] = old
	}
}

func TestExternalSuggestion(t *testing.T) {
	e := externalTicket{tid: id(), issue: tracker.Issue{Revision: "r1", Title: "synthetic"}, row: object{"saved": "r1"}}
	pm := object{"classification": "bug", "summary": "synthetic PM", "nextAction": "handoff", "evidenceRefs": []any{"synthetic"}, "replyDraft": "private"}
	class := object{"kind": "defect", "severity": "S2"}
	view := object{"inputRevision": "i1"}
	externalSuggestion(view, object{"pm": pm, "classification": class, "risk": "R2"})
	detail := object{"inputRevision": "i1"}
	e.presentAssessment(detail, view)
	item := e.decision(view)
	if detail["classification"].(object)["severity"] != "S2" || detail["appliedClassification"] != nil || view["pm"].(object)["replyDraft"] != nil || item["kind"] != "handover" || item["suggestion"] != "synthetic PM" || item["risk"] != "R2" {
		t.Fatal(view, detail, item)
	}
	stale := object{"inputRevision": "i2"}
	e.presentAssessment(stale, view)
	if stale["classification"] != nil {
		t.Fatal(stale)
	}
	for _, result := range []object{nil, {"pm": pm}, {"classification": class, "pm": object{"nextAction": "reply", "summary": "private"}}} {
		manual := object{}
		externalSuggestion(manual, result)
		item = e.decision(manual)
		if manual["pm"] != nil || manual["suggestedClassification"] != nil || item["suggestion"] != "尚無 AI 建議" || item["risk"] != "尚未評估" || len(manual["gaps"].([]string)) == 0 {
			t.Fatal(manual, item)
		}
	}
}

func TestExternalTakeoverReplay(t *testing.T) {
	tid, op := id(), id()
	q := request{kind: "session", roles: []string{"developer"}, op: "controlTicket", input: object{"action": "takeover"},
		external: &externalTicket{tid: tid, row: object{"control": "manual_takeover", "blocked": true}}, match: `"old"`, etag: `"new"`}
	q.tx = externalReplayStore{op: op, proof: hash(q.input, q.match)}
	retry := func() { q.reconcileExternalTicket(tid) }
	retry()
	if q.status != 202 || q.output["operationId"] != op || q.etag != "" || q.afterCommit != nil {
		t.Fatal(q.status, q.output)
	}
	q.match = `"different"`
	uploadReject(t, 409, retry)
}

package api

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Runs in the shared conversation fixture. Restore the original developer
// grant and return a new session because every grant change fences old ones.
func testKnowledge(t *testing.T, ws, devID, manager, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object, login func() string) string {
	t.Helper()
	member := ws + "/members/" + devID
	roles := func(grants ...string) {
		t.Helper()
		call(200, "GET", member, manager, "", "", nil)
		call(200, "PUT", member, manager, "", *tag, object{"roles": grants})
		team = login()
	}
	title := "synthetic-knowledge-403"
	create := func(auth string) string {
		return call(202, "POST", ws+"/tickets", auth, "", "", object{"summary": title, "description": "synthetic"})["ticketId"].(string)
	}
	tid, private := create(reporter), create(team)
	base := ws + "/knowledge"
	search := func(auth string, want int) {
		t.Helper()
		page := call(200, "GET", base+"?keyword=SYNTHETIC-knowledge-403&limit=1", auth, "", "", nil)
		if len(page["items"].([]any)) != want || page["nextCursor"] != nil {
			t.Fatal("unexpected knowledge visibility")
		}
	}
	proposal := object{"title": title, "body": "private observation", "sourceRefs": []string{tid, private}}
	key := id()
	call(403, "POST", base, reporter, key, "", proposal)
	candidate := call(202, "POST", base, team, key, "", proposal)
	kid := candidate["knowledgeId"].(string)
	if candidate["state"] != "candidate" || candidate["revision"] != "1" || call(202, "POST", base, team, key, "", proposal)["knowledgeId"] != kid {
		t.Fatal("candidate replay")
	}
	path := base + "/" + kid
	search(team, 0)
	call(404, "GET", path, team, "", "", nil)
	confirm := object{"action": "confirm", "reason": "verified manually"}
	call(403, "POST", path+"/reviews", team, "", `"old"`, confirm)
	roles("developer", "reviewer")
	get := func(p string) string {
		t.Helper()
		call(200, "GET", p, team, "", "", nil)
		return *tag
	}
	review := func(want int, key, match string, in object) object {
		t.Helper()
		return call(want, "POST", path+"/reviews", team, key, match, in)
	}
	old := get(path)
	edit := object{"action": "edit", "body": "private correction", "reason": "review"}
	review(202, "", old, edit)
	review(412, "", old, confirm)
	match, key := get(path), id()
	for range 2 {
		result := review(202, key, match, confirm)
		if result["revision"] != "3" || result["state"] != "confirmed" || result["body"] != "private correction" {
			t.Fatal("confirmation replay")
		}
	}
	search(team, 1)
	search(reporter, 0)
	call(404, "GET", path, reporter, "", "", nil)
	roles("reporter")
	search(team, 0)
	call(404, "GET", path, team, "", "", nil)
	roles("developer", "reviewer")
	ticket := ws + "/tickets/" + tid
	call(202, "POST", ticket+"/actions", team, "", get(ticket), object{"action": "takeover"})
	match, key = get(ticket), id()
	assist := func(kind, key string) string {
		return call(200, "POST", ticket+"/assist", team, key, match, object{"kind": kind})["body"].(string)
	}
	if !strings.Contains(assist("analysis", key), kid) || strings.Contains(assist("draft", ""), kid) {
		t.Fatal("analysis citation or draft isolation")
	}
	review(202, "", get(path), edit)
	search(team, 0)
	if strings.Contains(assist("analysis", key), kid) {
		t.Fatal("replayed withdrawn citation")
	}
	review(202, "", get(path), object{"action": "reject", "reason": "unverified"})
	search(team, 0)
	for _, ticketID := range []string{tid, private} {
		p := ws + "/tickets/" + ticketID
		call(202, "POST", p+"/actions", team, "", get(p), object{"action": "close"})
	}
	search(team, 0)
	roles("developer")
	return team
}

// Check the existing expiry scenario before its objection reopens the report.
// Even a hidden candidate would be an unintended automatic import.
func assertExpiredNotKnowledge(t *testing.T, pool *pgxpool.Pool, q *request, user, tid string) {
	t.Helper()
	var imported bool
	if err := transaction(q, pool, func() {
		q.scope(user)
		check(q.row(`SELECT EXISTS(SELECT FROM knowledge_versions WHERE $1=ANY(source_refs))`, tid).Scan(&imported))
	}); err != nil {
		t.Fatal(err)
	}
	if imported {
		t.Fatal("expired ticket imported as knowledge")
	}
}

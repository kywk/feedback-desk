package api

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInspectionRoles(t *testing.T) {
	for _, role := range []string{"reporter", "viewer", "workspace_admin", "reviewer", "developer"} {
		team := role == "developer" || role == "reviewer"
		for scope, want := range map[string]bool{"inspection:read": team, "inspection:reply": team, "inspection:confirm": role == "developer", "inspection:write": false} {
			if canIssue([]string{role}, []string{scope}) != want {
				t.Errorf("%s %s want %t", role, scope, want)
			}
		}
	}
}

func testInspection(t *testing.T, pool *pgxpool.Pool, q *request, devID, ws, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	issue := func(scope string) string {
		t.Helper()
		return call(200, "POST", ws+"/tokens", team, "", "", object{"kind": "inspection", "userId": devID, "scopes": []string{scope}, "expiresAt": time.Now().Add(time.Hour).Format(time.RFC3339)})["accessToken"].(string)
	}
	read, reply, confirm := issue("inspection:read"), issue("inspection:reply"), issue("inspection:confirm")
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "inspection", "description": "synthetic"})["ticketId"].(string)
	ticket := ws + "/tickets/" + tid
	path := ws + "/inspection/tickets"
	actions := path + "/" + tid + "/actions"
	version := func() string {
		t.Helper()
		rows := call(200, "GET", path, read, "", "", nil)["items"].([]any)
		for _, item := range rows {
			row := item.(object)
			if row["ticketId"] == tid {
				if len(row) != 7 || row["publicProgress"] == nil || row["displayKey"] == nil || row["status"] == nil || row["latestActivityAt"] == nil || row["replyNeeded"] == nil {
					t.Fatal("inspection projection")
				}
				return row["etag"].(string)
			}
		}
		t.Fatal("missing inspection ticket")
		return ""
	}
	call(403, "GET", path, team, "", "", nil)
	call(403, "GET", ticket, read, "", "", nil)
	call(403, "GET", path, reply, "", "", nil)
	call(403, "GET", "/workspaces/"+id()+"/inspection/tickets", read, "", "", nil)
	msg := object{"action": "reply", "body": "synthetic"}
	ask := object{"action": "request_confirmation", "body": "check"}
	call(403, "POST", actions, read, "", "", msg)
	call(403, "POST", actions, reply, "", "", ask)
	call(403, "POST", actions, confirm, "", "", msg)
	call(400, "POST", actions, confirm, "", "", object{"action": "takeover"})
	call(200, "GET", ticket, team, "", "", nil)
	private := call(202, "POST", ticket+"/messages", team, "", *tag, object{"visibility": "internal", "body": "private"})["resourceId"]
	call(403, "POST", actions, reply, "", "", object{"action": "withdraw", "commentId": private})
	key, v := id(), version()
	call(428, "POST", actions, reply, "", "", msg)
	call(400, "POST", actions, reply, "", "W/"+v, msg)
	receipt := call(200, "POST", actions, reply, key, v, msg)
	mid := receipt["resourceId"]
	if receipt["state"] != "recorded" || call(200, "POST", actions, reply, key, v, msg)["operationId"] != receipt["operationId"] {
		t.Fatal("inspection replay")
	}
	binding := func(enabled bool) {
		t.Helper()
		if err := transaction(q, pool, func() {
			q.scope(devID)
			q.exec("UPDATE source_bindings SET enabled=$1 WHERE kind='native'", enabled)
		}); err != nil {
			t.Fatal(err)
		}
	}
	beforeDisable := version()
	binding(false)
	call(404, "GET", path, read, "", "", nil)
	call(404, "POST", actions, reply, key, v, msg)
	binding(true)
	call(412, "POST", actions, reply, "", beforeDisable, msg)
	edit := object{"action": "edit", "commentId": mid, "body": "updated"}
	call(412, "POST", actions, reply, "", v, edit)
	call(200, "POST", actions, reply, "", version(), edit)
	call(200, "POST", actions, reply, "", version(), object{"action": "withdraw", "commentId": mid})
	call(409, "POST", actions, confirm, "", version(), ask)
	manualConfirmation(t, ws, ticket, team, tag, call)
	answer := call(200, "GET", ticket+"/messages", reporter, "", "", nil)["items"].([]any)[0].(object)["commentId"]
	if call(200, "GET", ticket, reporter, "", "", nil)["publicProgress"].(object)["stage"] != "waiting_confirmation" {
		t.Fatal("missing confirmation")
	}
	call(200, "POST", actions, reply, "", version(), object{"action": "withdraw", "commentId": answer})
	if call(200, "GET", ticket, reporter, "", "", nil)["publicProgress"].(object)["stage"] != "received" {
		t.Fatal("withdrawn answer still waiting")
	}
	call(202, "POST", ticket+"/acceptance", reporter, "", *tag, object{"outcome": "help"})
	call(409, "POST", actions, reply, "", version(), msg)
	call(200, "GET", ticket, reporter, "", "", nil)
	call(409, "POST", ticket+"/acceptance", reporter, "", *tag, object{"outcome": "resolved"})
	call(409, "POST", actions, confirm, "", version(), ask)
	if err := transaction(q, pool, func() {
		q.scope(devID)
		var reads, writes int
		check(q.row(`SELECT count(*) FILTER(WHERE action='inspectTickets'),count(*) FILTER(WHERE action='inspectTicketAction' AND target_ref=$1) FROM audit_logs`, tid).Scan(&reads, &writes))
		if reads != 8 || writes != 4 {
			t.Errorf("inspection audits %d/%d", reads, writes)
		}
		q.exec("UPDATE api_tokens SET revoked_at=clock_timestamp() WHERE digest=$1", digest(reply))
	}); err != nil {
		t.Fatal(err)
	}
	call(401, "POST", actions, reply, key, v, msg)
}

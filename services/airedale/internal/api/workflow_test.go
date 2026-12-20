package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testWorkflow(t *testing.T, tag *string, call func(int, string, string, string, string, string, object) object, w, path, admin, single, source, alice string, members map[string]string) {
	get := func(p, a string) object { t.Helper(); return call(200, "GET", p, a, "", "", nil) }
	issue := func(a, kind string, scopes ...string) string {
		return call(200, "POST", w+"/tokens", a, "", "", object{"kind": kind, "scopes": scopes, "expiresAt": time.Now().Add(time.Hour)})["accessToken"].(string)
	}
	act := func(want int, m object) {
		t.Helper()
		get(path, admin)
		call(want, "POST", path+"/actions", admin, "", *tag, m)
	}
	act(200, object{"action": "claim"})
	act(409, object{"action": "claim"})
	act(404, object{"action": "assign", "assigneeId": members["alice"]})
	act(200, object{"action": "assign", "assigneeId": members["admin"]})
	act(200, object{"action": "share", "shared": true})
	call(404, "GET", path, alice, "", "", nil)
	act(200, object{"action": "handoff", "assigneeId": members["admin"], "body": "private"})
	if len(get(path+"/handoffs", admin)["items"].([]any)) != 1 {
		t.Fatal("handoff")
	}
	call(403, "GET", path+"/handoffs", source, "", "", nil)
	msg := object{"body": "public", "visibility": "public"}
	get(path, source)
	old := *tag
	act(200, object{"action": "takeover"})
	call(409, "POST", path+"/messages", source, "", old, msg)
	act(200, object{"action": "release"})
	call(412, "POST", path+"/messages", source, "", old, msg)
	get(path, source)
	key, version := id(), *tag
	posted := call(202, "POST", path+"/messages", source, key, version, msg)
	if call(202, "POST", path+"/messages", source, key, version, msg)["operationId"] != posted["operationId"] {
		t.Fatal("source replay")
	}
	ins := issue(admin, "inspection", "inspection:read", "inspection:reply", "inspection:confirm")
	ip := w + "/inspection/tickets"
	ia := ip + strings.TrimPrefix(path, w+"/tickets") + "/actions"
	call(403, "GET", ip, admin, "", "", nil)
	call(403, "GET", path, ins, "", "", nil)
	readOnly := issue(admin, "inspection", "inspection:read")
	call(403, "POST", ia, readOnly, "", "", object{"action": "reply", "body": "denied"})
	call(403, "POST", ia, readOnly, "", "", object{"action": "request_confirmation", "body": "denied"})
	get(path, admin)
	internal := call(202, "POST", path+"/messages", admin, "", *tag, object{"visibility": "internal", "body": "private"})["resourceId"]
	call(403, "POST", ia, ins, "", "", object{"action": "withdraw", "commentId": internal})
	inspect := func(m object) object {
		t.Helper()
		row := get(ip+"?limit=1", ins)["items"].([]any)[0].(object)
		if len(row) != 6 || row["ticketId"] != strings.TrimPrefix(path, w+"/tickets/") {
			t.Fatal("inspection projection")
		}
		return call(200, "POST", ia, ins, "", row["etag"].(string), m)
	}
	mid := inspect(object{"action": "reply", "body": "response"})["resourceId"]
	inspect(object{"action": "edit", "commentId": mid, "body": "updated"})
	inspect(object{"action": "withdraw", "commentId": mid})
	confirm := object{"action": "request_confirmation", "body": "check"}
	inspect(confirm)
	call(403, "POST", path+"/acceptance", admin, "", "", object{"outcome": "resolved"})
	for _, outcome := range []string{"unresolved", "help", "resolved"} {
		if get(path, single)["status"] != "waiting" {
			t.Fatal("waiting")
		}
		key, version = id(), *tag
		body := object{"outcome": outcome}
		first := call(202, "POST", path+"/acceptance", single, key, version, body)
		if call(202, "POST", path+"/acceptance", single, key, version, body)["operationId"] != first["operationId"] {
			t.Fatal("acceptance replay")
		}
		row := get(path, single)
		switch outcome {
		case "unresolved":
			if row["status"] != "reopened" {
				t.Fatal(outcome)
			}
		case "help":
			if row["control"] != "manual_takeover" {
				t.Fatal(outcome)
			}
			act(200, object{"action": "release"})
		case "resolved":
			if row["completedAt"] == nil {
				t.Fatal(outcome)
			}
		}
		if outcome != "resolved" {
			act(200, confirm)
		}
	}
	if len(get(path+"/acceptance", single)["items"].([]any)) != 3 {
		t.Fatal("acceptance history")
	}
	act(409, confirm)
	get(path, source)
	old = *tag
	call(409, "POST", path+"/messages", source, "", old, msg)
	act(200, object{"action": "reopen"})
	call(412, "POST", path+"/messages", source, "", old, msg)
	act(200, object{"action": "close"})
	t.Log("T08 assignment, handoff, inspection, acceptance, service fencing")
	cli := issue(alice, "cli", "mcp", "tickets:read", "tickets:write", "messages:write")
	team := issue(admin, "api", "mcp", "tickets:read", "tickets:write")
	rpc := func(a string, m object) object {
		t.Helper()
		return call(200, "POST", "/mcp", a, "", "", m)["result"].(object)
	}
	rpc(cli, object{"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": object{"clientInfo": object{"name": "test", "version": "1"}, "capabilities": object{}, "protocolVersion": "2025-06-18"}})
	call(202, "POST", "/mcp", cli, "", "", object{"jsonrpc": "2.0", "method": "notifications/initialized"})
	list := object{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	if len(rpc(cli, list)["tools"].([]any)) != 8 {
		t.Fatal("tools")
	}
	call(403, "POST", "/mcp", admin, "", "", list)
	tid := ""
	tool := func(a, name string, args object) object {
		t.Helper()
		args["workspaceId"] = strings.TrimPrefix(w, "/workspaces/")
		if tid != "" {
			args["ticketId"] = tid
		}
		r := rpc(a, object{"jsonrpc": "2.0", "id": "call", "method": "tools/call", "params": object{"name": name, "arguments": args}})
		var out object
		if json.Unmarshal([]byte(r["content"].([]any)[0].(object)["text"].(string)), &out) != nil {
			t.Fatal(name)
		}
		return out
	}
	tid = tool(cli, "create_ticket", object{"report": object{"summary": "synthetic", "description": "synthetic", "environment": object{"name": "local", "version": "1"}}, "idempotencyKey": id()})["resourceId"].(string)
	readCall := object{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": object{"name": "read_ticket", "arguments": object{"workspaceId": strings.TrimPrefix(w, "/workspaces/"), "ticketId": tid}}}
	call(403, "POST", "/mcp", issue(alice, "api", "mcp"), "", "", readCall)
	call(403, "POST", "/mcp", issue(alice, "api", "tickets:read"), "", "", readCall)
	get(w+"/tickets/"+tid, admin)
	call(202, "POST", w+"/tickets/"+tid+"/messages", admin, "", *tag, object{"visibility": "internal", "body": "private"})
	if len(tool(team, "list_messages", object{})["items"].([]any)) != 0 {
		t.Fatal("MCP private message")
	}
	write := func(a, name string, args object) object {
		t.Helper()
		args["ifMatch"] = tool(a, "read_ticket", object{})["etag"]
		args["idempotencyKey"] = id()
		return tool(a, name, args)
	}
	mid = write(cli, "post_message", object{"body": "test"})["resourceId"]
	write(cli, "edit_message", object{"body": "update", "commentId": mid})
	write(cli, "withdraw_message", object{"commentId": mid})
	write(team, "request_confirmation", object{"body": "check"})
	tool(cli, "list_messages", object{"limit": 1})
	write(cli, "accept_ticket", object{"acceptance": object{"outcome": "resolved"}})
	t.Log("V08 MCP handshake and eight tools")
}

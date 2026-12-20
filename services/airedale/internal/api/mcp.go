package api

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// tools.json contains the dereferenced McpRequest argument schemas from Airedale 1.1.0.
//
//go:embed tools.json
var toolSchemas json.RawMessage

// Discovery requests carry no workspace. Resolve the token inside each
// tenant's RLS scope, then apply the usual live authorization checks.
func (q *request) mcpWorkspace() {
	q.bearer()
	principal := id()
	for _, q.org = range q.organizations() {
		q.scope(principal)
		for _, q.ws = range collect[string](q, "SELECT id::text FROM workspaces WHERE state='active' ORDER BY id") {
			q.scope(principal)
			var found bool
			check(q.row("SELECT EXISTS(SELECT FROM api_tokens WHERE digest=$1)", q.secret).Scan(&found))
			if found {
				return
			}
		}
	}
	q.authenticate()
	require(false, 403)
}

func mcp(q *request) {
	m := q.input
	method, _ := m["method"].(string)
	require(m["jsonrpc"] == "2.0", 400)
	_, str := m["id"].(string)
	_, num := m["id"].(int64)
	require(str || num || method == "notifications/initialized", 400)
	q.rpcID = m["id"]
	delete(m, "id")
	p, _ := m["params"].(object)
	var result object
	if method == "tools/call" {
		fields(m, "method jsonrpc params", "")
		fields(p, "name arguments", "")
		args := p["arguments"].(object)
		ws, _ := args["workspaceId"].(string)
		require(uuid.MatchString(ws), 400)
		q.ws = strings.ToLower(ws)
		q.r.SetPathValue("workspaceId", q.ws)
		q.authorize("mcp")
		require(q.kind == "api" || q.kind == "cli", 403)
		q.callTool(p["name"].(string), args)
		b, e := json.Marshal(q.output)
		check(e)
		result = object{"content": []object{{"type": "text", "text": string(b)}}, "isError": false}
	} else {
		q.mcpWorkspace()
		q.authorize("mcp")
		require(q.kind == "api" || q.kind == "cli", 403)
		switch method {
		case "initialize":
			fields(m, "method jsonrpc params", "")
			fields(p, "protocolVersion clientInfo capabilities", "")
			fields(p["clientInfo"].(object), "name version", "")
			require(p["protocolVersion"] == "2025-06-18", 400)
			result = object{"protocolVersion": p["protocolVersion"], "serverInfo": object{"name": "Airedale", "version": "1.1.0"}, "capabilities": object{"tools": object{}}}
		case "notifications/initialized":
			fields(m, "method jsonrpc", "params")
			require(!str && !num && len(p) == 0, 400)
			q.status = 202
			return
		case "tools/list":
			fields(m, "method jsonrpc", "")
			result = object{"tools": toolSchemas}
		default:
			require(false, 400)
		}
	}
	q.status = 200
	q.etag = ""
	q.output = object{"jsonrpc": "2.0", "id": q.rpcID, "result": result}
}

func (q *request) callTool(name string, a object) {
	const ticketArgs = "workspaceId ticketId"
	const writeArgs = ticketArgs + " idempotencyKey ifMatch"
	if name == "create_ticket" {
		fields(a, "workspaceId idempotencyKey report", "")
		q.op, q.key, q.input = "createTicket", a["idempotencyKey"].(string), a["report"].(object)
		createTicket(q)
		return
	}
	tid, _ := a["ticketId"].(string)
	require(uuid.MatchString(tid), 400)
	q.r.SetPathValue("ticketId", strings.ToLower(tid))
	switch name {
	case "read_ticket":
		fields(a, ticketArgs, "")
		q.op = "readTicket"
		detail(q)
		q.output["etag"] = q.etag
		return
	case "list_messages":
		fields(a, ticketArgs, "cursor limit")
		if n, ok := a["limit"].(int64); ok {
			require(n <= 100, 400)
			q.limit = int(n)
		}
		if c, ok := a["cursor"].(string); ok {
			q.query.Set("cursor", c)
		}
		q.op = "listMessages"
		q.authorize("tickets:read")
		q.converse(tid, true)
		return
	}
	q.key, _ = a["idempotencyKey"].(string)
	q.match, _ = a["ifMatch"].(string)
	require(strongTag.MatchString(q.match), 400)
	q.input = object{}
	switch name {
	case "accept_ticket":
		fields(a, writeArgs+" acceptance", "")
		q.op, q.input = "acceptTicket", a["acceptance"].(object)
		workflow(q)
		return
	case "request_confirmation":
		fields(a, writeArgs+" body", "")
		q.op, q.input = "actOnTicket", object{"action": name, "body": a["body"]}
		workflow(q)
		return
	case "post_message":
		fields(a, writeArgs+" body", "attachmentIds")
		q.op, q.input = "postMessage", object{"visibility": "public", "body": a["body"]}
		if ids, ok := a["attachmentIds"]; ok {
			q.input["attachmentIds"] = ids
		}
	case "edit_message", "withdraw_message":
		if name == "edit_message" {
			fields(a, writeArgs+" commentId body", "")
			q.op = "editMessage"
			q.input["body"] = a["body"]
		} else {
			fields(a, writeArgs+" commentId", "")
			q.op = "withdrawMessage"
			q.input = nil
		}
		mid := a["commentId"].(string)
		require(uuid.MatchString(mid), 400)
		q.r.SetPathValue("commentId", strings.ToLower(mid))
	default:
		require(false, 400)
	}
	conversation(q)
}

package api

import (
	"encoding/json"
	"slices"
	"strings"
)

func registerMCP(add routes) {
	add("POST /mcp", "reportMcp", reportMCP)
	add("POST /api/v1/agents/claims", "claimMcp", claimMCP)
}

func claimMCP(q *request) {
	// U4 must verify a live paired instance before even exposing discovery.
	// A bearer of the right length alone proves nothing.
	q.bearer()
	require(false, 403)
}

func reportMCP(q *request) {
	q.tokenPrincipal()

	require((q.kind == "api" || q.kind == "cli") && slices.Contains(q.scopes, "mcp"), 403)
	m := q.input
	require(m["jsonrpc"] == "2.0", 400)
	method, _ := m["method"].(string)
	rpcID, hasID := m["id"]
	delete(m, "id")
	p, _ := m["params"].(object)
	q.output = nil
	if method == "notifications/initialized" {
		fields(m, "method jsonrpc", "params")
		require(!hasID && len(p) == 0, 400)
		q.status = 202
		return
	}
	_, str := rpcID.(string)
	_, num := rpcID.(int64)
	require(str || num, 400)
	var result object
	switch method {
	case "initialize":
		fields(m, "method jsonrpc params", "")
		fields(p, "protocolVersion clientInfo capabilities", "")
		fields(p["clientInfo"].(object), "name version", "")
		require(p["protocolVersion"] == "2025-06-18", 400)
		result = object{"protocolVersion": p["protocolVersion"], "serverInfo": object{"name": "Airedale", "version": "1.0.0"}, "capabilities": object{"tools": object{}}}
	case "tools/list":
		fields(m, "method jsonrpc", "")
		tools := []object{}
		for _, tool := range reportTools {
			if q.allowedTool(tool) {
				tools = append(tools, object{"name": tool.name, "inputSchema": tool.schema()})
			}
		}
		result = object{"tools": tools}
	case "tools/call":
		fields(m, "method jsonrpc params", "")
		fields(p, "name arguments", "")
		args := p["arguments"].(object)
		require(args["workspaceId"] == q.ws, 403)
		q.rpcID = rpcID
		result = q.callTool(p["name"].(string), args)
	default:
		require(false, 400)
	}
	q.output = object{"jsonrpc": "2.0", "id": rpcID, "result": result}
}

type reportTool struct {
	name, op, required, optional string
	run                          endpoint
}

var reportTools = []reportTool{
	{"read_ticket", "readTicket", "workspaceId ticketId", "", detail},
	{"list_messages", "listMessages", "workspaceId ticketId", "cursor limit", conversation},
	{"create_ticket", "createTicket", "workspaceId idempotencyKey report", "", createTicket},
	{"post_message", "postMessage", "workspaceId ticketId idempotencyKey ifMatch body", "attachmentIds", conversation},
	{"edit_message", "editMessage", "workspaceId ticketId idempotencyKey ifMatch commentId body", "", conversation},
	{"withdraw_message", "withdrawMessage", "workspaceId ticketId idempotencyKey ifMatch commentId", "", conversation},
	{"request_confirmation", "controlTicket", "workspaceId ticketId idempotencyKey ifMatch body", "", workflow},
	{"supplement_ticket", "supplementTicket", "workspaceId ticketId idempotencyKey ifMatch body", "attachmentIds", workflow},
	{"accept_ticket", "acceptTicket", "workspaceId ticketId idempotencyKey ifMatch acceptance", "", workflow},
}

func (q *request) allowedTool(tool reportTool) bool {
	if tool.op == "controlTicket" && !q.editor() {
		return false
	}
	if tool.op == "readTicket" || tool.op == "listMessages" {
		return slices.Contains(q.scopes, "tickets:read")
	}
	return slices.Contains(q.scopes, "tickets:write")
}

func (tool reportTool) schema() object {
	properties := object{}
	for _, key := range strings.Fields(tool.required + " " + tool.optional) {
		var schema = object{"type": "string"}
		switch key {
		case "limit":
			schema = object{"type": "integer", "minimum": 1, "maximum": 100}
		case "attachmentIds":
			schema = object{"type": "array", "items": object{"type": "string", "format": "uuid"}}
		case "report":
			schema = object{"type": "object", "required": []string{"summary", "description"}, "properties": object{"summary": object{"type": "string"}, "description": object{"type": "string"}}}
		case "acceptance":
			schema = object{"type": "object", "required": []string{"outcome"}, "properties": object{"outcome": object{"enum": []string{"resolved", "unresolved", "help"}}, "comment": object{"type": "string"}}}
		}
		properties[key] = schema
	}
	return object{"type": "object", "properties": properties, "required": strings.Fields(tool.required), "additionalProperties": false}
}

func (q *request) callTool(name string, args object) object {
	for _, tool := range reportTools {
		if tool.name != name {
			continue
		}
		require(q.allowedTool(tool), 403)
		fields(args, tool.required, tool.optional)
		q.op = tool.op
		q.r.SetPathValue("workspaceId", q.ws)
		for _, field := range []string{"ticketId", "commentId"} {
			if v, ok := args[field].(string); ok {
				require(uuid7.MatchString(v), 400)
				q.r.SetPathValue(field, strings.ToLower(v))
			}
		}
		if key, ok := args["idempotencyKey"].(string); ok {
			require(operationKey.MatchString(key), 400)
			q.key = key
		}
		if match, ok := args["ifMatch"].(string); ok {
			require(strongTag.MatchString(match), 400)
			q.match = match
		}
		q.input = nil
		switch tool.op {
		case "createTicket":
			q.input = args["report"].(object)
		case "listMessages":
			if limit, ok := args["limit"].(int64); ok {
				require(limit >= 1 && limit <= 100, 400)
				q.limit = int(limit)
			}
			if cursor, ok := args["cursor"].(string); ok {
				require(uuid7.MatchString(cursor), 400)
				q.query.Set("cursor", cursor)
			}
		case "acceptTicket":
			q.input = args["acceptance"].(object)
		case "controlTicket":
			q.input = object{"action": "request_confirmation", "body": args["body"]}
		case "postMessage", "supplementTicket":
			q.input = object{"body": args["body"]}
			if tool.op == "postMessage" {
				q.input["visibility"] = "public"
			}
			if files, ok := args["attachmentIds"]; ok {
				q.input["attachmentIds"] = files
			}
		case "editMessage":
			q.input = object{"body": args["body"]}
		}
		tool.run(q)
		if q.etag != "" {
			q.output["etag"] = q.etag
			q.etag = ""
		}
		b, err := json.Marshal(q.output)
		check(err)
		q.status = 200
		return object{"isError": false, "content": []object{{"type": "text", "text": string(b)}}}
	}

	require(false, 400)
	return nil
}

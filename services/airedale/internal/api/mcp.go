package api

import "slices"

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
		// U3 source access is unavailable. Never advertise historical handlers.
		result = object{"tools": []object{}}
	case "tools/call":
		fields(m, "method jsonrpc params", "")
		fields(p, "name arguments", "")
		args := p["arguments"].(object)
		ws, _ := args["workspaceId"].(string)
		require(ws == q.ws, 403)
		switch p["name"] {
		case "read_ticket", "list_messages":
			require(slices.Contains(q.scopes, "tickets:read"), 403)
		case "create_ticket", "supplement_ticket", "accept_ticket", "request_confirmation", "post_message", "edit_message", "withdraw_message":
			require(slices.Contains(q.scopes, "tickets:write"), 403)
		default:
			require(false, 400)
		}
		// No tool may reach the legacy source or workflow code.
		require(false, 403)
	default:
		require(false, 400)
	}
	q.output = object{"jsonrpc": "2.0", "id": rpcID, "result": result}
}

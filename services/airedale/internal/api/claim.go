package api

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"airedale/internal/automation"
)

func registerClaims(add routes) {
	add("POST /api/v1/agents/claims", "claimMcp", handleClaimMCP)
	add("POST /api/v1/agents/cleanup", "reportCleanup", reportCleanup)
}

var claimTools = []struct{ name, required string }{
	{"task_list", "cursor"},
	{"task_claim", "taskId operationKey"},
	{"task_heartbeat", "attemptId leaseToken"},
	{"task_tool_call", "attemptId leaseToken operationKey tool arguments"},
	{"task_submit", "attemptId leaseToken operationKey result"},
}

func claimDiscovery() []object {
	tools := []object{}
	for _, tool := range claimTools {
		keys := strings.Fields(tool.required)
		props := object{}
		for _, k := range keys {
			switch k {
			case "leaseToken":
				props[k] = object{"type": "integer", "minimum": 1}
			case "arguments", "result":
				props[k] = object{"type": "object"}
			default:
				props[k] = object{"type": "string"}
			}
		}
		tools = append(tools, object{"name": tool.name, "inputSchema": object{"type": "object", "required": keys, "properties": props, "additionalProperties": false}})
	}
	return tools
}

func handleClaimMCP(q *request) {
	holder := q.authenticateAgent()
	m := q.input
	require(m["jsonrpc"] == "2.0", 400)
	rpcID, hasID := m["id"]
	delete(m, "id")
	p, _ := m["params"].(object)
	if m["method"] == "notifications/initialized" {
		fields(m, "jsonrpc method", "params")
		require(!hasID && len(p) == 0, 400)
		q.output = nil
		q.status = 202
		return
	}
	_, str := rpcID.(string)
	_, num := rpcID.(int64)
	require(str || num, 400)
	var result object
	switch m["method"] {
	case "initialize":
		fields(m, "jsonrpc method params", "")
		fields(p, "protocolVersion clientInfo capabilities", "")
		fields(p["clientInfo"].(object), "name version", "")
		require(p["protocolVersion"] == "2025-06-18", 400)
		result = object{"protocolVersion": p["protocolVersion"], "serverInfo": object{"name": "Airedale", "version": "1.0.0"}, "capabilities": object{"tools": object{}}}
	case "tools/list":
		fields(m, "jsonrpc method", "")
		result = object{"tools": claimDiscovery()}
	case "tools/call":
		fields(m, "jsonrpc method params", "")
		fields(p, "name arguments", "")
		out := q.claimCall(holder, p["name"].(string), p["arguments"].(object))
		b, err := json.Marshal(out)
		check(err)
		result = object{"structuredContent": out, "content": []object{{"type": "text", "text": string(b)}}}
	default:
		require(false, 400)
	}
	q.output = object{"jsonrpc": "2.0", "id": rpcID, "result": result}
}

func claimArgs(name string, a object) {
	for _, tool := range claimTools {
		if name != tool.name {
			continue
		}
		keys := strings.Fields(tool.required)
		require(len(keys) == len(a), 400)
		for _, k := range keys {
			s, ok := a[k].(string)
			switch k {
			case "attemptId", "taskId":
				require(ok && uuid7.MatchString(s), 400)
			case "cursor":
				require(ok && (s == "" || uuid7.MatchString(s)), 400)
			case "operationKey":
				require(ok && operationKey.MatchString(s), 400)
			case "leaseToken":
				n, valid := a[k].(int64)
				require(valid && n > 0, 400)
			case "arguments", "result":
				_, valid := a[k].(object)
				require(valid, 400)
			default:
				require(ok, 400)
			}
		}
		return
	}
	require(false, 400)
}

func checkLease(err error) {
	require(!errors.Is(err, automation.ErrFenced), 409)
	check(err)
}

func (q *request) claimCall(holder, name string, a object) object {
	claimArgs(name, a)
	switch name {
	case "task_list":
		return q.claimList(holder, a["cursor"].(string))
	case "task_claim":
		return q.takeClaim(holder, a)
	}
	l := automation.Lease{Holder: holder, AttemptID: a["attemptId"].(string), Token: a["leaseToken"].(int64)}
	// Instance locks serialize calls against cleanup. Never renew a reported
	// attempt, including one whose process exited before the lease expired.
	if name == "task_submit" {
		return q.submitClaim(l, a)
	}
	switch name {
	case "task_heartbeat":
		renewed, err := automation.Heartbeat(q.ctx, q.tx, q.org, q.ws, l)
		checkLease(err)
		deadline := q.claimDeadline(l)
		if renewed.Until.After(deadline) {
			renewed.Until = deadline
		}
		return object{"decision": "continue", "expiresAt": renewed.Until}
	case "task_tool_call":
		checkLease(automation.Guard(q.ctx, q.tx, q.org, q.ws, l))
		// Synthetic jobs have no grants for tools.
		require(false, 403)
	}
	return nil
}

func (q *request) claimDeadline(l automation.Lease) time.Time {
	var deadline time.Time
	check(q.row(`SELECT a.created_at+interval '10 minutes' FROM task_attempts a
 JOIN tasks k ON k.id=a.task_id JOIN agent_definitions d ON d.id::text=k.target
 JOIN agent_instances i ON i.definition_id=d.id
 WHERE a.id=$1 AND a.holder_ref=$2 AND a.lease_token=$3 AND i.id::text=a.holder_ref
 AND d.role='pm' AND k.stage='synthetic_pm' AND a.created_at+interval '10 minutes'>clock_timestamp()
 AND NOT EXISTS (SELECT FROM operation_receipts WHERE action='reportCleanup' AND target_ref=a.id::text)`, l.AttemptID, l.Holder, l.Token).Scan(&deadline))
	return deadline
}

func reportCleanup(q *request) {
	q.recordCleanup(q.authenticateCleanupAgent())
}

func (q *request) recordCleanup(holder string) {
	a := q.input
	require(len(a) == 5, 400)
	attempt, _ := a["attemptId"].(string)
	token, _ := a["leaseToken"].(int64)
	stop, _ := a["stopRef"].(string)
	release, _ := a["releaseRef"].(string)
	_, exitOK := a["exitCode"].(int64)
	require(uuid7.MatchString(attempt) && token > 0 && exitOK && stop != "" && release != "" && release == q.key, 400)
	check(q.row(`SELECT true FROM task_attempts WHERE id=$1 AND holder_ref=$2 AND lease_token=$3 FOR UPDATE`, attempt, holder, token).Scan(nil))
	// Neither the exit status nor these unverified references are stop evidence.
	if !q.replay(attempt) {
		q.exec("UPDATE operation_receipts SET state='reconciling',result=$1 WHERE id=$2", object{"receiptId": q.receipt, "report": a}, q.receipt)
		q.output = object{"receiptId": q.receipt}
	}
	q.status = 202
	q.output = object{"receiptId": q.output["receiptId"], "state": "reconciling"}
}

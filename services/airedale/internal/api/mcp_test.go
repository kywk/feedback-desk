package api

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Simulate only token and membership rows.
type mcpStore struct {
	pgx.Tx
	kind, raw     string
	scopes, roles []string
	revoked       bool
}

func (s *mcpStore) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if !strings.Contains(sql, "set_config") || !strings.HasPrefix(s.raw, strings.Join([]string{args[0].(string), args[1].(string), args[2].(string)}, ".")+".") {
		panic("wrong tenant")
	}
	return pgconn.CommandTag{}, nil
}
func (s *mcpStore) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return loginRow(func(v ...any) error {
		switch {
		case strings.Contains(sql, "auth_agent_instance"):
			return pgx.ErrNoRows
		case strings.Contains(sql, "FROM api_tokens"):
			if s.revoked || args[0] != digest(s.raw) {
				return pgx.ErrNoRows
			}
			*v[0].(*string) = "synthetic"
			*v[1].(*string) = "human"
			*v[2].(*string) = s.kind
			*v[3].(*[]string) = s.scopes
		case strings.Contains(sql, "FROM workspace_members"):
			*v[0].(*string) = id()
			*v[1].(*[]string) = s.roles
		default:
			panic("unexpected query")
		}
		return nil
	})
}

func TestMCPAccess(t *testing.T) {
	ws := id()
	token := strings.Join([]string{id(), ws, id(), strings.Repeat("b", 64)}, ".")
	store := &mcpStore{raw: token, kind: "cli", roles: []string{"reporter"}, scopes: []string{"mcp", "tickets:read", "tickets:write"}}
	run := func(op, auth, body string, want int) (q *request) {
		t.Helper()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		q = &request{r: r, tx: store, ctx: t.Context(), op: op, status: 200}
		defer func() {
			if v := recover(); v != nil {
				q.status = statusOf(v.(failure).err)
			}
			if q.status != want {
				t.Fatalf("%s %s got %d want %d", op, body, q.status, want)
			}
		}()
		q.parse(httptest.NewRecorder())
		if op == "reportMcp" {
			reportMCP(q)
		} else {
			handleClaimMCP(q)
		}
		return q
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	const init = `{"jsonrpc":"2.0","id":"req","method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test","version":"1"},"capabilities":{}}}`
	if got := run("reportMcp", token, init, 200).output; got["id"] != "req" || got["result"].(object)["protocolVersion"] != "2025-06-18" {
		t.Fatal("initialize")
	}
	if run("reportMcp", token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, 202).output != nil {
		t.Fatal("notification leaked principal")
	}
	store.kind = "api"
	if got := run("reportMcp", token, list, 200).output; got["id"] != int64(1) || len(got["result"].(object)["tools"].([]object)) != 8 {
		t.Fatal("unavailable tools")
	}
	run("reportMcp", token, strings.Replace(init, "2025-06-18", "old", 1), 400)
	run("reportMcp", token, strings.Replace(list, `"id":1`, `"id":1,"id":2`, 1), 400)
	store.scopes = []string{"mcp"}
	for _, tool := range []string{"read_ticket", "list_messages", "create_ticket", "supplement_ticket", "accept_ticket", "post_message", "request_confirmation", "edit_message", "withdraw_message"} {
		body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":{"workspaceId":"` + ws + `","ticketId":"` + id() + `"}}}`
		run("reportMcp", token, body, 403)
		run("reportMcp", token, strings.Replace(body, ws, id(), 1), 403)
	}
	run("reportMcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_list","arguments":{"workspaceId":"`+ws+`"}}}`, 400)
	run("reportMcp", strings.Repeat("a", 64), list, 401)
	run("claimMcp", token, list, 401)
	run("claimMcp", "", list, 401)
	run("claimMcp", strings.Repeat("a", 64), list, 401)
	run("claimMcp", strings.Repeat("a", 64), `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"task_list","arguments":{"cursor":""}}}`, 401)
	store.scopes = []string{"mcp"}
	run("reportMcp", token, list, 200)
	run("reportMcp", token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_ticket","arguments":{"workspaceId":"`+ws+`","ticketId":"`+id()+`"}}}`, 403)
	store.revoked = true
	run("reportMcp", token, list, 401)
	store.revoked = false
	store.roles = []string{"workspace_admin"}
	run("reportMcp", token, list, 403)
	store.roles = []string{"developer"}
	store.kind = "service"
	run("reportMcp", token, list, 403)
	store.kind = "cli"
	store.scopes = []string{"tickets:write"}
	run("reportMcp", token, list, 403)
}

func TestMCPRoutes(t *testing.T) {
	h := handler(nil)
	for _, path := range []string{"/bridge", "/bridge/report", "/api/v1/mcp", "/mcp/", "/api/v1/agents/claims/", "/api/v1/agent-pairings/exchange", "/api/v1/agents/cleanup", "/mcp", "/api/v1/agents/claims"} {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		r.Header.Set("Idempotency-Key", "wrong location")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := 404
		if path == "/mcp" || path == "/api/v1/agents/claims" || path == "/api/v1/agent-pairings/exchange" || path == "/api/v1/agents/cleanup" {
			want = 400
		}
		if w.Code != want {
			t.Fatalf("%s got %d", path, w.Code)
		}
	}
}

func TestMCPGrant(t *testing.T) {
	for _, role := range []string{"reporter", "developer", "viewer", "reviewer"} {
		if !canIssue([]string{role}, []string{"mcp", "tickets:read"}) || canIssue([]string{role}, []string{"mcp", "tickets:write"}) != (role == "developer" || role == "reporter") {
			t.Fatal(role)
		}
	}
	for _, role := range []string{"workspace_admin", "organization_admin", "platform_admin", ""} {
		if canIssue([]string{role}, []string{"mcp"}) {
			t.Fatal(role)
		}
	}
	for _, kind := range []string{"service", "inspection"} {
		t.Run(kind, func(t *testing.T) {
			user := id()
			q := &request{user: user, roles: []string{"workspace_admin"}, input: object{"kind": kind, "userId": user, "scopes": []string{"mcp"}, "expiresAt": "2030-01-01T00:00:00Z"}}
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != 400 {
					t.Fatal("must reject mcp before issuance")
				}
			}()
			q.issueToken()
		})
	}
}

package mcp

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCP(t *testing.T) {
	for _, tc := range []struct {
		method, params string
		want           int
	}{
		{"initialize", `{"protocolVersion":"2025-06-18"}`, 200},
		{"notifications/initialized", "{}", 202},
		{"tools/list", "{}", 200},
		{"tools/call", `{"name":"task_list","arguments":{"cursor":"","workspace":"x"}}`, 422},
		{"tools/call", `{"name":"task_list","arguments":{"cursor":"","cursor":""}}`, 400},
		{"tools/call", `{"name":"task_list","arguments":{"cursor":""}}`, 403},
	} {
		req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{"id":1,"jsonrpc":"2.0","method":"`+tc.method+`","params":`+tc.params+`}`))
		w := httptest.NewRecorder()
		Server{}.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatal(tc.method, w.Code)
		}
		if tc.method == "tools/list" {
			var msg struct{ Result struct{ Tools []Object } }
			if json.Unmarshal(w.Body.Bytes(), &msg) != nil || len(msg.Result.Tools) != 6 {
				t.Fatal("missing tools")
			}
		}
	}
}

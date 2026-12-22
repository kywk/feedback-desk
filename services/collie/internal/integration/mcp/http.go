package mcp

import (
	"bytes"
	"collie/internal/agent"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"strings"
)

var schemas = map[string]string{
	"task_pair":      "code",
	"task_list":      "cursor",
	"task_claim":     "taskId operationKey",
	"task_heartbeat": "attemptId leaseToken",
	"task_submit":    "attemptId leaseToken operationKey result",
	"task_tool_call": "attemptId leaseToken operationKey tool arguments",
}

func schema(name string, f fields) (Object, bool) {
	props := Object{}
	required := strings.Fields(schemas[name])
	valid := len(required) > 0 && len(required) == len(f)
	for _, key := range required {
		v := f[key]
		typ := Object{"type": "string"}
		switch key {
		case "leaseToken":
			typ = Object{"type": "integer", "minimum": 1}
			var n int64
			valid = valid && json.Unmarshal(v, &n) == nil && n > 0
		case "result", "arguments":
			typ = Object{"type": "object"}
			valid = valid && len(v) > 0 && v[0] == '{'
		default:
			valid = valid && len(v) > 0 && v[0] == '"' && (key == "cursor" || strings.TrimSpace(f.str(key)) != "")
		}
		props[key] = typ
	}
	return Object{"type": "object", "required": required, "properties": props, "additionalProperties": false}, valid
}

// Reject ambiguous duplicate keys, including nested result and tool objects.
func unique(d *json.Decoder) bool {
	tok, err := d.Token()
	if err != nil {
		return false
	}
	switch tok {
	case json.Delim('{'), json.Delim('['):
		seen := map[any]bool{}
		for d.More() {
			if tok == json.Delim('{') {
				k, err := d.Token()
				if err != nil || seen[k] {
					return false
				}
				seen[k] = true
			}
			if !unique(d) {
				return false
			}
		}
		_, err = d.Token()
	}
	return err == nil
}

func (s Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/bridge/report" && r.Method == "POST" && r.Header.Get("Origin") == "" {
		s.report(w, r)
		return
	}
	if r.URL.Path != "/mcp" && r.URL.Path != "/bridge" {
		http.NotFound(w, r)
		return
	}
	if r.Method != "POST" {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(405)
		return
	}
	if r.Header.Get("Origin") != "" {
		w.WriteHeader(403)
		return
	}
	var req struct {
		JSONRPC, Method string
		ID              json.RawMessage
		Params          struct {
			Name, ProtocolVersion string
			Arguments             fields
		}
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || json.Unmarshal(b, &req) != nil || !unique(json.NewDecoder(bytes.NewReader(b))) || req.JSONRPC != "2.0" {
		w.WriteHeader(400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	reply := func(status int, v any) {
		out := Object{"jsonrpc": "2.0", "id": req.ID}
		if status == 200 {
			out["result"] = v
		} else {
			out["error"] = Object{"code": -32000 - status, "message": http.StatusText(status)}
		}
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(out)
	}
	switch req.Method {
	case "initialize":
		version := req.Params.ProtocolVersion
		switch version {
		case "2025-03-26", "2025-06-18", "2025-11-25":
		default:
			version = "2025-06-18"
		}
		reply(200, Object{"protocolVersion": version, "capabilities": Object{"tools": Object{}}, "serverInfo": Object{"name": "collie", "version": "1.0"}})
		return
	case "notifications/initialized":
		w.WriteHeader(202)
		return
	case "ping":
		reply(200, Object{})
		return
	case "tools/list":
		var tools []Object
		for name := range schemas {
			if onlyTrials(r.Context()) && (name == "task_pair" || name == "task_tool_call") {
				continue
			}
			spec, _ := schema(name, nil)
			tools = append(tools, Object{"name": name, "inputSchema": spec})
		}
		reply(200, Object{"tools": tools})
		return
	case "tools/call":
	default:
		reply(400, nil)
		return
	}
	name, f := req.Params.Name, req.Params.Arguments
	if _, ok := schema(name, f); !ok {
		reply(422, nil)
		return
	}
	if onlyTrials(r.Context()) && (name == "task_pair" || name == "task_tool_call") {
		reply(403, nil)
		return
	}
	var result Object
	if name == "task_pair" {
		result, err = s.pair(r.Context(), f.str("code"), r.URL.Path[1:])
	} else {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(token) != 64 {
			reply(403, nil)
			return
		}
		ctx, authErr := s.authenticate(r.Context(), token, r.URL.Path[1:])
		if authErr != nil {
			err = authErr
		} else {
			result, err = s.call(ctx, name, f)
		}
	}
	if err != nil {
		status := 503
		switch {
		case errors.Is(err, agent.ErrInvalid):
			status = 422
		case errors.Is(err, agent.ErrDenied), errors.Is(err, pgx.ErrNoRows):
			status = 403
		case errors.Is(err, agent.ErrConflict):
			status = 409
		}
		reply(status, nil)
		return
	}
	raw, _ := json.Marshal(result)
	reply(200, Object{"content": []Object{{"type": "text", "text": string(raw)}}, "structuredContent": result})
}

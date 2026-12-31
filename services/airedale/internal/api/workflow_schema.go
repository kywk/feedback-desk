package api

import (
	"encoding/json"
	"slices"
	"strings"
)

// The workflow grammar has recursive conditions and heterogeneous arrays.
// Keep duplicate-key checks local without widening other request bodies.
func workflowValue(d *json.Decoder, depth int) any {
	return decodeValue(d, depth, false)
}
func decodeValue(d *json.Decoder, depth int, nullable bool) any {
	t, err := d.Token()
	require(err == nil && depth < 128, 400)
	if nullable && t == nil {
		return nil
	}
	switch v := t.(type) {
	case json.Delim:
		if v == '{' {
			m := object{}
			for d.More() {
				key, err := d.Token()
				k, ok := key.(string)
				_, dup := m[k]
				require(err == nil && ok && !dup, 400)
				m[k] = decodeValue(d, depth+1, nullable)
			}
			end, err := d.Token()
			require(err == nil && end == json.Delim('}'), 400)
			return m
		}
		require(v == '[', 400)
		a := []any{}
		for d.More() {
			a = append(a, decodeValue(d, depth+1, nullable))
		}
		end, err := d.Token()
		require(err == nil && end == json.Delim(']'), 400)
		return a
	case json.Number:
		n, err := v.Int64()
		require(err == nil, 400)
		return n
	case string:
		require(strings.TrimSpace(v) != "" && !strings.ContainsRune(v, 0), 400)
		return v
	case bool:
		return v
	}
	require(false, 400)
	return nil
}
func workflowObject(v any) object { m, ok := v.(object); require(ok, 400); return m }
func workflowFields(m object, required, optional string) {
	for _, k := range strings.Fields(required) {
		require(m[k] != nil, 400)
	}
	allowed := strings.Fields(required + " " + optional)
	for k := range m {
		require(slices.Contains(allowed, k), 400)
	}
}
func workflowEnum(m object, k, options string) string {
	s := sdlcString(m, k)
	require(slices.Contains(strings.Fields(options), s), 400)
	return s
}
func workflowKey(m object, k string) string {
	s := sdlcString(m, k)
	require(sdlcNode.MatchString(s), 400)
	return s
}
func workflowList(v any) []any { a, ok := v.([]any); require(ok, 400); return a }
func workflowStrings(v any, ids bool) []string {
	a := workflowList(v)
	out := []string{}
	seen := map[string]bool{}
	for i, raw := range a {
		s, ok := raw.(string)
		require(ok, 400)
		if ids {
			s = strings.ToLower(s)
			require(uuid7.MatchString(s), 400)
			a[i] = s
		}
		require(!seen[s], 400)
		seen[s] = true
		out = append(out, s)
	}
	return out
}
func workflowNonnegative(v any) { n, ok := v.(int64); require(ok && n >= 0, 400) }
func workflowCondition(v any) {
	m := workflowObject(v)
	if m["artifact"] != nil {
		workflowKey(m, "artifact")
		require(len(m) == 1, 400)
		return
	}
	switch workflowEnum(m, "operator", "and or equals in") {
	case "and", "or":
		a := workflowList(m["conditions"])
		require(len(a) > 0 && len(m) == 2, 400)
		for _, c := range a {
			workflowCondition(c)
		}
	default:
		workflowEnum(m, "field", "priority result sourceKind reason")
		require(len(m) == 3, 400)
		if m["operator"] == "in" {
			require(len(workflowStrings(m["values"], false)) > 0, 400)
		} else {
			sdlcString(m, "value")
		}
	}
}
func workflowStage(n object) {
	workflowFields(n, "nodeId kind name processor inputs outputs ruleVersionIds", "helpRole contextSources limits completion")
	sdlcString(n, "name")
	workflowStrings(n["inputs"], false)
	workflowStrings(n["ruleVersionIds"], true)
	if n["helpRole"] != nil {
		workflowKey(n, "helpRole")
	}
	if n["completion"] != nil {
		workflowCondition(n["completion"])
	}
	if n["contextSources"] != nil {
		for _, s := range workflowStrings(n["contextSources"], false) {
			choices([]string{s}, "ticket upstream agents_md knowledge")
		}
	}
	if n["limits"] != nil {
		l := workflowObject(n["limits"])
		require(len(l) > 0, 400)
		workflowFields(l, "", "heartbeatSeconds missedHeartbeats warnAfterSeconds stallSeconds totalSeconds maxRetries maxRepeatedErrors maxTokens maxCostMicros")
		for k, v := range l {
			if k == "maxRetries" || k == "maxCostMicros" {
				workflowNonnegative(v)
			} else {
				sdlcPositive(l, k)
			}
		}
	}
	p := workflowObject(n["processor"])
	if workflowEnum(p, "type", "ai human") == "human" {
		workflowFields(p, "type role approvalRequired", "decisionPolicy")
		sdlcString(p, "role")
		required, ok := p["approvalRequired"].(bool)
		require(ok, 400)
		if raw, present := p["decisionPolicy"]; present {
			workflowPolicyShape(workflowObject(raw), required)
		}
	} else {
		workflowFields(p, "type roles skillVersionIds manualNodeId exceptionNodeId", "")
		require(len(workflowStrings(p["roles"], false)) > 0, 400)
		workflowStrings(p["skillVersionIds"], true)
		workflowKey(p, "manualNodeId")
		workflowKey(p, "exceptionNodeId")
	}
	seen := map[string]bool{}
	for _, raw := range workflowList(n["outputs"]) {
		o := workflowObject(raw)
		workflowFields(o, "key source required format verification", "")
		workflowKey(o, "key")
		workflowEnum(o, "source", "summary changes tests evidenceIds")
		workflowEnum(o, "format", "text markdown diff test_report version deployment evidence")
		workflowEnum(o, "verification", "nonempty evidence human_review")
		_, ok := o["required"].(bool)
		key := hash(o)
		require(ok && !seen[key], 400)
		seen[key] = true
	}
}
func workflowShape(d object) {
	workflowFields(d, "nodes edges", "entryNodeId")
	if d["entryNodeId"] != nil {
		workflowKey(d, "entryNodeId")
	}
	for _, raw := range workflowList(d["nodes"]) {
		n := workflowObject(raw)
		workflowKey(n, "nodeId")
		switch workflowEnum(n, "kind", "stage fork join_all join_any end branch") {
		case "stage":
			workflowStage(n)
		case "fork":
			workflowKey(n, "joinNodeId")
			require(len(n) == 3, 400)
		case "join_any":
			workflowEnum(n, "remaining", "stop independent")
			require(len(n) == 3, 400)
		default:
			require(len(n) == 2, 400)
		}
	}
	for _, raw := range workflowList(d["edges"]) {
		e := workflowObject(raw)
		required := "from to priority event"
		workflowKey(e, "from")
		workflowKey(e, "to")
		workflowNonnegative(e["priority"])
		if workflowEnum(e, "event", "complete approve skip help failure timeout resume return") == "return" {
			required += " maxVisits maxSeconds maxCostMicros escalationNodeId"
			sdlcPositive(e, "maxVisits")
			sdlcPositive(e, "maxSeconds")
			workflowNonnegative(e["maxCostMicros"])
			workflowKey(e, "escalationNodeId")
		}
		workflowFields(e, required, "condition")
		if e["condition"] != nil {
			workflowCondition(e["condition"])
		}
	}
}

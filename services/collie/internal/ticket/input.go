package ticket

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
)

func parse(d *json.Decoder, depth int) (any, error) {
	if depth > 6 {
		return nil, bad
	}
	t, e := d.Token()
	if e != nil || t == nil {
		return nil, bad
	}
	switch t {
	case json.Delim('{'):
		m := obj{}
		for d.More() {
			k, e := d.Token()
			key, ok := k.(string)
			if e != nil || !ok || m[key] != nil {
				return nil, bad
			}
			m[key], e = parse(d, depth+1)
			if e != nil {
				return nil, e
			}
		}
		_, e = d.Token()
		return m, e
	case json.Delim('['):
		a := []string{}
		for d.More() {
			x, e := d.Token()
			v, ok := x.(string)
			if e != nil || !ok || strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
				return nil, bad
			}
			a = append(a, v)
		}
		_, e = d.Token()
		return a, e
	}
	if v, ok := t.(string); ok && (strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0)) {
		return nil, bad
	}
	return t, nil
}
func str(m obj, k string) string { x, _ := m[k].(string); return x }
func one(v, values string) bool  { return slices.Contains(strings.Fields(values), v) }
func fields(m obj, req, opt string) bool {
	for _, k := range strings.Fields(req) {
		if m[k] == nil {
			return false
		}
	}
	for k := range m {
		if !one(k, req+" "+opt) {
			return false
		}
	}
	return true
}
func number(x any, min float64) bool {
	n, ok := x.(float64)
	return ok && n >= min && n <= math.MaxInt32 && math.Trunc(n) == n
}
func unique(a []string) bool {
	seen := map[string]bool{}
	for _, v := range a {
		if seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

const statuses = "new open in_progress waiting resolved closed cancelled"
const controls = "active paused blocked manual_takeover cancelled reconciling"

func queryOK(action, k, v string) bool {
	if strings.HasPrefix(action, "list") && one(k, "cursor limit") {
		return true
	}
	if action == "listTicketJobs" {
		return k == "eventId" || k == "state" && one(v, "pending leased completed failed cancelled reconciling quarantined")
	}
	if action == "listTicketReceipts" {
		return k == "operationId" && valid(v)
	}
	if action != "listTickets" {
		return false
	}
	switch k {
	case "sourceKind":
		return one(v, "builtin airedale jira gitlab")
	case "status":
		return one(v, statuses)
	case "control":
		return one(v, controls)
	case "connectionId", "assigneeId":
		return valid(v)
	default:
		return one(k, "keyword projectRef sourceState progress issueType label priority component")
	}
}
func settings(m obj, create bool) ([]string, error) {
	if create {
		if !fields(m, "connectionRef projectRef mode trigger permissions", "filters intervalSeconds enabled native") || !valid(str(m, "connectionRef")) || str(m, "projectRef") == "" {
			return nil, bad
		}
		if m["enabled"] == nil {
			m["enabled"] = true
		}
		if m["filters"] == nil {
			m["filters"] = obj{}
		}
	} else if !fields(m, "mode trigger permissions filters enabled", "intervalSeconds native") {
		return nil, bad
	}
	if _, ok := m["enabled"].(bool); !ok || m["intervalSeconds"] != nil && !number(m["intervalSeconds"], 1) {
		return nil, bad
	}
	f, ok := m["filters"].(obj)
	if !ok || !fields(f, "", "issueTypes statuses labels priorities components query") {
		return nil, bad
	}
	for k, x := range f {
		if k == "query" {
			if str(f, k) == "" {
				return nil, bad
			}
		} else if a, ok := x.([]string); !ok || !unique(a) {
			return nil, bad
		}
	}
	t, _ := m["trigger"].(obj)
	switch str(t, "kind") {
	case "manual", "automatic":
		if !fields(t, "kind", "") {
			return nil, bad
		}
	case "label", "command":
		if !fields(t, "kind value", "") || str(t, "value") == "" {
			return nil, bad
		}
	default:
		return nil, bad
	}
	actions := []string{"read"}
	switch m["mode"] {
	case "api":
		actions = append(actions, "sync")
	case "webhook":
		actions = append(actions, "webhook")
	case "hybrid":
		actions = append(actions, "sync", "webhook")
	default:
		return nil, bad
	}
	p, _ := m["permissions"].(obj)
	level := str(p, "level")
	if level != "read" {
		actions = append(actions, "comment")
	}
	switch level {
	case "read", "comment":
		if !fields(p, "level", "") {
			return nil, bad
		}
	case "update", "transition":
		a, ok := p["fields"].([]string)
		if !ok || !unique(a) {
			return nil, bad
		}
		if level == "transition" {
			b, _ := p["transitions"].([]string)
			if !fields(p, "level transitions fields", "") || len(b) == 0 || !unique(b) {
				return nil, bad
			}
		} else if len(a) == 0 || !fields(p, "level fields", "") {
			return nil, bad
		}
		actions = append(actions, "update")
	default:
		return nil, bad
	}
	return actions, nil
}

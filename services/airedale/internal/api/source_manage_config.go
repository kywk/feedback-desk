package api

import (
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
)

func sourceKeys(m object, required, optional string) {
	for _, k := range strings.Fields(required) {
		require(m[k] != nil, 400)
	}
	allowed := strings.Fields(required + " " + optional)
	for k := range m {
		require(slices.Contains(allowed, k), 400)
	}
}

func sourceStrings(m object, key string, min int) {
	values, ok := m[key].([]string)
	require(ok && len(values) >= min, 400)
	seen := map[string]bool{}
	for _, value := range values {
		require(strings.TrimSpace(value) != "" && !seen[value], 400)
		seen[value] = true
	}
}

func sourceConfig(input, old object) (json.RawMessage, bool) {
	cfg := maps.Clone(input)
	if old == nil {
		sourceKeys(cfg, "connectionRef projectRef native mode trigger permissions", "filters intervalSeconds enabled autoTriage")
		delete(cfg, "connectionRef")
		delete(cfg, "projectRef")
		if cfg["filters"] == nil {
			cfg["filters"] = object{}
		}
		if cfg["enabled"] == nil {
			cfg["enabled"] = true
		}
		if cfg["autoTriage"] == nil {
			cfg["autoTriage"] = true
		}
	} else {
		sourceKeys(cfg, "mode trigger permissions filters enabled", "native intervalSeconds autoTriage")
		if cfg["autoTriage"] == nil {
			cfg["autoTriage"] = old["autoTriage"]
		}
	}
	enabled, ok := cfg["enabled"].(bool)
	require(ok, 400)
	delete(cfg, "enabled")
	_, ok = cfg["autoTriage"].(bool)
	require(ok, 400)
	if v, exists := cfg["intervalSeconds"]; exists {
		n, ok := v.(int64)
		require(ok && n > 0, 400)
	}
	mode, _ := cfg["mode"].(string)
	choices([]string{mode}, "api webhook hybrid")
	previous, _ := old["native"].(object)
	if cfg["native"] == nil && old != nil {
		cfg["native"] = previous
		if mode == "api" {
			cfg["native"] = object{"deployment": previous["deployment"]}
		}
	}
	native, ok := cfg["native"].(object)
	require(ok, 400)
	if mode == "api" {
		fields(native, "deployment", "")
	} else {
		fields(native, "deployment ingress verifySecretRef", "")
		choices([]string{native["ingress"].(string)}, "receiver direct")
		native = maps.Clone(native)
		native["verifySecretRef"] = connectionID(native["verifySecretRef"])
		cfg["native"] = native
	}
	choices([]string{native["deployment"].(string)}, "jira_cloud jira_data_center gitlab_com gitlab_self_managed")
	require(old == nil || native["deployment"] == previous["deployment"], 422)
	trigger, ok := cfg["trigger"].(object)
	require(ok, 400)
	switch trigger["kind"] {
	case "manual", "automatic":
		fields(trigger, "kind", "")
	case "label", "command":
		fields(trigger, "kind value", "")
	default:
		require(false, 400)
	}
	p, ok := cfg["permissions"].(object)
	require(ok, 400)
	switch p["level"] {
	case "read", "comment":
		fields(p, "level", "")
	case "update":
		sourceKeys(p, "level fields", "")
		sourceStrings(p, "fields", 1)
	case "transition":
		sourceKeys(p, "level fields transitions", "")
		sourceStrings(p, "fields", 0)
		sourceStrings(p, "transitions", 1)
	default:
		require(false, 400)
	}
	filters, ok := cfg["filters"].(object)
	require(ok, 400)
	sourceKeys(filters, "", "issueTypes statuses labels priorities components query")
	for k, v := range filters {
		if k == "query" {
			_, ok := v.(string)
			require(ok, 400)
		} else {
			sourceStrings(filters, k, 0)
		}
	}
	raw, err := json.Marshal(cfg)
	check(err)
	return raw, enabled
}

func sourceWebhook(kind, binding, ingress string) string {
	env := "AIREDALE_WEBHOOK_ORIGIN"
	if ingress == "receiver" {
		env = "AIREDALE_RECEIVER_ORIGIN"
	}
	origin := strings.TrimSuffix(os.Getenv(env), "/")
	u, err := url.Parse(origin)
	require(err == nil && strings.HasPrefix(origin, "https://") && u.Hostname() != "" && u.User == nil && u.Path == "" && !strings.ContainsAny(origin, "?#\\ "), 503)
	return origin + "/webhooks/" + kind + "/" + binding
}

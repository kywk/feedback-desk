package ticket

import (
	"encoding/json"
	"net/url"
	"os"
	"slices"
	"strings"
)

// Indexed by grant UUID. Only references and trusted probe results, never credentials.
type nativePolicy struct {
	Endpoint         string
	SecretRef        string
	Deployment       string
	VerifySecretRefs []string
	Capabilities     json.RawMessage
}

func (s *request) webhookOrigin(config obj) string {
	n, _ := config["native"].(obj)
	if n["ingress"] != "receiver" {
		return s.Origin
	}
	raw := os.Getenv("COLLIE_RECEIVER_ORIGIN")
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || raw != "https://"+u.Host {
		return ""
	}
	return raw
}

func (b binding) nativeSettings(m obj, apiSecret string, actions []string) ([]string, error) {
	n, _ := m["native"].(obj)
	if b.kind == "airedale" {
		if m["native"] != nil {
			return nil, invalid
		}
		return actions, nil
	}
	d := str(n, "deployment")
	old, _ := b.config["native"].(obj)
	if !(b.kind == "jira" && one(d, "jira_cloud jira_data_center") || b.kind == "gitlab" && one(d, "gitlab_com gitlab_self_managed")) || old != nil && old["deployment"] != d {
		return nil, invalid
	}
	var policies map[string]nativePolicy
	if json.Unmarshal([]byte(os.Getenv("COLLIE_NATIVE_GRANTS")), &policies) != nil {
		return nil, hidden
	}
	p, ok := policies[b.grant]
	if !ok || p.Endpoint != b.endpoint || apiSecret == "" || p.SecretRef != apiSecret {
		return nil, hidden
	}
	if d != p.Deployment {
		return nil, invalid
	}
	if m["mode"] == "api" {
		if !fields(n, "deployment", "") {
			return nil, invalid
		}
	} else {
		ref := strings.ToLower(str(n, "verifySecretRef"))
		if !fields(n, "deployment ingress verifySecretRef", "") || !one(str(n, "ingress"), "direct receiver") || !valid(ref) || ref == apiSecret {
			return nil, invalid
		}
		if !slices.Contains(p.VerifySecretRefs, ref) {
			return nil, hidden
		}
		for id, other := range policies {
			if ref == other.SecretRef || id != b.grant && slices.Contains(other.VerifySecretRefs, ref) {
				return nil, hidden
			}
		}
		n["verifySecretRef"] = ref
	}
	// Preserve requested settings, but never grant more than the last trusted probe.
	var caps obj
	if len(p.Capabilities) > 0 && string(p.Capabilities) != "null" {
		v, e := parse(json.NewDecoder(strings.NewReader(string(p.Capabilities))), 0)
		if e != nil {
			return nil, invalid
		}
		caps, _ = v.(obj)
		if _, e = settings(obj{"trigger": obj{"kind": "manual"}, "permissions": caps, "enabled": true, "filters": obj{}, "mode": "api"}, false); e != nil {
			return nil, invalid
		}
		m["capabilities"] = caps
	}
	return slices.DeleteFunc(actions, func(a string) bool {
		switch a {
		case "comment":
			return !one(str(caps, "level"), "comment update transition")
		case "update":
			requested, _ := m["permissions"].(obj)
			return !allowsUpdate(requested, caps)
		}
		return false
	}), nil
}

// The shared update action must not enable an unprobed field or transition.
func allowsUpdate(requested, caps obj) bool {
	if !one(str(caps, "level"), "update transition") || !one(str(requested, "level"), "update transition") {
		return false
	}
	for _, key := range []string{"fields", "transitions"} {
		wanted, _ := requested[key].([]string)
		allowed, _ := caps[key].([]string)
		for _, v := range wanted {
			if !slices.Contains(allowed, v) {
				return false
			}
		}
	}
	return true
}

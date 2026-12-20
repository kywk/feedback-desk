package receiver

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"
)

const limit = 1 << 20

// Check every object before decoding, including provider extension fields.
func unique(raw []byte) bool {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > 64 {
			return false
		}
		t, e := d.Token()
		if e != nil {
			return false
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			if t == json.Delim('{') {
				k, _ := d.Token()
				key := strings.ToLower(k.(string))
				if seen[key] {
					return false
				}
				seen[key] = true
			}
			if !visit(depth + 1) {
				return false
			}
		}
		_, e = d.Token()
		return e == nil
	}
	return visit(0)
}
func single(h http.Header) bool {
	for _, k := range []string{"Authorization", "X-Hub-Signature", "X-Atlassian-Webhook-Identifier", "X-Gitlab-Token", "X-Gitlab-Event", "X-Gitlab-Event-UUID", "If-Match", "Idempotency-Key"} {
		if v := h.Values(k); len(v) > 1 || len(v) == 1 && (strings.TrimSpace(v[0]) == "" || strings.Contains(v[0], ",")) {
			return false
		}
	}
	return true
}

package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
)

// The Collie regression consumes the verified wire payload alongside the
// original signed request. No database or network is needed.
func TestNativeHints(t *testing.T) {
	var samples []any
	for _, tc := range []struct{ provider, hook, body string }{
		{"jira", "", `{"webhookEvent":"jira:issue_updated","timestamp":1767225600000,"issue":{"id":"101","fields":{"project":{"id":"7"},"updated":"2026-01-01T08:00:01.123+0800"}},"changelog":{"id":"42"}}`},
		{"jira", "", `{"webhookEvent":"comment_created","timestamp":1767225600000,"issue":{"id":"101","fields":{"project":{"id":"7"}}},"comment":{"id":"2","created":"2026-01-01T00:00:01Z","updated":"2026-01-01T00:00:02Z"}}`},
		{"gitlab", "Issue Hook", issue},
		{"gitlab", "Note Hook", `{"object_kind":"note","project":{"id":7},"object_attributes":{"id":2,"action":"update","noteable_type":"Issue","noteable_id":101,"updated_at":"2026-01-01 00:00:00 UTC"},"issue":{"id":101,"iid":1}}`},
	} {
		r := route
		r.Provider = tc.provider
		headers := http.Header{}
		raw := []byte(tc.body)
		if r.Provider == "jira" {
			mac := hmac.New(sha256.New, []byte(r.Secret))
			mac.Write(raw)
			headers.Set("X-Hub-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
		} else {
			headers.Set("X-Gitlab-Token", r.Secret)
			headers.Set("X-Gitlab-Event", tc.hook)
		}
		event, h, err := r.verify(headers, raw)
		if err != nil {
			t.Fatal(err)
		}
		item := map[string]any{"provider": r.Provider, "deliveryId": binding, "eventId": event, "leaseToken": "1", "leaseUntil": "2026-01-02T00:00:00Z", "payload": h}
		samples = append(samples, map[string]any{"provider": r.Provider, "headers": headers, "body": tc.body, "batch": map[string]any{"items": []any{item}}})
	}
	if path := os.Getenv("R5_HINT_OUTPUT"); path != "" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := json.NewEncoder(f).Encode(samples); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRejectInvalidNote(t *testing.T) {
	headers := http.Header{}
	headers.Set("X-Gitlab-Token", route.Secret)
	headers.Set("X-Gitlab-Event", "Note Hook")
	const note = `{"object_kind":"note","project":{"id":7},"object_attributes":{"id":2,"noteable_type":"Issue","updated_at":"2026-01-01T00:00:00Z",EXTRA},"issue":{"id":101,"iid":1}}`
	for _, field := range []string{`"noteable_id":102`, `"action":"delete"`, `"action":1`} {
		if _, _, err := route.verify(headers, []byte(strings.Replace(note, "EXTRA", field, 1))); err != invalid {
			t.Errorf("%s: %v", field, err)
		}
	}
}

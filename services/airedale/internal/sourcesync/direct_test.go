package sourcesync

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"

	"airedale/internal/source"
	"airedale/internal/tracker"
)

func TestDirectNative(t *testing.T) {
	secret := []byte("synthetic")
	headers := http.Header{}
	jira := `{"webhookEvent":"comment_created","timestamp":1200,"issue":{"id":11,"fields":{"project":{"key":"AB"}}},"comment":{"id":"3","created":"2026-01-02T12:23:34.000+0800"}}`
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(jira))
	headers.Set("X-Hub-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	if !authentic("jira", headers, []byte(jira), secret) || authentic("jira", headers, []byte(jira+" "), secret) {
		t.Fatal("raw signature")
	}
	b := source.Binding{Kind: "jira", ID: "one", ProjectRef: "AB"}
	b.Grant.Endpoint = "https://tracker.invalid"
	event, h, err := parseNative(b, headers, []byte(jira))
	if err != nil || event == "" || h.ExternalID != "11" || h.CommentID != "3" || h.ChangeRef != "created-2026-01-02T04:23:34Z" {
		t.Fatal(h, err)
	}
	again, _, _ := parseNative(b, headers, []byte(jira+" "))
	if again != event {
		t.Fatal("fallback identity must be stable")
	}
	headers.Set("X-Atlassian-Webhook-Identifier", "one")
	key, _, _ := parseNative(b, headers, []byte(jira))
	b.ID = "two"
	other, _, _ := parseNative(b, headers, []byte(jira))
	if key == event || other == key {
		t.Fatal("event namespace")
	}
	for _, bad := range []string{jira + jira, strings.Replace(jira, `"id":11`, `"id":11,"ID":22`, 1), strings.Replace(jira, "AB", "BA", 1), strings.Replace(jira, `"id":11`, `"id":11,"self":"https://other.invalid"`, 1), strings.Replace(jira, `"3"`, "null", 1)} {
		if _, _, e := parseNative(b, headers, []byte(bad)); e == nil {
			t.Error("accepted invalid Jira event")
		}
	}
	headers.Set("X-Gitlab-Token", string(secret))
	if !authentic("gitlab", headers, nil, secret) || authentic("gitlab", headers, nil, []byte("other")) {
		t.Fatal("token")
	}
	headers.Set("X-Gitlab-Event", "Note Hook")
	b.Kind, b.ProjectRef = "gitlab", "7"
	note := `{"object_kind":"note","project":{"id":7},"issue":{"id":11,"iid":2},"object_attributes":{"id":5,"noteable_type":"Issue","noteable_id":11,"updated_at":"2026-01-02 04:23:34 UTC"}}`
	_, h, err = parseNative(b, headers, []byte(note))
	if err != nil || h.ExternalID != "11" || h.CommentID != "5" || h.ChangeRef != "comment.created" {
		t.Fatal(h, err)
	}
	for _, bad := range []string{strings.Replace(note, "Issue", "MergeRequest", 1), strings.Replace(note, `"id":7`, `"id":8`, 1), strings.Replace(note, `"noteable_id":11`, `"noteable_id":2`, 1), strings.Replace(note, `"iid":2`, `"iid":0`, 1)} {
		if _, _, e := parseNative(b, headers, []byte(bad)); e == nil {
			t.Error("accepted invalid GitLab note")
		}
	}
	headers.Set("X-Gitlab-Event", "Issue Hook")
	if _, _, e := parseNative(b, headers, []byte(note)); e == nil {
		t.Fatal("wrong header")
	}
}

func TestDirectIssueIdentity(t *testing.T) {
	b := source.Binding{Kind: "gitlab", ID: "binding", ProjectRef: "7"}
	headers := http.Header{}
	headers.Set("X-Gitlab-Event", "Issue Hook")
	issue := `{"object_kind":"issue","project":{"id":"7"},"object_attributes":{"id":"9007199254740993","iid":23,"action":"close","updated_at":"2026-01-02T04:23:34Z"}}`
	first, h, err := parseNative(b, headers, []byte(issue))
	if err != nil || h.ExternalID != "9007199254740993" || h.ChangeRef != "ticket.closed" {
		t.Fatal(h, err)
	}
	second, _, err := parseNative(b, headers, []byte(strings.Replace(issue, "close", "reopen", 1)))
	if err != nil || second == first {
		t.Fatal("distinct native transitions")
	}
	b.Kind = "jira"
	deletion := `{"webhookEvent":"jira:issue_deleted","issue":{"id":11,"fields":{"project":{"id":7},"updated":"2026-01-02T04:23:34Z"}}}`
	if _, _, err := parseNative(b, nil, []byte(deletion)); err != ErrEvent {
		t.Fatal("deletion without timestamp")
	}
	_, h, err = parseNative(b, nil, []byte(`{"timestamp":1200,`+deletion[1:]))
	if err != nil || h.OccurredAt.UnixMilli() != 1200 || h.matches("jira", tracker.Issue{ID: "11", UpdatedAt: h.OccurredAt}) {
		t.Fatal("deletion must not be inferred", err)
	}
}

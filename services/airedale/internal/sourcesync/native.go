package sourcesync

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"airedale/internal/source"
)

var (
	ErrSignature  = errors.New("invalid webhook signature")
	ErrPayload    = errors.New("invalid webhook JSON")
	ErrEvent      = errors.New("invalid webhook event")
	nativeDecimal = regexp.MustCompile("^[1-9][0-9]{0,18}$")
)

func authentic(kind string, headers http.Header, raw, secret []byte) bool {
	if len(bytes.TrimSpace(secret)) == 0 {
		return false
	}
	switch kind {
	case "jira":
		sig, ok := strings.CutPrefix(headers.Get("X-Hub-Signature"), "sha256=")
		if !ok || len(sig) != sha256.Size*2 {
			return false
		}
		got, err := hex.DecodeString(sig)
		mac := hmac.New(sha256.New, secret)
		mac.Write(raw)
		return err == nil && hmac.Equal(got, mac.Sum(nil))
	case "gitlab":
		want := sha256.Sum256(secret)
		got := sha256.Sum256([]byte(headers.Get("X-Gitlab-Token")))
		return hmac.Equal(got[:], want[:])
	}
	return false
}

type nativeObject = map[string]any

func child(m nativeObject, key string) nativeObject { v, _ := m[key].(nativeObject); return v }
func number(m nativeObject, key string) string {
	v, ok := m[key].(string)
	if !ok {
		n, _ := m[key].(json.Number)
		v = n.String()
	}
	if !nativeDecimal.MatchString(v) {
		return ""
	}
	return v
}
func nativeTime(v any, layout string) time.Time {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, _ = time.Parse(layout, s)
	}
	return t.UTC()
}
func sameSite(m nativeObject, key, endpoint string) bool {
	v, exists := m[key]
	if !exists {
		return true
	}
	s, _ := v.(string)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.Contains(u.Path, "\\") || strings.Contains("/"+u.Path+"/", "/../") {
		return false
	}
	base, err := url.Parse(endpoint)
	return err == nil && strings.EqualFold(base.Host, u.Host) && strings.HasPrefix(u.Path+"/", strings.TrimSuffix(base.Path, "/")+"/")
}

func parseNative(b source.Binding, headers http.Header, raw []byte) (string, hint, error) {
	var m nativeObject
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !source.UniqueJSON(raw) || dec.Decode(&m) != nil || m == nil {
		return "", hint{}, ErrPayload
	}
	var h hint
	var event string
	switch b.Kind {
	case "jira":
		event = headers.Get("X-Atlassian-Webhook-Identifier")
		h = jiraHint(b, m)
	case "gitlab":
		event = headers.Get("X-Gitlab-Event-UUID")
		h = gitlabHint(b, m, headers.Get("X-Gitlab-Event"))
	}
	if h.ExternalID == "" || h.ChangeRef == "" || h.Kind == "comment" && h.CommentID == "" || h.OccurredAt.IsZero() || h.OccurredAt.Year() > 9999 || h.OccurredAt.Year() < 1 || len(event) > 256 || strings.ContainsRune(event, 0) {
		return "", hint{}, ErrEvent
	}
	// Separate provider identifiers from synthesized identities and scope both
	// to the binding even when several projects share one connection.
	if event == "" {
		event = digest("native", b.Grant.InstanceKey, b.ProjectRef, h)
	} else {
		event = digest("provider", event)
	}
	return digest(b.ID, b.Kind, event), h, nil
}

func jiraHint(b source.Binding, m nativeObject) hint {
	issue := child(m, "issue")
	fields := child(issue, "fields")
	project := child(fields, "project")
	if (number(project, "id") != b.ProjectRef && project["key"] != b.ProjectRef) || !sameSite(issue, "self", b.Grant.Endpoint) {
		return hint{}
	}
	comment := child(m, "comment")
	if _, present := m["comment"]; present && number(comment, "id") == "" {
		return hint{}
	}
	h := hint{Kind: "issue", ExternalID: number(issue, "id")}
	action, _ := m["webhookEvent"].(string)
	var at any
	switch action {
	case "jira:issue_created":
		at = fields["created"]
	case "jira:issue_updated":
		at = fields["updated"]
	case "jira:issue_deleted":
	case "comment_created", "comment_updated", "comment_deleted":
		h.Kind = "comment"
		h.CommentID = number(comment, "id")
		at = comment["updated"]
		if action == "comment_created" && comment["created"] != nil && comment["created"] != "" {
			at = comment["created"]
		}
	default:
		return hint{}
	}
	if timestamp, present := m["timestamp"]; present {
		n, _ := timestamp.(json.Number)
		ms, err := n.Int64()
		if err != nil || ms <= 0 {
			return hint{}
		}
		h.OccurredAt = time.UnixMilli(ms).UTC()
	}
	if at != nil && at != "" {
		h.OccurredAt = nativeTime(at, "2006-01-02T15:04:05Z0700")
	}
	_, verb, _ := strings.Cut(action, "_")
	h.ChangeRef = verb + "-" + h.OccurredAt.Format(time.RFC3339Nano)
	return h
}

func gitlabHint(b source.Binding, m nativeObject, event string) hint {
	p := child(m, "project")
	if number(p, "id") != b.ProjectRef || !sameSite(p, "web_url", b.Grant.Endpoint) {
		return hint{}
	}
	a := child(m, "object_attributes")
	action, ok := a["action"].(string)
	if !ok && a["action"] != nil {
		return hint{}
	}
	h := hint{Kind: "issue", OccurredAt: nativeTime(a["updated_at"], "2006-01-02 15:04:05 UTC")}
	issue := a
	switch event {
	case "Issue Hook":
		if m["object_kind"] != "issue" {
			return hint{}
		}
		h.ChangeRef = map[string]string{"open": "ticket.created", "update": "ticket.updated", "close": "ticket.closed", "reopen": "ticket.reopened"}[action]
	case "Note Hook":
		if m["object_kind"] != "note" || a["noteable_type"] != "Issue" {
			return hint{}
		}
		issue = child(m, "issue")
		if _, present := a["noteable_id"]; present && number(a, "noteable_id") != number(issue, "id") {
			return hint{}
		}
		h.Kind = "comment"
		h.CommentID = number(a, "id")
		h.ChangeRef = map[string]string{"": "comment.created", "create": "comment.created", "update": "comment.updated"}[action]
	default:
		return hint{}
	}
	if number(issue, "iid") == "" {
		return hint{}
	}
	h.ExternalID = number(issue, "id")
	return h
}

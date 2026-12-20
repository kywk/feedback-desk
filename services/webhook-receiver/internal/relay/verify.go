package relay

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Route struct {
	Binding, Provider, Endpoint, Project, Consumer, SecretRef string
	Secret, PullToken, OpsToken                               string
}
type hint struct {
	External string    `json:"externalId"`
	Kind     string    `json:"kind"`
	Comment  string    `json:"commentId,omitempty"`
	At       time.Time `json:"occurredAt"`
	Change   string    `json:"changeRef"`
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func same(a, b string) bool {
	return a != "" && hmac.Equal([]byte(digest([]byte(a))), []byte(digest([]byte(b))))
}

type object = map[string]any

func sub(m object, k string) object { v, _ := m[k].(object); return v }

var decimal = regexp.MustCompile("^[1-9][0-9]*$")

func id(m object, k string) string {
	s := fmt.Sprint(m[k])
	if decimal.MatchString(s) {
		return s
	}
	return ""
}
func parseTime(v any) time.Time {
	if n, ok := v.(json.Number); ok {
		if ms, e := n.Int64(); e == nil && ms > 0 {
			return time.UnixMilli(ms).UTC()
		}
	}
	s, _ := v.(string)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05-0700", "2006-01-02 15:04:05 UTC"} {
		if t, e := time.Parse(layout, s); e == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}
func (r Route) verify(headers http.Header, raw []byte) (string, hint, error) {
	var h hint
	jira := r.Provider == "jira"
	if jira {
		mac := hmac.New(sha256.New, []byte(r.Secret))
		mac.Write(raw)
		sig, ok := strings.CutPrefix(headers.Get("X-Hub-Signature"), "sha256=")
		b, e := hex.DecodeString(sig)
		if !ok || e != nil || !hmac.Equal(b, mac.Sum(nil)) {
			return "", h, unauth
		}
	} else if !same(r.Secret, headers.Get("X-Gitlab-Token")) {
		return "", h, unauth
	}
	var m object
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !unique(raw) || d.Decode(&m) != nil || m == nil {
		return "", h, bad
	}
	issue := sub(m, "issue")
	h.Kind = "issue"
	var event, action string
	if jira {
		event = headers.Get("X-Atlassian-Webhook-Identifier")
		action, _ = m["webhookEvent"].(string)
		project := sub(sub(issue, "fields"), "project")
		if id(project, "id") != r.Project && project["key"] != r.Project {
			return "", h, invalid
		}
		if self, ok := issue["self"]; ok && !r.onSite(self) {
			return "", h, invalid
		}
		h.At = parseTime(m["timestamp"])
		comment := sub(m, "comment")
		if _, ok := m["comment"]; ok && id(comment, "id") == "" {
			return "", h, invalid
		}
		switch action {
		case "jira:issue_created", "jira:issue_updated", "jira:issue_deleted":
		case "comment_created", "comment_updated", "comment_deleted":
			h.Kind = "comment"
			h.Comment = id(comment, "id")
			if h.At.IsZero() {
				h.At = parseTime(comment["updated"])
			}
		default:
			return "", h, invalid
		}
		h.Change = id(sub(m, "changelog"), "id")
	} else {
		event = headers.Get("X-Gitlab-Event-UUID")
		p := sub(m, "project")
		if id(p, "id") != r.Project {
			return "", h, invalid
		}
		if site, ok := p["web_url"]; ok && !r.onSite(site) {
			return "", h, invalid
		}
		a := sub(m, "object_attributes")
		h.At = parseTime(a["updated_at"])
		switch headers.Get("X-Gitlab-Event") {
		case "Issue Hook":
			if m["object_kind"] != "issue" {
				return "", h, invalid
			}
			issue = a
			action, _ = a["action"].(string)
			switch action {
			case "open", "update", "close", "reopen":
			default:
				return "", h, invalid
			}
		case "Note Hook":
			if m["object_kind"] != "note" || a["noteable_type"] != "Issue" {
				return "", h, invalid
			}
			action = "note"
			h.Kind = "comment"
			h.Comment = id(a, "id")
		default:
			return "", h, invalid
		}
		if id(issue, "iid") == "" {
			return "", h, invalid
		}
	}
	h.External = id(issue, "id")
	if h.External == "" || h.Kind == "comment" && h.Comment == "" || h.At.IsZero() || h.At.Year() > 9999 || len(event) > 256 || strings.ContainsRune(event, 0) {
		return "", h, invalid
	}
	if h.Change == "" {
		h.Change = action + "@" + h.At.Format(time.RFC3339Nano)
	}
	if event == "" {
		key, _ := json.Marshal([]any{r.Endpoint, r.Project, action, h})
		event = digest(key)
	}
	return event, h, nil
}
func (r Route) onSite(v any) bool {
	s, _ := v.(string)
	u, e := url.Parse(s)
	if e != nil || u.User != nil {
		return false
	}
	base, e := url.Parse(r.Endpoint)
	return e == nil && u.Scheme == "https" && strings.EqualFold(u.Host, base.Host) && strings.HasPrefix(u.Path+"/", strings.TrimSuffix(base.Path, "/")+"/")
}

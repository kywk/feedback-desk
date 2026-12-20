package jira

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

// Use the smallest rune in each SimpleFold cycle, as encoding/json does.
// Lowercasing alone misses aliases such as ſ and S.
func foldRune(r rune) rune {
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}

// Reject duplicate keys, including case aliases accepted by encoding/json.
func unique(d *json.Decoder, depth int) bool {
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
			k, e := d.Token()
			if e != nil {
				return false
			}
			key := strings.Map(foldRune, k.(string))
			if seen[key] {
				return false
			}
			seen[key] = true
		}
		if !unique(d, depth+1) {
			return false
		}
	}
	_, e = d.Token()
	return e == nil
}
func header(h http.Header, key string) []string {
	var result []string
	for k, v := range h {
		if strings.EqualFold(k, key) {
			result = append(result, v...)
		}
	}
	return result
}
func eventKey(r native.Route, h native.Hint) string {
	return fmt.Sprintf("jira-%x", sha256.Sum256([]byte(strings.Join([]string{r.Endpoint, r.Project, h.ExternalID, h.Kind, h.CommentID, h.ChangeRef, revision(h.OccurredAt)}, "\x00"))))
}
func (a *Adapter) Verify(ctx context.Context, r native.Route, headers http.Header, raw []byte) (string, native.Hint, error) {
	var zero native.Hint
	sig, ids := header(headers, "X-Hub-Signature"), header(headers, "X-Atlassian-Webhook-Identifier")
	if r != a.route || uuid.Validate(r.VerifySecretRef) != nil || a.policy.Secret == nil || len(raw) > 1<<20 || len(sig) != 1 || len(ids) > 1 || !strings.HasPrefix(sig[0], "sha256=") {
		return "", zero, source.Hidden
	}
	secret, e := a.policy.Secret(ctx, r)
	if e != nil || len(secret) == 0 {
		return "", zero, source.Hidden
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(raw)
	supplied, e := hex.DecodeString(sig[0][7:])
	if e != nil || !hmac.Equal(mac.Sum(nil), supplied) || !utf8.Valid(raw) || !unique(json.NewDecoder(bytes.NewReader(raw)), 0) {
		return "", zero, source.Hidden
	}
	var v struct {
		WebhookEvent string
		Timestamp    int64
		Issue        struct {
			ID     json.Number
			Fields struct {
				Created, Updated string
				Project          struct {
					ID  json.Number
					Key string
				}
			}
		}
		Comment struct {
			ID               json.Number
			Created, Updated string
		}
	}
	if json.Unmarshal(raw, &v) != nil || !decimal.MatchString(v.Issue.ID.String()) {
		return "", zero, source.Hidden
	}
	p := v.Issue.Fields.Project
	if (p.ID != "" || p.Key != "") && r.Project != p.ID.String() && r.Project != p.Key {
		return "", zero, source.Hidden
	}
	h := native.Hint{ExternalID: v.Issue.ID.String(), Kind: "issue"}
	var at string
	switch v.WebhookEvent {
	case "jira:issue_created":
		h.ChangeRef = "created"
		at = v.Issue.Fields.Created
	case "jira:issue_updated":
		h.ChangeRef = "updated"
		at = v.Issue.Fields.Updated
	case "jira:issue_deleted":
		h.ChangeRef = "deleted"
	case "comment_created", "comment_updated", "comment_deleted":
		h.Kind = "comment"
		h.CommentID = v.Comment.ID.String()
		if !decimal.MatchString(h.CommentID) {
			return "", zero, source.Hidden
		}
		h.ChangeRef = strings.TrimPrefix(v.WebhookEvent, "comment_")
		at = v.Comment.Updated
		if h.ChangeRef == "created" && v.Comment.Created != "" {
			at = v.Comment.Created
		}
	default:
		return "", zero, source.Hidden
	}
	h.OccurredAt = date(at)
	if at == "" && v.Timestamp > 0 {
		h.OccurredAt = time.UnixMilli(v.Timestamp).UTC()
	}
	if h.OccurredAt.IsZero() || h.OccurredAt.Year() > 9999 {
		return "", zero, source.Hidden
	}
	h.ChangeRef += "-" + revision(h.OccurredAt)
	id := eventKey(r, h)
	if r.Deployment == Cloud && len(ids) == 1 {
		id = ids[0]
		if strings.TrimSpace(id) == "" || len(id) > 256 || strings.ContainsAny(id, "\r\n\x00") {
			return "", zero, source.Hidden
		}
	}
	return id, h, nil
}

// UnambiguousJSON applies the webhook key rules to approved native write
// documents, including nested Jira field values.
func UnambiguousJSON(raw []byte) bool {
	return utf8.Valid(raw) && json.Valid(raw) && unique(json.NewDecoder(bytes.NewReader(raw)), 0)
}

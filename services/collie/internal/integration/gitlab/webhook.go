package gitlab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/source"
	"collie/internal/source/native"
	"github.com/google/uuid"
)

func header(h http.Header, key string) string {
	var values []string
	for k, v := range h {
		if strings.EqualFold(k, key) {
			values = append(values, v...)
		}
	}
	if len(values) != 1 {
		return ""
	}
	return values[0]
}
func unique(d *json.Decoder, depth int) bool {
	t, e := d.Token()
	if depth > 64 || e != nil {
		return false
	}
	if t != json.Delim('{') && t != json.Delim('[') {
		return true
	}
	keys := map[string]bool{}
	for d.More() {
		if t == json.Delim('{') {
			k, e := d.Token()
			if e != nil {
				return false
			}
			key := strings.ToLower(k.(string))
			if keys[key] {
				return false
			}
			keys[key] = true
		}
		if !unique(d, depth+1) {
			return false
		}
	}
	_, e = d.Token()
	return e == nil
}

type object struct{ ID, IID json.Number }
type hook struct {
	Kind           string `json:"object_kind"`
	Project, Issue object
	Attr           struct {
		object
		Action  string
		Type    string      `json:"noteable_type"`
		Target  json.Number `json:"noteable_id"`
		Updated string      `json:"updated_at"`
	} `json:"object_attributes"`
}

func (g *Adapter) Verify(ctx context.Context, r native.Route, headers http.Header, raw []byte) (string, native.Hint, error) {
	bad := native.Hint{}
	if r != g.route || uuid.Validate(r.VerifySecretRef) != nil || len(raw) > 1<<20 {
		return "", bad, source.Hidden
	}
	secret, e := g.access.Secret(ctx, r)
	if e != nil {
		return "", bad, e
	}
	got, want := sha256.Sum256([]byte(header(headers, "X-Gitlab-Token"))), sha256.Sum256([]byte(secret))
	if secret == "" || subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return "", bad, source.Hidden
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v hook
	if !utf8.Valid(raw) || !unique(d, 0) || json.Unmarshal(raw, &v) != nil || v.Project.ID.String() != r.Project {
		return "", bad, source.Hidden
	}
	if _, e = d.Token(); e != io.EOF {
		return "", bad, source.Hidden
	}
	attr := v.Attr
	at, e := time.Parse(time.RFC3339Nano, attr.Updated)
	if e != nil {
		at, e = time.Parse("2006-01-02 15:04:05 UTC", attr.Updated)
	}
	if e != nil || at.IsZero() {
		return "", bad, source.Hidden
	}
	h := native.Hint{OccurredAt: at.UTC(), Kind: v.Kind}
	event := header(headers, "X-Gitlab-Event")
	switch {
	case v.Kind == "issue" && event == "Issue Hook":
		if !number(attr.IID.String()) {
			return "", bad, source.Hidden
		}
		h.ExternalID = attr.ID.String()
		h.ChangeRef = map[string]string{"open": "ticket.created", "update": "ticket.updated", "close": "ticket.closed", "reopen": "ticket.reopened"}[attr.Action]
	case v.Kind == "note" && event == "Note Hook" && attr.Type == "Issue":
		if !number(v.Issue.IID.String()) || attr.Target != "" && attr.Target != v.Issue.ID {
			return "", bad, source.Hidden
		}
		h.ExternalID = v.Issue.ID.String()
		h.CommentID = attr.ID.String()
		h.Kind = "comment"
		if !number(h.CommentID) {
			return "", bad, source.Hidden
		}
		h.ChangeRef = map[string]string{"": "comment.created", "create": "comment.created", "update": "comment.updated"}[attr.Action]
	}
	if !number(h.ExternalID) || h.ChangeRef == "" {
		return "", bad, source.Hidden
	}
	id := header(headers, "X-Gitlab-Event-UUID")
	if id == "" {
		id = g.key(h)
	} else if uuid.Validate(id) != nil {
		return "", bad, source.Hidden
	}
	return id, h, nil
}
func (a *Adapter) key(h native.Hint) string {
	return fmt.Sprintf("gitlab:%x", sha256.Sum256([]byte(strings.Join([]string{a.route.Endpoint, a.route.Project, h.ExternalID, h.CommentID, h.ChangeRef, stamp(h.OccurredAt)}, "\x00"))))
}

func (a *Adapter) Resolve(ctx context.Context, b source.Binding, id string, h native.Hint) ([]byte, bool, error) {
	if !b.Staff || strings.TrimSpace(id) == "" || len(id) > 256 || h.ExternalID != b.ExternalID || h.OccurredAt.IsZero() {
		return nil, false, source.Hidden
	}
	g, e := a.connect(ctx, b.Reference)
	if e != nil {
		return nil, false, e
	}
	if !reflect.DeepEqual(g.Binding, b) {
		return nil, false, source.Hidden
	}
	r, e := g.read(h.ExternalID)
	if e != nil {
		return nil, false, e
	}
	c, ok, e := g.evaluate(r, id, h)
	if e != nil {
		return nil, false, e
	}
	m := map[string]string{"schema_version": "1.0", "connection_id": a.route.Binding, "event_id": id, "external_id": c.TicketID, "type": c.Kind, "source_revision": c.SourceRevision, "occurred_at": stamp(c.OccurredAt)}
	if c.CommentID != "" {
		m["comment_id"] = c.CommentID
	}
	raw, e := json.Marshal(m)
	return raw, ok, e
}

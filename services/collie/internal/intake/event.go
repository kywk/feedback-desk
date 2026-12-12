// Package intake normalizes verified source notifications before persistence.
package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"collie/internal/adapters"
)

var (
	ErrInvalid = errors.New("invalid ticket event")
	ErrDenied  = errors.New("unconfirmed source scope or operation")
)

// DecodeEvent rejects duplicate, unknown, non-string and case-aliased fields.
func DecodeEvent(raw []byte) (adapters.Event, error) {
	var e adapters.Event
	fields := map[string]*string{
		"schema_version": &e.SchemaVersion, "event_id": &e.EventID,
		"type": &e.Type, "external_id": &e.ExternalID,
		"source_revision": &e.SourceRevision, "occurred_at": &e.OccurredAt,
		"comment_id": &e.CommentID,
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); !utf8.Valid(raw) || err != nil || t != json.Delim('{') {
		return adapters.Event{}, ErrInvalid
	}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return adapters.Event{}, ErrInvalid
		}
		key, _ := k.(string)
		dst := fields[key]
		if dst == nil || d.Decode(dst) != nil || !valid(*dst) {
			return adapters.Event{}, ErrInvalid
		}
		delete(fields, key)
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return adapters.Event{}, ErrInvalid
	}
	if _, err := d.Token(); err != io.EOF || !validate(e, false) {
		return adapters.Event{}, ErrInvalid
	}
	return e, nil
}

func valid(values ...string) bool {
	for _, s := range values {
		if strings.TrimSpace(s) == "" || strings.ContainsRune(s, 0) || !utf8.ValidString(s) {
			return false
		}
	}
	return true
}

func validate(e adapters.Event, poll bool) bool {
	if e.SchemaVersion != "1.0" || !valid(e.ExternalID, e.SourceRevision) || (!poll && (!valid(e.EventID) || utf8.RuneCountInString(e.EventID) > 256)) {
		return false
	}
	if _, err := time.Parse(time.RFC3339Nano, e.OccurredAt); err != nil {
		return false
	}
	switch e.Type {
	case "comment.created", "comment.updated", "comment.deleted":
		return valid(e.CommentID)
	case "ticket.created", "ticket.updated", "ticket.closed", "ticket.deleted", "ticket.reopened", "analysis.requested":
		return e.CommentID == "" || valid(e.CommentID)
	default:
		return false
	}
}

type Channel string

const (
	Push Channel = "push"
	Poll Channel = "poll"
)

type Normalized struct {
	Connection adapters.Connection
	Event      adapters.Event
	Digest     string
}

func digest(v any) string {
	b, _ := json.Marshal(v) // only fixed string records
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// Normalize takes the authenticated binding, never scope from the envelope.
// Deduplicate by organization, source instance and event ID. A different
// Digest for that key is a conflict. Poll timestamps must be source times.
func Normalize(c adapters.Connection, caps adapters.Capabilities, ch Channel, e adapters.Event) (Normalized, error) {
	if !valid(c.ID, c.OrganizationID, c.ProjectID, c.SourceInstance, c.ServiceAccountID) ||
		!(ch == Push && caps.Events || ch == Poll && caps.Polling) {
		return Normalized{}, ErrDenied
	}
	if !validate(e, ch == Poll) {
		return Normalized{}, ErrInvalid
	}
	if ch == Poll {
		e.EventID = "poll:" + digest([]string{e.ExternalID, e.CommentID, e.SourceRevision, e.Type})
	}
	at, _ := time.Parse(time.RFC3339Nano, e.OccurredAt)
	e.OccurredAt = at.UTC().Format(time.RFC3339Nano)
	return Normalized{Connection: c, Event: e, Digest: digest(e)}, nil
}

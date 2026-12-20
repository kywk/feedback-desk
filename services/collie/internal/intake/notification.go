package intake

import (
	"bytes"
	"encoding/json"
	"io"
	"time"
	"unicode/utf8"

	"collie/internal/source"
	"github.com/google/uuid"
)

// Notification parses contracts/events/ticket.schema.json. Binding is the
// authenticated route, not a scope chosen by the event sender.
func Notification(raw []byte, binding string) (source.Change, error) {
	var c source.Change
	var schema, conn, at string
	fields := map[string]*string{"schema_version": &schema, "connection_id": &conn, "event_id": &c.EventID, "type": &c.Kind, "external_id": &c.TicketID, "source_revision": &c.SourceRevision, "occurred_at": &at, "comment_id": &c.CommentID}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, e := dec.Token(); !utf8.Valid(raw) || e != nil || t != json.Delim('{') {
		return source.Change{}, ErrInvalid
	}
	for dec.More() {
		token, e := dec.Token()
		k, _ := token.(string)
		v := fields[k]
		if e != nil || v == nil || dec.Decode(v) != nil || !valid(*v) {
			return source.Change{}, ErrInvalid
		}
		delete(fields, k)
	}
	if t, e := dec.Token(); e != nil || t != json.Delim('}') {
		return source.Change{}, ErrInvalid
	}
	if _, e := dec.Token(); e != io.EOF || schema != "1.0" || uuid.Validate(conn) != nil {
		return source.Change{}, ErrInvalid
	}
	if conn != binding {
		return source.Change{}, ErrDenied
	}
	var err error
	c.OccurredAt, err = time.Parse(time.RFC3339Nano, at)
	if err != nil || !validChange(c) {
		return source.Change{}, ErrInvalid
	}
	return c, nil
}

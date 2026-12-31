package api

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"time"

	"airedale/internal/tracker"
	"github.com/jackc/pgx/v5"
)

func registerChanges(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/changes", "readChanges", readChanges)
}

// The native and external journals have independent commit-ordered counters.
// Keep both offsets, even for a page with no visible rows.
type changeCursor struct {
	Native, External int64
	Binding          string
}

func (q *request) changeCursor() changeCursor {
	var c changeCursor
	if raw := q.query.Get("cursor"); raw != "" {
		data, err := base64.RawURLEncoding.DecodeString(raw)
		require(err == nil && json.Unmarshal(data, &c) == nil && c.Native >= 0 && c.External >= 0 &&
			c.Binding == hash(q.ws, q.actor, q.kind, c.Native, c.External), 400)
	}
	return c
}

const changePage = `
WITH events AS (
 (SELECT false AS remote,sequence AS seq,e.id,e.report_id AS ticket_id,e.revision::text AS revision,e.kind,e.occurred_at,e.message_id::text AS comment_id
 FROM report_events e WHERE sequence>$1 AND
 (kind IN ('ticket.created','ticket.updated','ticket.reopened','ticket.closed','ticket.deleted','analysis.requested')
 OR kind IN ('comment.created','comment.updated','comment.deleted') AND EXISTS
 (SELECT FROM messages m WHERE m.report_id=e.report_id AND m.id=e.message_id AND m.visibility='public'))
 ORDER BY sequence LIMIT 25)
 UNION ALL
 (SELECT true,seq,id,ticket_id,source_revision,kind,occurred_at,comment_id
 FROM source_changes WHERE seq>$2 AND kind IN
 ('ticket.created','ticket.updated','ticket.reopened','ticket.closed','ticket.deleted','analysis.requested',
  'comment.created','comment.updated','comment.deleted')
 ORDER BY seq LIMIT 25)
)
SELECT remote,seq,id,ticket_id,revision,kind,occurred_at,coalesce(comment_id,'')
FROM events ORDER BY remote,seq`

func readChanges(q *request) {
	q.authorize("tickets:read")
	c := q.changeCursor()
	type event struct {
		Remote                     bool
		Seq                        int64
		ID, Ticket, Revision, Kind string
		At                         time.Time
		Comment                    string
	}
	rows, err := q.tx.Query(q.ctx, changePage, c.Native, c.External)
	check(err)
	events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[event])
	check(err)
	items := []object{}
	type access struct {
		ext *externalTicket
		ok  bool
	}
	seen := map[string]access{}
	progress := map[string]object{}
	for _, e := range events {
		if e.Remote {
			c.External = e.Seq
		} else {
			c.Native = e.Seq
		}
		a, found := seen[e.Ticket]
		if !found {
			a.ext, a.ok = q.ticketAccess(e.Ticket)
			seen[e.Ticket] = a
		}
		if !a.ok || e.Remote != (a.ext != nil) {
			continue
		}
		if !q.team() && e.Kind == "analysis.requested" {
			continue
		}
		item := object{"eventId": e.ID, "ticketId": e.Ticket, "sourceRevision": e.Revision, "kind": e.Kind, "occurredAt": e.At}
		if e.Comment != "" {
			if a.ext != nil && e.Kind != "comment.deleted" && !slices.ContainsFunc(a.ext.issue.Messages, func(m tracker.Message) bool { return m.ID == e.Comment }) {
				continue
			}
			if a.ext != nil {
				e.Comment = externalChild(e.Ticket, "commentId", e.Comment)
			}
			item["commentId"] = e.Comment
		}
		if progress[e.Ticket] == nil {
			progress[e.Ticket] = q.publicProgress(e.Ticket, a.ext)
		}
		item["publicProgress"] = progress[e.Ticket]
		items = append(items, item)
	}
	c.Binding = hash(q.ws, q.actor, q.kind, c.Native, c.External)
	data, err := json.Marshal(c)
	check(err)
	q.output = object{"changes": items, "nextCursor": base64.RawURLEncoding.EncodeToString(data)}
}

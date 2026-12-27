package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"airedale/internal/tracker"
)

// Scope remote numeric IDs to a ticket and collection. Keep the ticket's
// UUIDv7 timestamp and generate the opaque suffix deterministically.
func externalChild(tid, collection, ref string) string {
	h := hash(tid, collection, ref)
	return tid[:15] + h[:3] + "-8" + h[3:6] + "-" + h[6:18]
}

func (q *request) externalChildren() {
	e := q.external
	var rows []object
	key := "attachmentId"
	switch q.op {
	case "listMessages":
		key = "commentId"
		for _, m := range e.issue.Messages {
			author := "team"
			if m.AuthorID == e.issue.ReporterID {
				author = "reporter"
			}
			item := object{
				key: externalChild(e.tid, key, m.ID), "authorRef": m.AuthorID, "authorName": m.AuthorID,
				"authorKind": author, "visibility": "public", "origin": "human",
				"revision": m.UpdatedAt.UTC().Format(time.RFC3339Nano), "occurredAt": m.CreatedAt,
				"body": m.Body, "attachmentIds": []string{},
			}
			if m.AuthorID == e.actor && uuid7.MatchString(m.Operation) {
				var known bool
				check(q.row(`SELECT EXISTS(SELECT FROM operation_receipts WHERE actor_ref=$1 AND action='postMessage' AND target_ref=$2 AND operation_id=$3 AND external_ref=$4 AND state='recorded')`, q.actor, e.tid, m.Operation, m.ID).Scan(&known))
				if known {
					item["operationId"] = m.Operation
				}
			}
			rows = append(rows, item)
		}
	case "listAttachments", "downloadAttachment":
		for _, a := range e.issue.Attachments {
			aid := externalChild(e.tid, key, a.ID)
			if q.op == "downloadAttachment" && aid == q.r.PathValue(key) {
				q.downloadExternal(a)
				return
			}
			mediaType := a.ContentType
			if strings.TrimSpace(mediaType) == "" {
				mediaType = "application/octet-stream"
			}
			rows = append(rows, object{key: aid, "name": a.Name, "mediaType": mediaType, "size": a.Size, "authorRef": "source", "visibility": "public", "revision": e.issue.Revision})
		}
		require(q.op != "downloadAttachment", 404)
	default:
		require(false, 403)
	}
	// The cursor is a member of the live, authorized collection.
	cursor := q.cursor()
	if cursor != "" {
		idx := slices.IndexFunc(rows, func(m object) bool { return m[key] == cursor })
		require(idx >= 0, 400)
		rows = rows[idx+1:]
	}
	q.page(rows, key)
	if q.op == "listMessages" && q.output["nextCursor"] == nil {
		delete(q.output, "nextCursor")
	}
}

func (q *request) externalConversation(current object) {
	e := q.external
	switch q.op {
	case "listMessages", "listAttachments", "downloadAttachment":
		q.etag = ""
		q.externalChildren()
	case "markRead":
		fields(q.input, "through", "")
		if q.replay(e.tid) {
			return
		}
		q.precondition()
		at, err := time.Parse(time.RFC3339Nano, q.input["through"].(string))
		require(err == nil && at.Equal(activity(current)), 422)
		q.exec("UPDATE operation_receipts SET external_ref=$1 WHERE id=$2", at.UTC().Format(time.RFC3339Nano), q.receipt)
		q.record(e.tid)
		q.finish(false)
	case "postMessage":
		fields(q.input, "body visibility", "attachmentIds")
		ids, _ := q.input["attachmentIds"].([]string)
		require(q.input["visibility"] == "public" && len(ids) == 0, 422)
		q.status = 202
		if q.replay(e.tid) {
			var state, ref string
			check(q.row("SELECT state,coalesce(external_ref,'') FROM operation_receipts WHERE id=$1", q.output["operationId"]).Scan(&state, &ref))
			if state == "failed" {
				require(ref != "stale", 412)
				require(false, 403)
			}
			return
		}
		q.precondition()
		require(e.row["saved"] == e.issue.Revision, 412)
		require(e.commentAllowed(q), 403)
		// Commit the intent before contacting the remote writer. A crash at any
		// later point leaves a receipt for observation only. Replay never sends.
		q.record(q.receipt)
		q.exec("UPDATE operation_receipts SET state='reconciling',result=$1 WHERE id=$2", q.output, q.receipt)
		q.afterCommit = func() { q.deliverExternal(e.tid) }
	default:
		require(false, 403)
	}
}

func (q *request) deliverExternal(tid string) {
	// Rebuild the principal and tenant in the new transaction. In particular
	// the first transaction's MCP authorization is no longer locked.
	next := *q
	next.external, next.rpcID = nil, nil
	next.authorize("messages:write")
	require(next.actor == q.actor && next.external != nil, 403)
	if q.rpcID != nil {
		require(slices.Contains(next.scopes, "mcp"), 403)
	}
	next.externalDetail(tid)
	e := next.external
	var remote string
	err := tracker.ErrConflict
	if next.etag == q.match && e.commentAllowed(&next) {
		err = next.withExternalConfig(e.binding, func(cfg tracker.Config) error {
			if cfg.ActorID != e.actor {
				return tracker.ErrDenied
			}
			var postErr error
			remote, postErr = tracker.Post(q.ctx, cfg, e.issue.ID, e.issue.Revision, q.receipt, q.input["body"].(string))
			return postErr
		})
	}
	state, ref, status := deliveryOutcome(remote, err)
	if state == "reconciling" {
		return
	}
	q.exec("UPDATE operation_receipts SET state=$1,external_ref=$2,checked_at=clock_timestamp() WHERE id=$3 AND state='reconciling'", state, ref, q.receipt)
	if status != 202 {
		q.status = status
		q.output = object{"requestId": q.trace, "code": errorCodes[status], "message": http.StatusText(status)}
	}
}

func deliveryOutcome(remote string, err error) (string, string, int) {
	switch {
	case errors.Is(err, tracker.ErrDenied):
		return "failed", "denied", 403
	case errors.Is(err, tracker.ErrConflict):
		return "failed", "stale", 412
	case err != nil || strings.TrimSpace(remote) == "":
		return "reconciling", "", 202
	default:
		return "recorded", remote, 202
	}
}

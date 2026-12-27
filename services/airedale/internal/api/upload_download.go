package api

import (
	"airedale/internal/tracker"
	"errors"
)

// conversation has authorized tickets:read and read the parent ticket
// in this transaction. Use the same visibility predicate for both routes.
func (q *request) attachments(tid string) {
	const visible = ` FROM attachments a JOIN objects o ON o.id=a.object_id
 JOIN reports r ON r.id=a.report_id
 WHERE a.report_id=$1 AND r.deleted_at IS NULL
 AND o.deleted_at IS NULL AND o.state='available' AND o.expires_at IS NULL
 AND ($2 OR a.visibility='public')
 AND (a.message_id IS NULL OR EXISTS(SELECT FROM messages m WHERE m.id=a.message_id
 AND m.report_id=a.report_id AND m.deleted_at IS NULL AND ($2 OR m.visibility='public')))
 AND (a.draft_id IS NULL OR ($2 AND EXISTS(SELECT FROM message_drafts d
 WHERE d.id=a.draft_id AND d.report_id=a.report_id AND d.state='draft'))) `
	team := q.team() && q.rpcID == nil && q.kind != "inspection"
	if q.op == "listAttachments" {
		q.page(collect[object](q, `SELECT jsonb_strip_nulls(jsonb_build_object('attachmentId',a.id,'revision',a.revision::text,
 'name',o.filename,'mediaType',o.mime,'size',o.bytes,'authorRef',a.author_ref,'visibility',a.visibility,
 'commentId',a.message_id,'draftId',a.draft_id,'caption',nullif(a.caption,'')))`+visible+" AND a.id::text>$3 ORDER BY a.id LIMIT $4", tid, team, q.cursor(), q.limit+1), "attachmentId")
		return
	}
	var f file
	aid := q.r.PathValue("attachmentId")
	check(q.row("SELECT o.bucket,o.object_key,o.bytes,o.digest,o.mime"+visible+" AND a.id=$3", tid, team, aid).Scan(&f.bucket, &f.key, &f.size, &f.digest, &f.mime))
	q.binary = f.get(q)
	q.tag(aid, f.digest)
}

func (q *request) downloadExternal(a tracker.Attachment) {
	e := q.external
	err := q.withExternalConfig(e.binding, func(cfg tracker.Config) error {
		if cfg.ActorID != e.actor {
			return tracker.ErrDenied
		}
		cfg.ExpectedRevision = e.issue.Revision
		data, err := tracker.Download(q.ctx, cfg, e.issue.ID, a.ID)
		if err != nil {
			return err
		}
		if int64(len(data)) != a.Size {
			return tracker.ErrConflict
		}
		q.binary = data
		return nil
	})
	require(!errors.Is(err, tracker.ErrConflict), 412)
	require(err == nil, 404)
	q.tag(e.tid, a.ID, q.binary)
}

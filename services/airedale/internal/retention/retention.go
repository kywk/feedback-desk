// Package retention selects unclaimed uploads in an authorized tenant transaction.
package retention

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type Policy struct {
	Days     int
	Enabled  bool
	Holds    []string
	Revision string
}

// The caller locks the organization and workspace before entering. Include
// overridden defaults and released holds to detect change-and-revert cycles.
func Read(ctx context.Context, tx pgx.Tx) (Policy, error) {
	var p Policy
	err := tx.QueryRow(ctx, `WITH defaults AS (SELECT * FROM retention_defaults WHERE category='upload'),
 rules AS (SELECT * FROM retention_rules WHERE category='upload'),
 versions AS (SELECT id,row_version FROM defaults UNION ALL SELECT id,row_version FROM rules
 UNION ALL SELECT id,row_version FROM report_holds)
 SELECT coalesce((SELECT days FROM rules),(SELECT days FROM defaults),1),
 coalesce((SELECT enabled FROM rules),(SELECT enabled FROM defaults),false),
 ARRAY(SELECT DISTINCT report_id::text FROM report_holds WHERE released_at IS NULL ORDER BY 1),
 coalesce((SELECT string_agg(id::text||':'||row_version,',' ORDER BY id) FROM versions),'')`).Scan(&p.Days, &p.Enabled, &p.Holds, &p.Revision)
	return p, err
}

type Candidate struct {
	ID, ObjectID, Bucket, Key    string
	UploadVersion, ObjectVersion int64
}

// Held reports, like all other reports, can never lose an attachment.
// An unclaimed upload has no report association in V1.
func Candidates(ctx context.Context, tx pgx.Tx, days int, before time.Time) ([]Candidate, error) {
	rows, err := tx.Query(ctx, `SELECT u.id::text,o.id::text,o.bucket,o.object_key,u.row_version,o.row_version
 FROM uploads u JOIN objects o ON o.id=u.object_id
 WHERE u.claimed_at IS NULL AND u.expires_at<=statement_timestamp() AND u.expires_at<$1
 AND u.created_at<=statement_timestamp()-make_interval(days=>$2)
 AND o.deleted_at IS NULL AND o.state IN ('available','failed') AND o.version IS NULL
 AND NOT EXISTS(SELECT FROM attachments a WHERE a.object_id=o.id)
 ORDER BY u.id LIMIT 100 FOR UPDATE OF u,o`, before, days)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Candidate])
}

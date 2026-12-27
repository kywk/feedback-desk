package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"airedale/internal/retention"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registerRetention(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/retention", "readRetention", manageRetention)
	add("PUT /api/v1/workspaces/{workspaceId}/retention/policy", "setRetention", manageRetention)
	add("PUT /api/v1/workspaces/{workspaceId}/retention/organization-policy", "setOrganizationRetention", manageRetention)
	add("PUT /api/v1/workspaces/{workspaceId}/retention/hold", "holdResource", manageRetention)
	add("POST /api/v1/workspaces/{workspaceId}/retention/preview", "previewCleanup", manageRetention)
	add("POST /api/v1/workspaces/{workspaceId}/retention/execute", "executeCleanup", manageRetention)
}

func retentionAccess(op string, orgAdmin, workspaceAdmin bool) bool {
	switch op {
	case "readRetention":
		return orgAdmin || workspaceAdmin
	case "setOrganizationRetention":
		return orgAdmin
	case "setRetention", "holdResource", "previewCleanup", "executeCleanup", "scheduleCleanup":
		return workspaceAdmin
	}
	return false
}

func manageRetention(q *request) {
	q.authenticate()
	role := q.enter()
	require(retentionAccess(q.op, role == "organization_admin", q.admin()), 403)
	q.actor = q.member
	p, err := retention.Read(q.ctx, q.tx)
	check(err)
	q.tag(q.org, q.ws, p)
	if q.op == "readRetention" {
		q.output = object{"days": p.Days, "holds": p.Holds}
		return
	}
	scheduled := q.op == "scheduleCleanup"
	if scheduled && !p.Enabled {
		return
	}
	target := q.ws
	var before time.Time
	switch q.op {
	case "setRetention", "setOrganizationRetention":
		fields(q.input, "days", "")
		days := q.input["days"].(int64)
		require(days >= 1 && days <= 3650, 400)
		if q.op == "setOrganizationRetention" {
			target = q.org
		}
	case "holdResource":
		fields(q.input, "resourceId held", "")
		target = strings.ToLower(q.input["resourceId"].(string))
		require(uuid7.MatchString(target), 400)
		var exists bool
		check(q.row("SELECT true FROM reports WHERE id=$1 AND deleted_at IS NULL FOR SHARE", target).Scan(&exists))
	case "previewCleanup":
		fields(q.input, "before", "")
		before, err = time.Parse(time.RFC3339Nano, q.input["before"].(string))
		require(err == nil, 400)
	case "executeCleanup":
		fields(q.input, "previewId", "")
		require(uuid7.MatchString(q.input["previewId"].(string)), 400)
	case "scheduleCleanup":
		before = time.Now().UTC()
		q.match = q.etag
	}
	q.status = 202
	if q.replay(target) {
		return
	}
	q.precondition()
	q.output = object{"operationId": q.receipt, "receiptId": q.receipt, "resourceId": target}
	switch q.op {
	case "setRetention":
		q.exec(`INSERT INTO retention_rules(id,organization_id,workspace_id,category,days,enabled)
 VALUES($1,$2,$3,'upload',$4,true) ON CONFLICT(organization_id,workspace_id,category)
 DO UPDATE SET days=excluded.days,enabled=true`, id(), q.org, q.ws, q.input["days"])
	case "setOrganizationRetention":
		q.exec(`INSERT INTO retention_defaults(id,organization_id,category,days,enabled)
 VALUES($1,$2,'upload',$3,true) ON CONFLICT(organization_id,category)
 DO UPDATE SET days=excluded.days,enabled=true`, id(), q.org, q.input["days"])
	case "holdResource":
		if q.input["held"].(bool) {
			q.exec(`INSERT INTO report_holds(id,organization_id,workspace_id,report_id,reason)
 SELECT $1,$2,$3,$4,'retention' WHERE NOT EXISTS(SELECT FROM report_holds WHERE report_id=$4 AND released_at IS NULL AND reason='retention')`, id(), q.org, q.ws, target)
		} else {
			q.exec("UPDATE report_holds SET released_at=clock_timestamp() WHERE report_id=$1 AND released_at IS NULL AND reason='retention'", target)
		}
	case "previewCleanup":
		list, err := retention.Candidates(q.ctx, q.tx, p.Days, before)
		check(err)
		q.output = object{"previewId": q.receipt, "count": len(list)}
		proof := before.UTC().Format(time.RFC3339Nano) + "|" + hash(list)
		q.exec(`UPDATE operation_receipts SET state='accepted',external_ref=$2,result=$3,checked_at=clock_timestamp() WHERE id=$1`, q.receipt, proof, q.output)
		return
	case "executeCleanup", "scheduleCleanup":
		var expected string
		if !scheduled {
			before, expected = q.consumePreview()
		}
		list, err := retention.Candidates(q.ctx, q.tx, p.Days, before)
		check(err)
		require(scheduled || hash(list) == expected, 409)
		if !q.removeUploads(list) {
			return
		}
	}
	q.finish(false)
}

func (q *request) consumePreview() (time.Time, string) {
	var proof string
	err := q.row(`UPDATE operation_receipts SET state='recorded'
 WHERE id=$1 AND actor_ref=$2 AND action='previewCleanup' AND target_ref=$3 AND state='accepted'
 AND expected_revision=$4 AND checked_at+interval '5 minutes'>clock_timestamp() RETURNING external_ref`,
		q.input["previewId"], q.actor, q.ws, q.match).Scan(&proof)
	require(!errors.Is(err, pgx.ErrNoRows), 409)
	check(err)
	raw, expected, ok := strings.Cut(proof, "|")
	before, err := time.Parse(time.RFC3339Nano, raw)
	require(ok && err == nil, 409)
	return before, expected
}

func (q *request) removeUploads(list []retention.Candidate) bool {
	ctx, cancel := context.WithTimeout(q.ctx, 23*time.Second)
	defer cancel()
	for _, c := range list {
		removed := c.Remove(ctx, q.ws)
		outcome := "failed"
		if removed {
			var updated bool
			check(q.row("UPDATE objects SET state='deleted',deleted_at=clock_timestamp() WHERE id=$1 AND row_version=$2 RETURNING true", c.ObjectID, c.ObjectVersion).Scan(&updated))
			outcome = "recorded"
		}
		q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 VALUES($1,$2,$3,$4,'retention.upload',$5,$6,$7)`, id(), q.org, q.ws, q.actor, c.ID, q.trace, outcome)
		if !removed {
			// Commit confirmed removals and consume the preview even on partial failure.
			q.exec("UPDATE operation_receipts SET state='failed' WHERE id=$1", q.receipt)
			q.postCommitError = problem(503)
			return false
		}
	}
	return true
}

// RunRetention uses the same live session and tenant locks as manual cleanup.
func RunRetention(ctx context.Context, pool *pgxpool.Pool, ws, session string) error {
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+session)
	q := &request{ctx: ctx, r: r, op: "scheduleCleanup", ws: ws, trace: id(), receipt: id(), key: id()}
	return transaction(q, pool, func() { manageRetention(q) })
}

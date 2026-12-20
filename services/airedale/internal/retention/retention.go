package retention

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

type candidate struct {
	ID, ObjectID, Bucket, Key           string
	Bytes, UploadVersion, ObjectVersion int64
}

func (c candidate) item() object {
	// An upload acquires a report only via an attachment, which excludes it.
	return object{"category": "upload", "id": c.ID, "caseId": nil, "bytes": c.Bytes}
}

func (j *job) audit(action, target, outcome string) {
	j.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id(), j.org, j.ws, j.actor, "retention."+action, target, j.trace, outcome)
}

func (j *job) enabled() bool {
	var enabled bool
	check(j.row(`SELECT coalesce((SELECT enabled FROM retention_rules WHERE category='upload' FOR SHARE),
 (SELECT enabled FROM retention_defaults WHERE category='upload' FOR SHARE),false)`).Scan(&enabled))
	return enabled
}

func (j *job) summary() object {
	var n, b, an, ab, days int64
	check(j.row(`SELECT count(*),coalesce(sum(o.bytes),0)::bigint FROM uploads u JOIN objects o ON o.id=u.object_id
 WHERE u.claimed_at IS NULL AND o.deleted_at IS NULL AND o.state<>'deleted'`).Scan(&n, &b))
	check(j.row(`SELECT count(*),coalesce(sum(octet_length(row_to_json(a)::text)),0)::bigint,
 coalesce((SELECT days FROM retention_rules WHERE category='audit'),(SELECT days FROM retention_defaults WHERE category='audit'),365)
 FROM audit_logs a WHERE workspace_id=$1`, j.ws).Scan(&an, &ab, &days))
	var holds []string
	var audit []object
	check(j.row("SELECT ARRAY(SELECT DISTINCT report_id::text FROM report_holds WHERE released_at IS NULL ORDER BY 1)").Scan(&holds))
	check(j.row(`SELECT coalesce(jsonb_agg(jsonb_build_object('action',action,'actorId',actor_ref,'target',target_ref,'at',created_at)
 ORDER BY created_at DESC,id DESC),'[]') FROM audit_logs WHERE workspace_id=$1 AND action LIKE 'retention.%'`, j.ws).Scan(&audit))
	return object{"categories": []object{
		{"category": "upload", "days": nil, "enabled": j.enabled(), "count": n, "bytes": b, "cleanable": true},
		{"category": "audit", "days": days, "enabled": false, "count": an, "bytes": ab, "cleanable": false},
	}, "holds": holds, "audit": audit}
}

func (j *job) snapshot() ([]candidate, string) {
	// Include released holds too, so a hold/release pair invalidates a preview.
	var versions string
	check(j.row(`WITH defaults AS (SELECT id,row_version FROM retention_defaults WHERE category='upload' FOR SHARE),
 rules AS (SELECT id,row_version FROM retention_rules WHERE category='upload' FOR SHARE),
 holds AS (SELECT id,row_version FROM report_holds FOR SHARE)
 SELECT coalesce(string_agg(id::text||':'||row_version,',' ORDER BY id),'') FROM (
 SELECT * FROM defaults UNION ALL SELECT * FROM rules UNION ALL SELECT * FROM holds) v`).Scan(&versions))
	rows, err := j.tx.Query(j.ctx, `SELECT u.id::text,o.id::text,o.bucket,o.object_key,o.bytes,u.row_version,o.row_version
 FROM uploads u JOIN objects o ON o.id=u.object_id
 WHERE u.claimed_at IS NULL AND u.expires_at<=statement_timestamp()
 AND o.deleted_at IS NULL AND o.state IN ('available','failed') AND o.version IS NULL
 AND NOT EXISTS(SELECT FROM attachments a WHERE a.object_id=o.id)
 ORDER BY u.id LIMIT 100 FOR UPDATE OF u,o`)
	check(err)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[candidate])
	check(err)
	b, err := json.Marshal([]any{j.actor, j.ws, versions, list})
	check(err)
	return list, digest(string(b))
}

func (j *job) apply() (object, int) {
	if j.op == "" {
		return j.summary(), 200
	}
	if j.op == "schedule" && !j.enabled() {
		return nil, 200
	}
	key := "retention." + digest(j.key)
	target := j.ws
	if j.op == "hold" {
		caseID, _ := j.input["caseId"].(string)
		require(uuid.MatchString(caseID), 400)
		target = caseID
	}
	payload, err := json.Marshal(j.input)
	check(err)
	require(j.exec(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'recorded') ON CONFLICT DO NOTHING`, j.trace, j.org, j.ws, j.actor, key, "retention."+j.op, target, digest(j.op+string(payload))) == 1, 409)
	out := object{"ok": true}
	switch j.op {
	case "policy":
		enabled, ok := j.input["enabled"].(bool)
		days, present := j.input["days"]
		require(len(j.input) == 3 && ok && present && days == nil && j.input["category"] == "upload", 400)
		j.exec(`INSERT INTO retention_rules(id,organization_id,workspace_id,category,days,enabled)
 VALUES($1,$2,$3,'upload',NULL,$4) ON CONFLICT(organization_id,workspace_id,category)
 DO UPDATE SET enabled=excluded.enabled,days=NULL`, id(), j.org, j.ws, enabled)
	case "hold":
		held, ok := j.input["held"].(bool)
		require(ok && len(j.input) == 2, 400)
		require(j.exec("SELECT id FROM reports WHERE id=$1 FOR SHARE", target) == 1, 404)
		if held {
			j.exec(`INSERT INTO report_holds(id,organization_id,workspace_id,report_id,reason)
 SELECT $1,$2,$3,$4,'retention' WHERE NOT EXISTS(SELECT FROM report_holds WHERE report_id=$4 AND released_at IS NULL)`, id(), j.org, j.ws, target)
		} else {
			j.exec("UPDATE report_holds SET released_at=clock_timestamp() WHERE report_id=$1 AND released_at IS NULL", target)
		}
	case "preview":
		require(len(j.input) == 0, 400)
		list, hash := j.snapshot()
		var raw [32]byte
		rand.Read(raw[:])
		token := hex.EncodeToString(raw[:])
		var expires time.Time
		check(j.row(`UPDATE operation_receipts SET external_ref=$2,expected_revision=$3,state='accepted',checked_at=clock_timestamp()
 WHERE id=$1 RETURNING checked_at+interval '5 minutes'`, j.trace, digest(token), hash).Scan(&expires))
		items := []object{}
		for _, c := range list {
			items = append(items, c.item())
		}
		out = object{"previewId": token, "expiresAt": expires.UTC(), "items": items}
	case "execute", "schedule":
		list, hash := j.snapshot()
		if j.op == "execute" {
			token, ok := j.input["previewId"].(string)
			require(ok && token != "" && len(j.input) == 1, 400)
			var valid bool
			err := j.row(`UPDATE operation_receipts SET state='recorded' WHERE actor_ref=$1 AND action='retention.preview'
 AND external_ref=$2 AND state='accepted' RETURNING expected_revision=$3 AND checked_at+interval '5 minutes'>clock_timestamp()`, j.actor, digest(token), hash).Scan(&valid)
			if err == pgx.ErrNoRows || err == nil && !valid {
				j.audit(j.op, target, "conflict")
				return nil, 409
			}
			check(err)
		}
		items := []object{}
		for _, c := range list {
			// Reserve time to commit confirmed items and the failure audit.
			end, _ := j.ctx.Deadline()
			storageCtx, cancel := context.WithDeadline(j.ctx, end.Add(-2*time.Second))
			removed := remove(storageCtx, j.ws, c)
			cancel()
			if !removed {
				j.audit("upload.failed", c.ID, "failed")
				j.audit(j.op, target, "failed")
				j.exec("UPDATE operation_receipts SET state='failed' WHERE id=$1", j.trace)
				return nil, 503
			}
			require(j.exec("UPDATE objects SET state='deleted',deleted_at=clock_timestamp() WHERE id=$1 AND row_version=$2", c.ObjectID, c.ObjectVersion) == 1, 409)
			j.audit("upload.deleted", c.ID, "recorded")
			items = append(items, c.item())
		}
		out = object{"items": items}
	}
	j.audit(j.op, target, "recorded")
	return out, 200
}

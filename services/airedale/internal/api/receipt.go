package api

import (
	"errors"

	"github.com/jackc/pgx/v5"
)

// Call only after live authorization and locking the workspace. Replay
// precedes If-Match so a committed write can be retried with its old ETag.
func (q *request) replay(target string) bool {
	key := hash(q.op, target, q.key)
	fingerprint := hash(q.input, q.match)
	var saved string
	var result object
	err := q.row(`SELECT request_digest,result FROM operation_receipts WHERE actor_ref=$1 AND operation_key=$2`, q.actor, key).Scan(&saved, &result)
	if err == nil {
		require(saved == fingerprint && result != nil, 409)
		q.output = result
		return true
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	q.exec(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_key,action,target_ref,request_digest,expected_revision,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,nullif($9,''),'recorded')`, q.receipt, q.org, q.ws, q.actor, key, q.op, target, fingerprint, q.match)
	q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,'recorded')`, id(), q.org, q.ws, q.actor, q.op, target, q.trace)
	return false
}

func (q *request) record(resource string) {
	q.output = object{"operationId": q.receipt, "resourceId": resource, "state": "recorded"}
}

func (q *request) finish(secret bool) {
	if !secret {
		q.exec("UPDATE operation_receipts SET result=$1 WHERE id=$2", q.output, q.receipt)
	}
}

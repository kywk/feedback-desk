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
		q.etag = ""
		q.output = result
		return true
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		check(err)
	}
	q.exec(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,expected_revision,state)
 VALUES($1,$2,$3,$4,$1,$5,$6,$7,$8,nullif($9,''),'pending')`, q.receipt, q.org, q.ws, q.actor, key, q.op, target, fingerprint, q.match)
	q.exec(`INSERT INTO audit_logs(id,organization_id,workspace_id,actor_ref,action,target_ref,trace_id,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,'recorded')`, id(), q.org, q.ws, q.actor, q.op, target, q.trace)
	return false
}

func (q *request) record(resource string) {
	q.output = object{"operationId": q.receipt, "resourceId": resource, "state": "recorded"}
}

func (q *request) finish(secret bool) {
	var result any
	if !secret {
		result = q.output
	}
	q.exec("UPDATE operation_receipts SET state='recorded',result=$1 WHERE id=$2", result, q.receipt)
	q.exec(`INSERT INTO outbox_events(id,organization_id,workspace_id,receipt_id,event_key,topic,payload,available_at,attempts,lease_token)
 VALUES($1,$2,$3,$4,$5,$6,$7,now(),0,0)`, id(), q.org, q.ws, q.receipt, q.receipt, q.op, object{"operationId": q.receipt})
	q.etag = ""
}

// Do not persist a fast digest of a local user's password.
func (q *request) fingerprint() string {
	if q.op == "createLocalUser" {
		return hash(q.input["login"], q.input["displayName"])
	}
	return hash(q.input, q.match)
}
func (q *request) onceGlobal(target string) bool {
	key := hash(q.user, q.op, target, q.key)
	q.exec("SELECT pg_advisory_xact_lock(hashtextextended($1,0))", key)
	var proof string
	var result object
	err := q.row("SELECT request_digest,result FROM identity_receipts WHERE actor_ref=$1 AND action=$2 AND target_ref=$3 AND operation_key=$4", q.user, q.op, target, key).Scan(&proof, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	check(err)
	require(proof == q.fingerprint(), 409)
	if q.op == "createLocalUser" {
		require(q.matchesPassword(result["userId"].(string)), 409)
	}
	q.output = result
	q.etag = ""
	return true
}
func (q *request) saveGlobal(target, resource string) {
	q.exec("INSERT INTO identity_receipts(id,actor_ref,action,target_ref,operation_key,request_digest,result) VALUES($1,$2,$3,$4,$5,$6,$7)", q.receipt, q.user, q.op, target, hash(q.user, q.op, target, q.key), q.fingerprint(), q.output)
	q.systemAudit(q.user, resource)
	q.etag = ""
}

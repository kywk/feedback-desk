package api

import (
	"strconv"
	"strings"
)

// identity.Authenticate has locked the live credential and its human owner.
// Keep the login timestamp and device identity independent of workspace rotation.
func (q *request) authenticateDevice() string {
	var device, client string
	var recent bool
	check(q.row(`SELECT root.id,c.client_type,CASE WHEN root.client_type='desktop' THEN root.desktop_authenticated_at
 ELSE root.created_at END > clock_timestamp()-interval '15 minutes'
 FROM credentials c JOIN credentials root ON root.id=coalesce(c.device_session_id,c.id)
 WHERE c.id=$1 AND c.user_id=$2 AND c.kind='session' AND root.kind='session'
 AND root.device_session_id IS NULL AND root.user_id=c.user_id AND root.client_type=c.client_type
 AND root.expires_at=c.expires_at`, q.session, q.user).Scan(&device, &client, &recent))
	require(client != "desktop" || q.v2, 401)
	if q.op == "revokeDevice" {
		require(recent, 403)
	}
	// Keep frequent reads off the credential version and avoid locking a hot
	// activity row on every request. Last use is sampled once per minute.
	q.exec(`INSERT INTO device_activity(user_id,device_id,client_type,last_used_at)
 SELECT $1,$2,$3,clock_timestamp() WHERE NOT EXISTS
 (SELECT FROM device_activity WHERE device_id=$2 AND last_used_at>clock_timestamp()-interval '1 minute')
 ON CONFLICT(device_id) DO UPDATE SET last_used_at=greatest(device_activity.last_used_at,excluded.last_used_at)`, q.user, device, client)
	return device
}

func deviceTag(user, device, credential string) string {
	return strconv.Quote(hash("revokeDevice", user, device, credential))
}

func listDevices(q *request) {
	q.authenticate()
	for k := range q.query {
		require(k == "limit" || k == "cursor", 400)
	}
	after := ""
	if cursor := q.pageKey(q.user, nil); cursor != nil {
		after, _ = cursor["id"].(string)
		require(uuid7.MatchString(after), 400)
	}
	items := collect[object](q, `SELECT jsonb_build_object(
 'deviceSessionId',root.id,'credential',c.id,'clientType',c.client_type,
 'createdAt',root.created_at,'lastUsedAt',greatest(c.created_at,c.last_used_at,a.last_used_at),
 'expiresAt',c.expires_at,'current',c.id=$2)
 FROM credentials c JOIN credentials root ON root.id=coalesce(c.device_session_id,c.id)
 LEFT JOIN device_activity a ON a.device_id=root.id
 WHERE c.user_id=$1 AND c.kind='session' AND c.revoked_at IS NULL AND c.expires_at>clock_timestamp()
 AND (nullif($3,'') IS NULL OR root.id>nullif($3,'')::uuid)
 ORDER BY root.id LIMIT $4`, q.user, q.session, after, q.limit+1)
	q.output = object{}
	if len(items) > q.limit {
		items = items[:q.limit]
		q.pageKey(q.user, object{"id": items[q.limit-1]["deviceSessionId"]})
	}
	for _, item := range items {
		item["etag"] = deviceTag(q.user, item["deviceSessionId"].(string), item["credential"].(string))
		delete(item, "credential")
		switch item["clientType"] {
		case "desktop":
			item["displayName"] = desktopName
		case "web":
			item["displayName"] = "Airedale Web"
		case "cli":
			item["displayName"] = "Airedale CLI"
		}
	}
	q.output["items"] = items
}

func revokeDevice(q *request) {
	target := strings.ToLower(q.r.PathValue("deviceSessionId"))
	require(uuid7.MatchString(target) && len(q.query) == 0, 400)
	// Serialize reciprocal revocations before locking either credential.
	q.bearer()
	q.exec("SELECT set_config('app.credential_digest',$1,true),set_config('app.user_id','',true)", q.secret)
	q.exec(`SELECT pg_advisory_xact_lock(hashtextextended(user_id::text,1))
 FROM credentials WHERE kind='session' AND digest=$1`, q.secret)
	q.authenticate()
	if q.onceGlobal(target) {
		return
	}
	var credential, client string
	check(q.row(`SELECT id,client_type FROM credentials WHERE user_id=$1 AND kind='session'
 AND coalesce(device_session_id,id)=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp() FOR UPDATE`, q.user, target).Scan(&credential, &client))
	q.etag = deviceTag(q.user, target, credential)
	q.precondition()
	q.exec("UPDATE credentials SET revoked_at=clock_timestamp() WHERE id=$1", credential)
	event, operation := id(), id()
	q.output = object{"operationId": operation, "receiptId": q.receipt, "eventId": event, "state": "recorded"}
	q.saveGlobal(target, target)
	q.exec(`INSERT INTO device_revocations(event_id,operation_id,receipt_id,user_id,device_id,client_type)
 VALUES($1,$2,$3,$4,$5,$6)`, event, operation, q.receipt, q.user, target, client)
}

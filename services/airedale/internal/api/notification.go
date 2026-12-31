package api

import (
	"strings"

	notify "airedale/internal/notification"
)

func registerNotifications(add routes) {
	add("GET /api/v1/workspaces/{workspaceId}/notification-preferences", "readNotificationPreferences", preferences)
	add("PUT /api/v1/workspaces/{workspaceId}/notification-preferences", "setNotificationPreferences", preferences)
	add("GET /api/v1/workspaces/{workspaceId}/inbox", "listInbox", listInbox)
	add("POST /api/v1/workspaces/{workspaceId}/subscriptions", "createSubscription", notification)
	add("GET /api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}", "readSubscription", notification)
	add("DELETE /api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}", "revokeSubscription", notification)
	add("GET /api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}/notifications", "listNotifications", notification)
	add("POST /api/v1/workspaces/{workspaceId}/subscriptions/{subscriptionId}/notifications/{eventId}/replay", "replayNotification", notification)
}

func notification(q *request) {
	q.authorize("tickets:read")
	if q.r.Method != "GET" {
		q.status = 202
	}
	if q.op == "createSubscription" {
		fields(q.input, "endpointRef", "")
		ref := strings.ToLower(q.input["endpointRef"].(string))
		require(uuid7.MatchString(ref), 400)
		var raw string
		check(q.row("SELECT url FROM notification_endpoints WHERE id=$1 AND member_id=$2 AND approved AND verified FOR SHARE", ref, q.member).Scan(&raw))
		require(validWebhookURL(raw), 403)
		if q.replay(q.ws) {
			return
		}
		var tokenID any
		if q.kind != "session" {
			var tid string
			check(q.row("SELECT id FROM api_tokens WHERE member_id=$1 AND digest=$2", q.member, digest(strings.TrimPrefix(q.r.Header.Get("Authorization"), "Bearer "))).Scan(&tid))
			tokenID = tid
		}
		sid := id()
		q.exec("INSERT INTO subscriptions(organization_id,workspace_id,id,member_id,token_id,endpoint_id) VALUES($1,$2,$3,$4,$5,$6)", q.org, q.ws, sid, q.member, tokenID, ref)
		q.output = object{"subscriptionId": sid, "endpointRef": ref, "enabled": true}
		q.finish(false)
		return
	}
	sid := q.r.PathValue("subscriptionId")
	q.output = q.one(`SELECT jsonb_build_object('subscriptionId',id,'endpointRef',endpoint_id,'enabled',enabled)
 FROM subscriptions WHERE id=$1 AND member_id=$2 FOR SHARE`, sid, q.member)
	switch q.op {
	case "readSubscription":
		return
	case "revokeSubscription":
		if q.replay(sid) {
			return
		}
		q.tag(q.output)
		q.precondition()
		require(q.output["enabled"] == true, 409)
		q.exec("UPDATE subscriptions SET enabled=false WHERE id=$1", sid)
		q.exec("UPDATE notifications SET state='quarantined' WHERE subscription_id=$1 AND state='pending'", sid)
		q.notificationAccepted(sid)
	case "listNotifications", "replayNotification":
		q.notificationAccess(sid)
		if q.op == "listNotifications" {
			var items []object
			var version string
			check(q.row(notificationSnapshot+`, page AS (
 SELECT * FROM visible WHERE id::text>$3 ORDER BY id LIMIT $4)
 SELECT version, (SELECT jsonb_agg(jsonb_build_object('eventId',id,'state',state,'attempts',attempts,'sourceEventIds',sources) ORDER BY id) FROM page)
 FROM validator`, sid, q.team(), q.cursor(), q.limit+1).Scan(&version, &items))
			q.tag(sid, version)
			q.page(items, "eventId")
			if q.output["nextCursor"] == nil {
				delete(q.output, "nextCursor")
			}
			return
		}
		fields(q.input, "reason", "")
		eid := q.r.PathValue("eventId")
		var state string
		check(q.row("SELECT n.state"+visibleNotifications+" AND n.id=$3 FOR UPDATE OF n", sid, q.team(), eid).Scan(&state))
		if q.replay(eid) {
			return
		}
		var version string
		check(q.row(notificationSnapshot+" SELECT version FROM validator", sid, q.team()).Scan(&version))
		q.tag(sid, version)
		q.precondition()
		require(state == "quarantined", 409)
		q.exec("UPDATE notifications SET state='pending',next_attempt_at=clock_timestamp() WHERE id=$1", eid)
		q.notificationAccepted(eid)
	}
}

func (q *request) notificationAccepted(resource string) {
	q.output = object{"operationId": q.receipt, "receiptId": q.receipt, "resourceId": resource}
	q.finish(false)
}

func (q *request) notificationReceipt(action, target string) {
	sid := target
	if action == "replayNotification" {
		check(q.row("SELECT subscription_id FROM notifications WHERE id=$1", target).Scan(&sid))
		q.notificationAccess(sid)
		var tid string
		check(q.row("SELECT n.ticket_id"+visibleNotifications+" AND n.id=$3", sid, q.team(), target).Scan(&tid))
		q.output["ticketId"] = tid
		return
	}
	var owned bool
	check(q.row("SELECT true FROM subscriptions WHERE id=$1 AND member_id=$2", sid, q.member).Scan(&owned))
}

func (q *request) notificationAccess(sid string) {
	var ok bool
	check(q.row(`SELECT true FROM subscriptions s JOIN notification_endpoints e ON e.id=s.endpoint_id AND e.member_id=s.member_id
 JOIN workspace_members w ON w.id=s.member_id
 JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE s.id=$1 AND s.member_id=$2 AND s.enabled AND e.approved AND e.verified AND `+notify.GrantSQL+
		" FOR SHARE OF s,e", sid, q.member).Scan(&ok))
}

const visibleNotifications = ` FROM notifications n JOIN subscriptions s ON s.id=n.subscription_id
 JOIN reports r ON r.id=n.ticket_id JOIN source_refs f ON f.report_id=r.id
 JOIN tickets t ON t.id=r.id AND t.source_ref_id=f.id JOIN source_bindings b ON b.id=f.binding_id
 WHERE s.id=$1 AND r.deleted_at IS NULL AND b.kind='native' AND b.enabled AND ($2 OR r.reporter_ref=s.member_id::text)`

// A replay must accept the list validator from any page, including a page
// with a cursor. Include the row version so a retry cycle cannot restore it.
const notificationSnapshot = `WITH visible AS (SELECT n.id,n.state,n.attempts,n.row_version,
 ARRAY(SELECT e.id FROM report_events e WHERE e.report_id=n.ticket_id AND e.revision=n.revision
 AND e.kind IN ('ticket.created','ticket.updated','ticket.reopened','ticket.closed','ticket.reminded','comment.created','comment.updated','comment.deleted')
 ORDER BY e.occurred_at,e.sequence,e.id) sources` + visibleNotifications + `),
 validator AS (SELECT encode(sha256(convert_to(coalesce(string_agg(id::text||':'||row_version::text,',' ORDER BY id),''),'UTF8')),'hex') AS version FROM visible)`

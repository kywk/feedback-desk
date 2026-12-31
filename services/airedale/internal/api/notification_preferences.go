package api

import (
	"slices"
	"strings"
	"time"
)

const topics = "work_item decision run delivery acceptance memory"
const importance = "normal important critical"

func defaultPolicy() object {
	return object{"channels": []string{"in_app"}, "topics": strings.Fields(topics), "minimumImportance": "normal", "mutedUntil": nil, "mergeSeconds": int64(0), "escalateAfterSeconds": nil}
}

func validatePolicy(m object) {
	require(len(m) == 6, 400)
	workflowFields(m, "channels topics minimumImportance mergeSeconds", "mutedUntil escalateAfterSeconds")
	channels := workflowStrings(m["channels"], false)
	choices(channels, "in_app email teams slack line webhook")
	require(slices.Contains(channels, "in_app"), 400)
	choices(workflowStrings(m["topics"], false), topics)
	workflowEnum(m, "minimumImportance", importance)
	workflowNonnegative(m["mergeSeconds"])
	if m["escalateAfterSeconds"] != nil {
		sdlcPositive(m, "escalateAfterSeconds")
	}
	if m["mutedUntil"] != nil {
		_, err := time.Parse(time.RFC3339, sdlcString(m, "mutedUntil"))
		require(err == nil, 400)
	}
}

func (q *request) notificationMember() {
	q.authenticate()
	q.enter()
	q.actor = q.member
}

func (q *request) preferences() object {
	var workspace, personal object
	var rev int64
	var grant string
	check(q.row(`SELECT (SELECT policy FROM notification_preferences WHERE member_id IS NULL ORDER BY created_at DESC,revision DESC LIMIT 1),
 (SELECT policy FROM notification_preferences WHERE member_id=w.id ORDER BY created_at DESC,revision DESC LIMIT 1),
 1+(SELECT count(*) FROM notification_preferences),
 concat_ws(':',w.row_version,o.row_version,(SELECT string_agg(id::text||row_version,',' ORDER BY id) FROM member_roles WHERE member_id=w.id))
 FROM workspace_members w JOIN organization_members o ON w.member_id=o.id WHERE w.id=$1`, q.member).Scan(&workspace, &personal, &rev, &grant))
	if workspace == nil {
		workspace = defaultPolicy()
	}
	effective := personal
	if effective == nil {
		effective = workspace
	}
	out := object{"workspace": workspace, "personal": personal, "effective": effective, "revision": rev, "canEditWorkspace": q.admin(), "externalEnabled": false}
	q.tag(q.org, q.ws, q.member, grant, out)
	return out
}

func preferences(q *request) {
	q.notificationMember()
	q.output = q.preferences()
	if q.op == "readNotificationPreferences" {
		return
	}
	require(len(q.input) == 2, 400)
	workflowFields(q.input, "scope", "policy")
	scope := workflowEnum(q.input, "scope", "workspace personal")
	target := q.member
	var member any = q.member
	if scope == "workspace" {
		require(q.admin(), 403)
		target = q.ws
		member = nil
	}
	policy := q.input["policy"]
	if policy != nil || scope == "workspace" {
		validatePolicy(workflowObject(policy))
	}
	if q.replay(target) {
		return
	}
	q.precondition()
	key, revision := id(), amount(q.output, "revision")+1
	q.exec(`INSERT INTO notification_preferences(organization_id,workspace_id,id,member_id,policy,revision) SELECT $1,$2,$3,$4,$5,coalesce(max(revision),1)+1 FROM notification_preferences
 WHERE member_id IS NOT DISTINCT FROM $4::uuid`, q.org, q.ws, key, member, policy)
	q.output = object{"versionId": key, "revision": revision}
	q.recordWorkflow("notifications.preferences_changed", object{"scope": scope, "versionId": key, "revision": revision}, "")
}

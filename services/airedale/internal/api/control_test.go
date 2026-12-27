package api

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Exercise the control routes with the same scoped identities as the
// conversation suite. Only the synthetic dispatch and verifier are fixtures.
func testControl(t *testing.T, pool *pgxpool.Pool, q *request, ownerID, ws, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) string {
	t.Helper()
	get := func(path string) object { t.Helper(); return call(200, "GET", path, team, "", "", nil) }
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "control", "description": "synthetic"})["ticketId"].(string)
	path := ws + "/tickets/" + tid
	task, attempt := id(), id()
	resource := ws + "/tasks/" + task
	fixture := func(fn func()) {
		t.Helper()
		if err := transaction(q, pool, func() { q.scope(ownerID); fn() }); err != nil {
			t.Fatal(err)
		}
	}
	fixture(func() {
		q.exec(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT t.organization_id,t.workspace_id,$1,t.id,t.round,t.input_revision,t.source_revision,t.control_version,b.row_version,'analysis','synthetic'
 FROM tickets t JOIN source_bindings b ON b.id=t.workspace_id WHERE t.id=$2`, task, tid)
		q.exec(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,binding_version,'synthetic',now()+interval '1 minute' FROM tasks WHERE id=$2`, attempt, task)
	})
	call(403, "GET", resource, reporter, "", "", nil)
	call(403, "GET", path+"/events", reporter, "", "", nil)
	if pending := get(path); pending["progress"] != "received" || pending["waitingFor"] != "worker" {
		t.Fatal("queued ticket")
	}
	if get(resource)["status"].(object)["state"] != "queued" {
		t.Fatal("claim without execution")
	}
	stale := *tag
	if len(get(ws + "/tasks")["items"].([]any)) == 0 {
		t.Fatal("missing task")
	}
	event := get(path + "/events")["items"].([]any)[0].(object)
	if event["control"] != "active" || event["inputRevision"] != "i1" {
		t.Fatal("event snapshot")
	}
	jobs := get(path + "/jobs?state=leased&eventId=" + event["eventId"].(string))["items"].([]any)
	if len(jobs) != 1 || jobs[0].(object)["leaseUntil"] == nil || jobs[0].(object)["leaseToken"] != nil {
		t.Fatal("lease projection")
	}
	fixture(func() {
		q.exec("UPDATE task_attempts SET phase='running',execution_ref='synthetic',started_at=now() WHERE id=$1", attempt)
	})
	ticket := get(path)
	visible := ticket["tasks"].([]any)[0].(object)
	if ticket["progress"] != "analysis" || visible["executionConfirmed"] != true || visible["executionRef"] != nil || visible["leaseId"] != nil {
		t.Fatal("execution projection")
	}
	reason := object{"reason": "synthetic"}
	cancel := resource + "/cancel"
	call(428, "POST", cancel, team, "", "", reason)
	call(412, "POST", cancel, team, "", stale, reason)
	get(resource)
	key, match := id(), *tag
	receipt := call(202, "POST", cancel, team, key, match, reason)
	op := receipt["operationId"].(string)
	if receipt["state"] != "stopping" || receipt["control"] != "paused" || receipt["controlVersion"] != float64(2) || call(202, "POST", cancel, team, key, match, reason)["operationId"] != op {
		t.Fatal("cancel fence or replay")
	}
	call(409, "POST", cancel, team, key, match, object{"reason": "changed"})
	cursor := get(path + "/receipts?limit=1")["nextCursor"].(string)
	if len(get(path + "/receipts?cursor=" + cursor)["items"].([]any)) != 1 {
		t.Fatal("receipt page")
	}
	call(400, "GET", path+"/events?cursor="+cursor, team, "", "", nil)
	receipts := get(path + "/receipts?operationId=" + op)["items"].([]any)
	if len(receipts) != 1 || receipts[0].(object)["state"] != "reconciling" {
		t.Fatal("receipt filter")
	}
	operation := ws + "/operations/" + op
	reconcile := func() object {
		t.Helper()
		get(operation)
		return call(202, "POST", operation+"/reconcile", team, "", *tag, reason)
	}
	if reconcile()["state"] != "reconciling" || get(resource)["status"].(object)["state"] != "stopping" {
		t.Fatal("missing evidence")
	}
	proof := func(action string) {
		fixture(func() {
			q.exec(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state,checked_at,external_ref,result)
 VALUES($1,$2,$3,'worker',$1,$4,$4,$5,'synthetic','recorded',now(),$4,'{"proofRef":"verified","stopRef":"stop","releaseRef":"release","status":"cancelled"}')`, id(), q.org, q.ws, action, attempt)
		})
	}
	proof("reconcile")
	proof("stop")
	if reconcile()["state"] != "reconciling" || get(resource)["status"].(object)["state"] != "stopping" {
		t.Fatal("release evidence missing")
	}
	if slices.Contains(get(path)["allowedActions"].([]any), any("return_ai")) {
		t.Fatal("return offered without release")
	}
	call(409, "POST", path+"/actions", team, "", *tag, object{"action": "return_ai"})
	proof("release")
	if reconcile()["state"] != "recorded" {
		t.Fatal("verified observation")
	}
	stopped := get(resource)["status"].(object)
	if stopped["state"] != "stopped" || stopped["stopReceiptId"] == nil || stopped["releaseReceiptId"] == nil {
		t.Fatal("verified release")
	}
	if get(path)["tasks"].([]any)[0].(object)["state"] != "stopped" {
		t.Fatal("ticket release projection")
	}
	// No route has been configured yet. A rejected return must not lift the fence.
	before := *tag
	call(409, "POST", path+"/actions", team, "", before, object{"action": "return_ai"})
	if get(path)["control"] != "paused" || *tag != before {
		t.Fatal("failed return changed ticket")
	}
	if get(path + "/events")["items"].([]any)[0].(object)["control"] != "active" {
		t.Fatal("historical control changed")
	}
	fixture(func() { q.exec("UPDATE source_bindings SET enabled=false WHERE id=$1", q.ws) })
	call(404, "GET", resource, team, "", "", nil)
	call(404, "POST", cancel, team, key, match, reason)
	call(404, "GET", operation, team, "", "", nil)
	fixture(func() { q.exec("UPDATE source_bindings SET enabled=true WHERE id=$1", q.ws) })
	return path
}

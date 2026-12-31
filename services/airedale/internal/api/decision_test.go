package api

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestDecisionClock(t *testing.T) {
	opened := time.Date(2026, 12, 25, 9, 30, 0, 0, time.UTC)
	got := workingDeadline(opened, 60, object{"holidays": []any{"2026-12-28"}})
	if !got.Equal(time.Date(2026, 12, 29, 1, 30, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
}

func pendingRef(v object) object {
	return asList(v["detail"].(object)["pendingDecisions"])[0].(object)["ref"].(object)
}

func (f *sdlcFixture) decisionAct(path string, want int, m object) object {
	f.t.Helper()
	v := f.call(200, f.dev, path, "", "", nil)
	m["ticket"], m["expected"] = v["ticket"], v["current"]
	if len(asList(v["detail"].(object)["pendingDecisions"])) > 0 && m["decision"] == nil {
		m["decision"] = pendingRef(v)
	}
	return f.call(want, f.dev, path+"/actions", "", f.tag, m)
}

func TestSDLCD04Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	tid := f.publishSplit("all", "", true)
	first := f.call(200, f.dev, f.path+"/tickets/"+tid, "", "", nil)["workItems"].([]any)[0].(object)
	root := f.path + "/work-items/"
	path := root + first["current"].(object)["workItemId"].(string)
	f.submit(path)
	split := f.move(path, "complete", "choose")
	members := stringList(asList(split["detail"].(object)["joins"])[0].(object)["memberIds"])
	db := root + members[2]
	help := object{"background": "DBA", "question": "欄位可空？", "suggestion": "必填", "options": []string{"必填", "可空"}, "evidenceIds": []string{}, "impact": "後端", "waitingItemIds": []string{members[1]}}
	v := f.decisionAct(db, 200, object{"action": "help", "help": help})["item"].(object)
	ref := pendingRef(v)
	notes := asList(f.call(200, f.dev, f.path+"/tickets/"+tid+"/handoffs", "", "", nil)["items"])
	if len(notes) != 1 || hash(notes[0].(object)["decision"]) != hash(ref) {
		t.Fatal(notes)
	}
	if got := f.call(200, f.dev, f.path+"/decisions/"+ref["decisionId"].(string), "", "", nil); got["nextNotificationAt"] == nil {
		t.Fatal("missing reminder")
	}
	f.call(403, f.viewer, f.path+"/decisions/"+ref["decisionId"].(string), "", "", nil)
	list := f.call(200, f.dev, f.path+"/decisions?decisionKind=assistance&sort=blocked", "", "", nil)
	rows := asList(list["items"])
	if len(rows) != 1 || hash(rows[0].(object)["decision"].(object)["blockedItemIds"]) != hash([]string{members[1]}) {
		t.Fatal(list)
	}
	if got := f.call(200, f.dev, root+members[1], "", "", nil); got["state"] != "waiting_dependency" || len(asList(got["allowedActions"])) != 0 {
		t.Fatal(got)
	}
	f.submit(root + members[0])
	f.decisionAct(db, 200, object{"action": "assign", "assignee": object{"type": "person", "id": f.user}})
	f.decisionAct(db, 412, object{"action": "choose", "option": "必填", "decision": ref})
	f.decisionAct(db, 409, object{"action": "choose", "option": "其他"})
	f.decisionAct(db, 200, object{"action": "choose", "option": "必填"})
	f.submit(db)
	f.move(db, "complete", "join")
	f.submit(root + members[1])
}

func (f *sdlcFixture) approvalCard(mode string) string {
	return f.approvalWith(mode, true, "viewer", "reporter")
}

func (f *sdlcFixture) approvalWith(mode string, prohibitSelf bool, logins ...string) string {
	var definition object
	if err := json.Unmarshal([]byte(manualWorkflow), &definition); err != nil {
		f.t.Fatal(err)
	}
	rule := object{"mode": mode, "prohibitSelfApproval": prohibitSelf, "independentReview": true, "requiredEvidence": []string{"tests"}}
	targets := []object{}
	for _, login := range logins {
		var uid string
		if err := f.owner.QueryRow(f.t.Context(), "SELECT id FROM users WHERE login=$1", login).Scan(&uid); err != nil {
			f.t.Fatal(err)
		}
		targets = append(targets, object{"type": "person", "id": uid})
	}
	if mode == "quorum" {
		rule["minimum"] = 2
	}
	if mode == "single" {
		targets = targets[:1]
	}
	rule["targets"] = targets
	policy := object{"kind": "approval", "owner": targets[0], "fallbackGroupId": id(), "calendarId": id(), "dueMinutes": 60, "reminderMinutes": []int{30}, "escalations": []object{{"afterMinutes": 60, "target": object{"type": "workspace_admin"}}}, "approval": rule}
	if mode == "single" {
		asList(definition["edges"])[0].(object)["event"] = "approve"
	}
	p := asList(definition["nodes"])[0].(object)["processor"].(object)
	p["approvalRequired"], p["decisionPolicy"] = true, policy
	tid := f.engineTicket(definition)
	first := asList(f.call(200, f.dev, f.path+"/tickets/"+tid, "", "", nil)["workItems"])[0].(object)
	return f.path + "/work-items/" + first["current"].(object)["workItemId"].(string)
}

func TestSDLCD05Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,w.organization_id,w.workspace_id,w.id,'reviewer'
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.login IN ('viewer','reporter') AND w.workspace_id=$1`, f.ws)
	card := f.approvalCard("quorum")
	v := f.decisionAct(card, 200, object{"action": "submit", "result": object{"summary": "缺證"}})["item"].(object)
	path := f.path + "/decisions/" + pendingRef(v)["decisionId"].(string)
	vote := func(want int, auth, choice string) object {
		t.Helper()
		detail := f.call(200, auth, path, "", "", nil)
		return f.call(want, auth, path+"/votes", "", f.tag, object{"expected": detail["binding"], "vote": choice, "reason": "查核"})
	}
	f.decisionAct(card, 400, object{"action": "approve", "reason": "舊入口"})
	vote(409, f.viewer, "approve")
	vote(200, f.viewer, "request_evidence")
	f.decisionAct(card, 200, object{"action": "supplement", "reason": "補件"})
	vote(412, f.viewer, "approve")
	v = f.submit(card)
	path = f.path + "/decisions/" + pendingRef(v)["decisionId"].(string)
	vote(403, f.dev, "approve")
	f.sql(`UPDATE decisions SET opened_at=now()-interval '2 hours',due_at=now()-interval '1 hour',schedule=jsonb_build_array(jsonb_build_object('level',1,'at',now()-interval '1 hour')) WHERE id=$1`, pendingRef(v)["decisionId"])
	overdue := f.call(200, f.viewer, path, "", "", nil)
	if overdue["summary"].(object)["overdue"] != true || overdue["escalationLevel"] != float64(1) || overdue["approval"].(object)["remaining"] != float64(2) {
		t.Fatal(overdue)
	}
	before := f.call(200, f.viewer, path, "", "", nil)
	tag := f.tag
	ballot := object{"expected": before["binding"], "vote": "approve", "reason": "通過"}
	f.call(428, f.viewer, path+"/votes", "missing", "", ballot)
	first := f.call(200, f.viewer, path+"/votes", "vote", tag, ballot)
	op := first["receipt"].(object)["operationId"].(string)
	f.call(200, f.viewer, f.path+"/operations/"+op, "", "", nil)
	if hash(first) != hash(f.call(200, f.viewer, path+"/votes", "vote", tag, ballot)) {
		t.Fatal("replay")
	}
	vote(409, f.viewer, "approve")
	if a := first["decision"].(object)["approval"].(object); a["remaining"] != float64(1) {
		t.Fatal(a)
	}
	v = f.call(200, f.dev, card, "", "", nil)
	f.call(409, f.dev, card+"/transitions", "", f.tag, completeItem(v))
	f.call(412, f.viewer, path+"/votes", "stale", tag, ballot)
	second := vote(200, f.reporter, "approve")
	if second["decision"].(object)["nextStep"] != "released" {
		t.Fatal(second)
	}
	f.sql("UPDATE users SET disabled_at=now() WHERE login='viewer'")
	revoked := f.call(200, f.dev, card, "", "", nil)
	if len(asList(revoked["nextSteps"])) != 0 {
		t.Fatal("revoked ballot released work")
	}
	f.sql("UPDATE users SET disabled_at=NULL WHERE login='viewer'")
	if restored := f.call(200, f.dev, card, "", "", nil); len(asList(restored["nextSteps"])) != 0 {
		t.Fatal("old vote revived")
	}
	path = f.path + "/decisions/" + pendingRef(f.submit(card))["decisionId"].(string)
	vote(200, f.viewer, "approve")
	vote(200, f.reporter, "approve")
	completed := f.move(card, "complete", "end")
	parent := f.path + "/tickets/" + completed["ticket"].(object)["ticketId"].(string)
	results := asList(completed["detail"].(object)["results"])
	version := results[len(results)-1].(object)["version"]
	f.call(200, f.dev, parent, "", "", nil)
	f.call(202, f.dev, parent+"/actions", "", f.tag, object{"action": "request_confirmation", "body": "核准成果", "delivery": object{"target": "internal", "verification": "passed", "confirmed": true, "results": []any{version}}})
	f.call(200, f.dev, parent, "", "", nil)
	f.call(202, f.dev, parent+"/acceptance", "", f.tag, object{"outcome": "resolved"})
	for _, mode := range []string{"single", "any", "all"} {
		card = f.approvalCard(mode)
		v = f.submit(card)
		path = f.path + "/decisions/" + pendingRef(v)["decisionId"].(string)
		out := vote(200, f.viewer, "approve")
		if mode == "all" {
			if out["decision"].(object)["nextStep"] != "wait" {
				t.Fatal(mode)
			}
			out = vote(200, f.reporter, "approve")
		}
		if out["decision"].(object)["nextStep"] != "released" {
			t.Fatal(mode, out)
		}
		f.move(card, "complete", "end")
	}
	card = f.approvalCard("sequential")
	path = f.path + "/decisions/" + pendingRef(f.submit(card))["decisionId"].(string)
	vote(409, f.reporter, "approve")
	vote(200, f.viewer, "approve")
	vote(200, f.reporter, "return")
	v = f.call(200, f.dev, card, "", "", nil)
	if !slices.Contains(asList(v["allowedActions"]), any("submit")) || v["current"].(object)["visit"].(object)["sequence"] != float64(2) {
		t.Fatal(v)
	}
}

func TestSDLCStopPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	var definition object
	if err := json.Unmarshal([]byte(manualWorkflow), &definition); err != nil {
		t.Fatal(err)
	}
	definition["entryNodeId"] = "agent"
	definition["nodes"] = append(asList(definition["nodes"]), object{"nodeId": "agent", "name": "Agent", "kind": "stage", "processor": object{"type": "ai", "roles": []string{"pm"}, "manualNodeId": "work", "exceptionNodeId": "work", "skillVersionIds": []string{}}, "ruleVersionIds": []string{}, "inputs": []string{}, "outputs": []object{}})
	f.sql("UPDATE workspaces SET auto_triage=true WHERE id=$1", f.ws)
	tid := f.engineTicket(definition)
	first := asList(f.call(200, f.dev, f.path+"/tickets/"+tid, "", "", nil)["workItems"])[0].(object)
	item := first["current"].(object)["workItemId"].(string)
	path := f.path + "/work-items/" + item
	attempt := f.runningAttempt(item)
	old := f.call(200, f.dev, path, "", "", nil)
	oldTag := f.tag
	v := f.decisionAct(path, 200, object{"action": "takeover", "reason": "接手"})["item"].(object)
	if v["state"] != "stopping" || v["processor"] != "ai" || hash(v["allowedActions"]) != hash([]string{"reconcile"}) {
		t.Fatal(v)
	}
	ref := pendingRef(v)
	detail := f.path + "/decisions/" + ref["decisionId"].(string)
	if got := f.call(200, f.dev, detail, "", "", nil); got["nextStep"] != "check_stop" {
		t.Fatal(got)
	}
	f.call(412, f.dev, path+"/actions", "", oldTag, object{"action": "pause", "reason": "晚到", "ticket": old["ticket"], "expected": old["current"]})
	if _, err := f.owner.Exec(t.Context(), "UPDATE task_attempts SET phase='committed_unacked' WHERE id=$1", attempt); err == nil {
		t.Fatal("accepted late result")
	}
	f.decisionAct(path, 400, object{"action": "reconcile", "reason": "查核", "releaseReceiptId": id()})
	for _, action := range []string{"reconcile", "stop", "release"} {
		if action == "release" {
			f.sql(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state,checked_at,external_ref,result)
 SELECT $1,organization_id,workspace_id,'worker',$1,'mismatch','release',id::text,'synthetic','recorded',now(),'unrelated','{}'
 FROM task_attempts WHERE id=$2`, id(), attempt)
			if got := f.decisionAct(path, 200, object{"action": "reconcile", "reason": "未釋放"})["item"].(object); got["state"] != "stopping" {
				t.Fatal(got)
			}
		}
		f.sql(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state,checked_at,external_ref,result)
 SELECT $1,organization_id,workspace_id,'worker',$1,$2,$2,id::text,'synthetic','recorded',now(),$2,'{"proofRef":"verified","stopRef":"stop","releaseRef":"release","status":"cancelled"}'
 FROM task_attempts WHERE id=$3`, id(), action, attempt)
	}
	v = f.decisionAct(path, 200, object{"action": "reconcile", "reason": "已釋放"})["item"].(object)
	if v["processor"] != "human" || pendingRef(v)["decisionId"] != ref["decisionId"] || !slices.Contains(asList(v["decisionActions"]), any("return_ai")) {
		t.Fatal(v)
	}
	check := f.call(200, f.dev, detail, "", "", nil)
	if stop := asList(check["stops"])[0].(object); stop["attemptId"] != attempt || stop["state"] != "stopped" {
		t.Fatal(check)
	}
	f.decisionAct(path, 409, object{"action": "resume", "reason": "未交回"})
	f.decisionAct(path, 200, object{"action": "answer", "answer": "檢查完成"})
	v = f.decisionAct(path, 200, object{"action": "return_ai", "reason": "交回"})["item"].(object)
	if v["state"] != "waiting_agent" {
		t.Fatal(v)
	}
}

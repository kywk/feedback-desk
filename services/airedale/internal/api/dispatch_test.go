package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestSDLCD06Postgres(t *testing.T) {
	dispatchFixture(t, 30, nil)
}
func dispatchFixture(t *testing.T, timeout int, ready func(*sdlcFixture, object), configure ...func(*sdlcFixture, object)) {
	f := newSDLCFixture(t)
	resources, skills, workflow := f.path+"/agent-resources", f.path+"/skills", f.path+"/workflow/"
	get := func(path string) object { t.Helper(); return f.call(200, f.dev, path, "", "", nil) }
	change := func(m object) {
		t.Helper()
		get(resources)
		tag := f.tag
		p := f.call(200, f.dev, resources+"/preview", "", tag, m)
		a := object{"previewId": p["previewId"], "confirmed": true}
		first := f.call(200, f.dev, resources+"/apply", p["previewId"].(string), tag, a)
		if hash(first) != hash(f.call(200, f.dev, resources+"/apply", p["previewId"].(string), tag, a)) {
			t.Fatal("apply replay")
		}
	}
	f.call(403, f.viewer, resources, "", "", nil)
	get(skills)
	draft := object{"skillKey": "review", "name": "檢查", "purpose": "合成", "version": "1", "source": "external", "sourceRef": "fixture", "instructions": "合成", "references": []string{}, "scripts": []string{}, "tools": []string{}, "capabilities": []string{"diff"}, "roles": []string{"rd"}, "stages": []string{"triage"}, "expectedInput": "diff", "expectedOutput": "summary"}
	skill := f.call(200, f.dev, skills, "", f.tag, draft)["skill"].(object)["skillVersionId"].(string)
	enable := object{"action": "enable_skill", "skillVersionId": skill, "reason": "合成"}
	get(resources)
	f.call(409, f.dev, resources+"/preview", "", f.tag, enable)
	evidence := id()
	f.sql("INSERT INTO dispatch_reviews SELECT organization_id,id,$2,$3,true,true FROM workspaces WHERE id=$1", f.ws, evidence, skill)
	change(object{"action": "approve_skill", "skillVersionId": skill, "reviewEvidenceId": evidence, "reason": "安全檢查"})
	change(enable)
	change(object{"action": "save_role", "role": object{"key": "rd", "name": "RD", "capabilities": []string{"diff"}, "tools": []string{}}})
	var session string
	if err := f.owner.QueryRow(t.Context(), "SELECT id FROM credentials WHERE digest=$1", digest(f.dev)).Scan(&session); err != nil {
		t.Fatal(err)
	}
	seed := func(name string, installed []string) (string, object) {
		t.Helper()
		connection, definition, instance := id(), id(), id()
		a := object{"channel": "bridge", "handshake": "pull", "dynamicSkills": false, "query": true, "cancel": false, "subscribe": false, "heartbeat": true}
		d := object{"definitionId": definition, "scope": "workspace", "approval": "approved", "name": name, "roles": []string{"rd"}}
		i := object{"instanceId": instance, "capacity": 1, "status": "online", "installedSkillVersionIds": installed, "capabilities": []string{"diff"}, "tools": []string{}}
		g := object{"dispatch": true, "data": true, "egress": true, "tools": []string{}, "tokens": 100, "cost": 50, "pullSession": session, "acceptSession": session, "verifySession": session}
		f.sql("INSERT INTO dispatch_sources SELECT organization_id,id,$2,1,1,true,$3,$4,$5,$6 FROM workspaces WHERE id=$1", f.ws, connection, a, d, i, g)
		key := object{"connectionId": connection, "bindingVersion": 1}
		change(object{"action": "bind_agent", "definitionId": definition, "key": key, "capacity": 1, "priority": 1})
		return instance, key
	}
	instance, key := seed("RD-01", []string{skill})
	missing, _ := seed("RD-02", []string{id()})
	// A preauthorized personal connection still needs registration and review.
	personal, personalDef, personalID := id(), id(), id()
	f.sql(`INSERT INTO dispatch_sources
 SELECT organization_id,workspace_id,$2,1,1,true,adapter,$3,jsonb_set(instance,'{instanceId}',to_jsonb($4::text)),permissions
 FROM dispatch_sources WHERE id=$1`, key["connectionId"], personal, object{"definitionId": personalDef, "ownerId": f.user, "scope": "personal", "approval": "pending", "roles": []string{"rd"}, "name": "personal"}, personalID)
	change(object{"action": "register_personal", "name": "Mine", "roles": []string{"rd"}, "key": object{"connectionId": personal, "bindingVersion": 1}})
	review := object{"action": "approve_agent", "definitionId": personalDef, "reason": "合成授權"}
	get(resources)
	before := f.tag
	preview := f.call(200, f.dev, resources+"/preview", "", before, review)
	f.sql("UPDATE dispatch_sources SET revision=revision+1 WHERE id=$1", personal)
	f.call(412, f.dev, resources+"/apply", "", before, object{"previewId": preview["previewId"], "confirmed": true})
	change(review)
	change(object{"action": "revoke_agent", "definitionId": personalDef, "reason": "合成撤銷"})
	get(resources)
	f.call(409, f.dev, resources+"/preview", "", f.tag, review)
	d := workflowTemplates()["manual"].(object)
	ai := workflowStages(workflowTemplates()["bugfix"].(object))["triage"]
	p := workflowProcessor(ai)
	p["manualNodeId"], p["exceptionNodeId"] = "work", "work"
	d["entryNodeId"] = "triage"
	d["nodes"] = append(asList(d["nodes"]), ai)
	d["edges"] = append(asList(d["edges"]), object{"from": "triage", "to": "end", "event": "complete", "priority": 0})
	rev := get(workflow + "draft")["draft"].(object)["draftRevision"]
	workflowPut(f, 200, id(), f.tag, object{"draftRevision": rev, "definition": d})
	if len(configure) > 0 {
		configure[0](f, ai)
		rev = get(workflow + "draft")["draft"].(object)["draftRevision"]
		workflowPut(f, 200, id(), f.tag, object{"draftRevision": rev, "definition": d})
	}
	change(object{"action": "bind_stage", "draftRevision": get(resources)["draftRevision"], "stage": object{"nodeId": "triage", "roles": []string{"rd"}, "skillVersionIds": []string{skill}, "mode": "hybrid", "autoReassign": false, "timeoutSeconds": timeout, "maxRetries": 1, "delegation": "L2", "maxDepth": 1}})
	get(resources)
	trial := f.call(200, f.dev, resources+"/trials", "", f.tag, object{"synthetic": true, "instanceId": missing, "nodeId": "triage", "sampleId": "synthetic_basic"})
	e := dispatchMap(trial, "eligibility")
	if e["eligible"] != false || !slices.Equal(stringList(e["reasons"]), []string{"missing_skill"}) || !slices.Equal(stringList(e["missingSkillVersionIds"]), []string{skill}) {
		t.Fatal(trial)
	}
	rev = get(workflow + "draft")["draft"].(object)["draftRevision"]
	tag := f.tag
	valid := f.call(200, f.dev, workflow+"validation", "", tag, object{"draftRevision": rev})
	if valid["valid"] != true {
		t.Fatal(valid)
	}
	f.call(201, f.dev, workflow+"versions", "", tag, object{"draftRevision": rev, "validationId": valid["validationId"]})
	f.sql("UPDATE workspaces SET auto_triage=true WHERE id=$1", f.ws)
	tid := f.call(202, f.dev, f.path+"/tickets", "", "", object{"summary": "Synthetic", "description": "D06"})["ticketId"].(string)
	var item string
	if err := f.owner.QueryRow(t.Context(), "SELECT id FROM work_items WHERE ticket_id=$1", tid).Scan(&item); err != nil {
		t.Fatal(err)
	}
	path := f.path + "/work-items/" + item + "/claim"
	child := func(parent string) string {
		t.Helper()
		child, visit := id(), id()
		f.sql(`WITH added AS (
 INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,display_key,title,priority,processor,state,waiting_reason,dispatch_parent)
 SELECT organization_id,workspace_id,$2,ticket_id,workflow_version_id,$3,$2::uuid::text,title,priority,processor,'waiting_agent','合成子項',id FROM work_items WHERE id=$1
 RETURNING *)
 INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT organization_id,workspace_id,current_visit_id,id,workflow_version_id,'triage',1 FROM added`, parent, child, visit)
		return child
	}
	checkBlocked := func(child, reason string) {
		t.Helper()
		target := f.path + "/work-items/" + child + "/claim"
		expected := get(target)["context"]
		result := f.call(200, f.dev, target, "", f.tag, object{"synthetic": true, "expected": expected, "mode": "manual", "instanceId": instance, "key": key})
		decision := dispatchMap(result, "decision")
		if decision["state"] != "manual" || decision["reason"] != reason || hash(decision) != hash(get(target)["decision"]) {
			t.Fatal(reason, result)
		}
	}
	first := child(item)
	checkBlocked(child(first), "depth")
	policy := object{"strategy": "default", "workspaceConcurrency": 2, "workspaceTokens": 99, "workspaceCostMicros": 200, "itemSeconds": timeout * 3, "itemCostMicros": 100}
	change(object{"action": "set_policy", "policy": policy})
	checkBlocked(first, "budget")
	policy["workspaceTokens"] = 500
	change(object{"action": "set_policy", "policy": policy})
	get(path)
	f.sql("UPDATE dispatch_sources SET enabled=false WHERE id=$1", key["connectionId"])
	f.call(403, f.dev, path, "", f.tag, object{"synthetic": true, "expected": get(path)["context"], "mode": "pull", "instanceId": instance, "key": key})
	f.sql("UPDATE dispatch_sources SET enabled=true,revision=revision+1 WHERE id=$1", key["connectionId"])
	ctx := get(path)["context"]
	tag = f.tag
	body := func(mode string) object {
		return object{"synthetic": true, "expected": ctx, "mode": mode, "instanceId": instance, "key": key}
	}
	f.call(403, f.dev, path, "", tag, body("push"))
	type result struct {
		status    int
		key, mode string
		out       object
	}
	results := make(chan result, 3)
	start := make(chan struct{})
	for _, mode := range []string{"manual", "pull", "pull"} {
		go func() {
			payload, _ := json.Marshal(body(mode))
			k := id()
			r := httptest.NewRequest("POST", "/api/v1"+path, bytes.NewReader(payload))
			r.Header.Set("Authorization", "Bearer "+f.dev)
			r.Header.Set("Idempotency-Key", k)
			r.Header.Set("If-Match", tag)
			w := httptest.NewRecorder()
			<-start
			f.h.ServeHTTP(w, r)
			var out object
			json.Unmarshal(w.Body.Bytes(), &out)
			results <- result{w.Code, k, mode, out}
		}()
	}
	close(start)
	var winner result
	for range 3 {
		r := <-results
		if r.status == 200 && winner.status == 0 {
			winner = r
		} else if r.status != 409 {
			t.Fatal(r)
		}
	}
	if winner.status != 200 || hash(winner.out) != hash(f.call(200, f.dev, path, winner.key, tag, body(winner.mode))) {
		t.Fatal("claim replay")
	}
	r := dispatchMap(dispatchMap(winner.out, "decision"), "reservation")
	if !slices.Equal(stringList(r["skillVersionIds"]), []string{skill}) {
		t.Fatal(winner.out)
	}
	var runs, held int
	if err := f.owner.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM dispatch_runs),reserved FROM dispatch_budget").Scan(&runs, &held); err != nil || runs != 1 || held != 1 {
		t.Fatal(err, runs, held)
	}
	a := object{"attemptId": r["attemptId"], "instanceId": instance, "reservationId": r["reservationId"], "key": key, "state": "sent_unknown"}
	confirm := object{"synthetic": true, "expected": ctx, "acceptance": a}
	get(path)
	f.call(200, f.dev, path+"/acceptance", "", f.tag, confirm)
	get(path)
	f.call(409, f.dev, path, "", f.tag, body("manual"))
	a["state"], a["externalWorkId"], a["acceptanceVersion"] = "accepted", "synthetic-1", 1
	get(path)
	f.call(200, f.dev, path+"/acceptance", "", f.tag, confirm)
	if dispatchMap(get(path), "acceptance")["state"] != "accepted" {
		t.Fatal("missing acceptance")
	}
	if ready != nil {
		ready(f, r)
		return
	}
	// A second item cannot consume an already held slot.
	other := child(item)
	otherPath := f.path + "/work-items/" + other
	otherBody := body("pull")
	otherBody["expected"] = get(otherPath + "/claim")["context"]
	queued := f.call(200, f.dev, otherPath+"/claim", "", f.tag, otherBody)
	if dispatchMap(queued, "decision")["state"] != "queued" {
		t.Fatal(queued)
	}
	if get(f.path + "/operations/" + dispatchMap(queued, "receipt")["operationId"].(string))["resourceId"] != other {
		t.Fatal("claim receipt")
	}
	// Simulate a new independent server capacity reading and rebind.
	f.sql("UPDATE dispatch_sources SET instance=jsonb_set(instance,'{capacity}','2'),revision=revision+1 WHERE id=$1", key["connectionId"])
	var def string
	if err := f.owner.QueryRow(t.Context(), "SELECT definition->>'definitionId' FROM dispatch_sources WHERE id=$1", key["connectionId"]).Scan(&def); err != nil {
		t.Fatal(err)
	}
	change(object{"action": "bind_agent", "key": key, "definitionId": def, "priority": 1, "capacity": 2})
	get(otherPath + "/claim")
	heldRun := dispatchMap(dispatchMap(f.call(200, f.dev, otherPath+"/claim", "", f.tag, otherBody), "decision"), "reservation")
	if heldRun == nil {
		t.Fatal("missing second hold")
	}
	f.sql("UPDATE dispatch_sources SET permissions=permissions||jsonb_build_object('notSentReservationIds',jsonb_build_array($2::text)) WHERE id=$1", key["connectionId"], heldRun["reservationId"])
	card := get(otherPath)
	paused := f.call(200, f.dev, otherPath+"/actions", "", f.tag, object{"action": "pause", "reason": "合成未送", "ticket": card["ticket"], "expected": card["current"]})
	if dispatchMap(paused, "item")["state"] != "paused" {
		t.Fatal(paused)
	}
	if err := f.owner.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM dispatch_runs WHERE released_at IS NULL),reserved FROM dispatch_budget").Scan(&runs, &held); err != nil || runs != 1 || held != 1 {
		t.Fatal(err, runs, held)
	}
	change(object{"action": "revoke_skill", "skillVersionId": skill, "reason": "撤銷"})
	get(path)
	f.call(409, f.dev, path, "", f.tag, body("pull"))
}

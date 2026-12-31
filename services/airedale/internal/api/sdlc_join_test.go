package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
)

// Publish synthetic snapshots directly. Editor validation has its own suite.
func (f *sdlcFixture) publishSplit(mode, remaining string, dbDependency bool) string {
	f.t.Helper()
	nodes := []object{{"kind": "branch", "nodeId": "choose"}, {"kind": "fork", "nodeId": "fork", "joinNodeId": "join"}, {"kind": "end", "nodeId": "end"}}
	join := object{"kind": "join_" + mode, "nodeId": "join"}
	if remaining != "" {
		join["remaining"] = remaining
	}
	nodes = append(nodes, join)
	edges := []object{}
	edge := func(a, b string) object {
		e := object{"from": a, "to": b, "event": "complete", "priority": 0}
		edges = append(edges, e)
		return e
	}
	edge("plan", "choose")
	edge("choose", "fork")["condition"] = object{"operator": "and", "conditions": []object{{"artifact": "plan"}, {"operator": "in", "field": "sourceKind", "values": []string{"builtin"}}}}
	edge("choose", "end")["priority"] = 1
	for i, k := range []string{"plan", "web", "api", "db", "verify"} {
		inputs := []string{"ticket"}
		if i >= 1 && i <= 3 {
			inputs = []string{"plan"}
			if dbDependency && k == "api" {
				inputs = append(inputs, "db")
			}
			edge("fork", k)["priority"] = i
			edge(k, "join")
		}
		nodes = append(nodes, object{"kind": "stage", "nodeId": k, "name": k, "processor": object{"type": "human", "role": "developer", "approvalRequired": false}, "ruleVersionIds": []string{}, "inputs": inputs, "outputs": []object{{"source": "summary", "key": k, "required": true, "format": "text", "verification": "nonempty"}}})
	}
	edge("join", "verify")
	edge("verify", "end")
	edges = append(edges, object{"from": "verify", "to": "verify", "priority": 1, "event": "return", "maxVisits": 1, "maxSeconds": 3600, "maxCostMicros": 100, "escalationNodeId": "plan"})
	return f.engineTicket(object{"entryNodeId": "plan", "nodes": nodes, "edges": edges})
}

func (f *sdlcFixture) engineTicket(definition object) string {
	f.t.Helper()
	version, receipt := id(), id()
	f.sql("UPDATE workflows SET draft_revision=draft_revision+1,definition=$2 WHERE workspace_id=$1", f.ws, definition)
	f.sql(`INSERT INTO operation_receipts(organization_id,workspace_id,id,operation_id,actor_ref,operation_key,action,target_ref,request_digest,state,result)
 SELECT organization_id,workspace_id,$2,$2,'fixture',$3,'publishWorkflowVersion',id::text,'digest','recorded','{}' FROM workflows WHERE workspace_id=$1`, f.ws, receipt, version)
	f.sql(`INSERT INTO workflow_versions(organization_id,workspace_id,id,workflow_id,version,draft_revision,validation_id,definition,receipt_id)
 SELECT organization_id,workspace_id,$2,id,draft_revision,draft_revision,$3,definition,$4 FROM workflows WHERE workspace_id=$1`, f.ws, version, id(), receipt)
	f.sql("UPDATE workflows SET active_version_id=$2 WHERE workspace_id=$1", f.ws, version)
	return f.call(202, f.dev, f.path+"/tickets", "", "", object{"summary": "D04", "description": "synthetic"})["ticketId"].(string)
}

func (f *sdlcFixture) move(path, event, target string) object {
	f.t.Helper()
	v := f.call(200, f.dev, path, "", "", nil)
	body := completeItem(v)
	body["transition"] = object{"event": event, "targetNodeId": target}
	return f.call(200, f.dev, path+"/transitions", "", f.tag, body)["item"].(object)
}

func TestSDLCJoinPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	for _, scenario := range [][2]string{{"all", ""}, {"any", "independent"}, {"any", "stop"}} {
		tid := f.publishSplit(scenario[0], scenario[1], false)
		parent := f.path + "/tickets/" + tid
		first := f.call(200, f.dev, parent, "", "", nil)["workItems"].([]any)[0].(object)
		card := f.path + "/work-items/" + first["current"].(object)["workItemId"].(string)
		f.submit(card)
		split := f.move(card, "complete", "choose")
		group := split["detail"].(object)["joins"].([]any)[0].(object)
		members := stringList(group["memberIds"])
		if len(members) != 3 || group["joined"] != false {
			t.Fatal("fork membership", group)
		}
		type report struct {
			path, tag, key string
			body           object
		}
		reports := []report{}
		for _, member := range members {
			path := f.path + "/work-items/" + member
			v := f.submit(path)
			results := v["detail"].(object)["results"].([]any)
			if len(asList(results[len(results)-1].(object)["upstreamResults"])) != 1 {
				t.Fatal("missing plan version")
			}
			body := completeItem(v)
			body["transition"].(object)["targetNodeId"] = "join"
			reports = append(reports, report{path, f.tag, id(), body})
		}
		// Concurrent writers share no fixture state. A changed join projection
		// requires a fresh GET and explicit re-evaluation of the same visit.
		start := make(chan struct{})
		codes := make(chan struct{ i, code int }, len(reports))
		for i, r := range reports {
			go func() {
				data, _ := json.Marshal(r.body)
				req := httptest.NewRequest("POST", "/api/v1"+r.path+"/transitions", bytes.NewReader(data))
				req.Header.Set("Authorization", "Bearer "+f.dev)
				req.Header.Set("If-Match", r.tag)
				req.Header.Set("Idempotency-Key", r.key)
				w := httptest.NewRecorder()
				<-start
				f.h.ServeHTTP(w, req)
				codes <- struct{ i, code int }{i, w.Code}
			}()
		}
		close(start)
		successful := 0
		for range reports {
			result := <-codes
			r := reports[result.i]
			switch result.code {
			case 200:
				successful++
				f.call(200, f.dev, r.path+"/transitions", r.key, r.tag, r.body)
			case 412:
				if scenario[1] != "stop" {
					f.move(r.path, "complete", "join")
				} else {
					v := f.call(200, f.dev, r.path, "", "", nil)
					r.body["expected"] = v["current"]
					f.call(409, f.dev, r.path+"/transitions", "", f.tag, r.body)
				}
			default:
				t.Fatalf("concurrent transition %d", result.code)
			}
		}
		if successful == 0 {
			t.Fatal("no concurrent winner")
		}
		var visits int
		if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM stage_visits v JOIN work_items i ON i.id=v.work_item_id WHERE i.ticket_id=$1 AND v.node_id='verify'`, tid).Scan(&visits); err != nil || visits != 1 {
			t.Fatal("join advanced", visits, err)
		}
		for _, r := range reports {
			v := f.call(200, f.dev, r.path, "", "", nil)
			g := v["detail"].(object)["joins"].([]any)[0].(object)
			want := 3
			if scenario[1] == "stop" {
				want = 1
			}
			if g["joined"] != true || len(stringList(g["completedIds"])) != want {
				t.Fatal(g)
			}
			if v["current"].(object)["visit"].(object)["nodeId"] == "verify" {
				f.submit(r.path)
				back := f.move(r.path, "return", "verify")
				if back["current"].(object)["visit"].(object)["sequence"] != float64(2) {
					t.Fatal("reused visit")
				}
				f.submit(r.path)
				f.move(r.path, "return", "plan")
			}
		}
	}
	f.checkBranchDependency()
	f.checkEngineFallback()
	f.checkResultImpact()
	board := f.call(200, f.dev, f.path+"/board?search=not-found", "", "", nil)
	for _, raw := range board["columns"].([]any) {
		c := raw.(object)
		if c["nodeId"] == "work" && c["legacy"] == true && c["count"] == float64(0) {
			return
		}
	}
	t.Fatal("filter removed populated legacy column")
}

func (f *sdlcFixture) checkEngineFallback() {
	var definition object
	if err := json.Unmarshal([]byte(manualWorkflow), &definition); err != nil {
		f.t.Fatal(err)
	}
	skill, rule := id(), id()
	ai := object{"type": "ai", "roles": []string{"pm"}, "skillVersionIds": []string{skill}, "manualNodeId": "manual", "exceptionNodeId": "manual"}
	entry := object{"kind": "stage", "nodeId": "agent", "name": "agent", "processor": ai, "inputs": []string{}, "outputs": []object{}, "ruleVersionIds": []string{rule}}
	definition["entryNodeId"] = "agent"
	definition["nodes"].([]any)[0].(object)["nodeId"] = "manual"
	definition["nodes"] = append(definition["nodes"].([]any), entry)
	definition["edges"] = []object{{"from": "agent", "to": "end", "event": "complete", "priority": 0}, {"from": "manual", "to": "end", "event": "complete", "priority": 0}}
	first := func(tid string) string {
		item := f.call(200, f.dev, f.path+"/tickets/"+tid, "", "", nil)["workItems"].([]any)[0].(object)
		return f.path + "/work-items/" + item["current"].(object)["workItemId"].(string)
	}
	path := first(f.engineTicket(definition))
	if f.submit(path)["current"].(object)["visit"].(object)["nodeId"] != "manual" {
		f.t.Fatal("AI disabled")
	}
	f.move(path, "complete", "end")
	f.sql(`INSERT INTO workflow_resource_versions(organization_id,workspace_id,id,kind,state)
 SELECT organization_id,id,$2,'skill','active' FROM workspaces WHERE id=$1`, f.ws, skill)
	f.sql(`INSERT INTO workflow_resource_versions(organization_id,workspace_id,id,kind,state)
 SELECT organization_id,id,$2,'rule','active' FROM workspaces WHERE id=$1`, f.ws, rule)
	f.sql("UPDATE workspaces SET auto_triage=true WHERE id=$1", f.ws)
	path = first(f.engineTicket(definition))
	before := f.call(200, f.dev, path, "", "", nil)
	if before["processor"] != "ai" || slices.Contains(asList(before["warnings"]), any("blocked")) {
		f.t.Fatal("active resource blocked")
	}
	tag := f.tag
	f.sql("UPDATE workflow_resource_versions SET state='revoked' WHERE id=$1", skill)
	after := f.call(200, f.dev, path, "", "", nil)
	if !slices.Contains(asList(after["warnings"]), any("blocked")) || f.tag == tag {
		f.t.Fatal("revoked skill allowed")
	}
	f.call(412, f.dev, path+"/actions", "", tag, object{"action": "takeover", "ticket": before["ticket"], "expected": before["current"], "reason": "人工替代"})
	f.sql("UPDATE workspaces SET auto_triage=false WHERE id=$1", f.ws)
}

// Version-specific invalidation reaches a transitive consumer but leaves an
// unrelated same-ticket result and its validator untouched.
func (f *sdlcFixture) checkResultImpact() {
	a, b, c, d := f.add("A"), f.add("B"), f.add("C"), f.add("D")
	validResult := func(path string, v object) object {
		results := v["detail"].(object)["results"].([]any)
		if len(results) != 1 || results[0].(object)["valid"] != true {
			f.t.Fatalf("%s: expected one valid submission", path)
		}
		return results[0].(object)
	}
	link := func(path string, upstream any) any {
		v := f.submit(path)
		r := validResult(path, v)
		if upstream != nil {
			decision := object{"visitId": v["current"].(object)["visit"].(object)["visitId"], "version": r["version"], "action": "approve", "reason": "合成核准", "at": r["submittedAt"]}
			f.sql("UPDATE work_items SET manual_detail=jsonb_set(manual_detail,'{decisions}',$2::jsonb) WHERE id=$1", v["current"].(object)["workItemId"], []object{decision})
			f.sql(`UPDATE work_items SET manual_detail=jsonb_set(manual_detail,'{results,0,upstreamResults}',$2::jsonb)
 WHERE id=$1`, v["current"].(object)["workItemId"], []any{upstream})
		}
		return r["version"]
	}
	bVersion := link(b, link(a, nil))
	cVersion := link(c, bVersion)
	dependents := []struct {
		path    string
		version any
	}{{b, bVersion}, {c, cVersion}}
	for _, dep := range dependents {
		validResult(dep.path, f.call(200, f.dev, dep.path, "", "", nil))
	}
	f.submit(d)
	tag := f.tag
	f.submit(a)
	for _, dep := range dependents {
		path, version := dep.path, dep.version
		v := f.call(200, f.dev, path, "", "", nil)
		current := v["current"].(object)
		visit := current["visit"].(object)
		detail := v["detail"].(object)
		// The API hides results whose upstream version is no longer valid.
		if visit["sequence"] != float64(2) || len(detail["results"].([]any)) != 0 {
			f.t.Fatalf("%s: expected a new visit with no visible stale result", path)
		}
		var results []object
		if err := f.owner.QueryRow(f.t.Context(), "SELECT manual_detail->'results' FROM work_items WHERE id=$1", current["workItemId"]).Scan(&results); err != nil {
			f.t.Fatal(err)
		}
		if len(results) != 1 || results[0]["valid"] != false || hash(results[0]["version"]) != hash(version) {
			f.t.Fatalf("%s: original result not retained as invalid", path)
		}
		decisions := detail["decisions"].([]any)
		if len(decisions) != 1 {
			f.t.Fatalf("%s: expected one historical approval", path)
		}
		approval := decisions[0].(object)
		oldVisit := results[0]["current"].(object)["visit"].(object)
		if approval["action"] != "approve" || hash(approval["version"]) != hash(version) || approval["visitId"] != oldVisit["visitId"] || approval["visitId"] == visit["visitId"] {
			f.t.Fatalf("%s: approval must remain bound to the invalidated visit and version", path)
		}
	}
	f.call(200, f.dev, d, "", "", nil)
	if tag != f.tag {
		f.t.Fatal("unrelated result fenced")
	}
}

func (f *sdlcFixture) checkBranchDependency() {
	tid := f.publishSplit("all", "", true)
	first := f.call(200, f.dev, f.path+"/tickets/"+tid, "", "", nil)["workItems"].([]any)[0].(object)
	web := f.path + "/work-items/" + first["current"].(object)["workItemId"].(string)
	f.submit(web)
	group := f.move(web, "complete", "choose")["detail"].(object)["joins"].([]any)[0].(object)
	ids := stringList(group["memberIds"])
	api, db := f.path+"/work-items/"+ids[1], f.path+"/work-items/"+ids[2]
	f.sql("UPDATE work_items SET state='needs_help',waiting_reason='合成求助' WHERE id=$1", ids[2])
	blocked := f.call(200, f.dev, api, "", "", nil)
	if blocked["state"] != "waiting_dependency" || len(asList(blocked["allowedActions"])) != 0 {
		f.t.Fatal("DB dependency bypass")
	}
	f.submit(web)
	f.move(web, "complete", "join")
	v := f.call(200, f.dev, db, "", "", nil)
	f.call(200, f.dev, db+"/actions", "", f.tag, object{"ticket": v["ticket"], "expected": v["current"], "action": "answer", "answer": "合成回覆"})
	f.submit(db)
	f.move(db, "complete", "join")
	ready := f.submit(api)
	result := ready["detail"].(object)["results"].([]any)[0].(object)
	if len(asList(result["upstreamResults"])) != 2 {
		f.t.Fatal("missing approved inputs")
	}
	if f.move(api, "complete", "join")["current"].(object)["visit"].(object)["nodeId"] != "verify" {
		f.t.Fatal("no verification")
	}
}

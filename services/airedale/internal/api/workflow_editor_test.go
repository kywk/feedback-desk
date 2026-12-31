package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func workflowPut(f *sdlcFixture, want int, key, etag string, body object) object {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	r := httptest.NewRequest("PUT", "/api/v1"+f.path+"/workflow/draft", bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+f.dev)
	r.Header.Set("Idempotency-Key", key)
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != want {
		f.t.Fatalf("PUT got %d want %d", w.Code, want)
	}
	f.tag = w.Header().Get("ETag")
	var result object
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		f.t.Fatal(err)
	}
	return result
}

func TestSDLCWorkflowPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	path := f.path + "/workflow/"
	parent := f.path + "/tickets/" + f.tid
	card := f.add("D03")
	f.submit(card)
	f.call(403, f.viewer, path+"draft", "", "", nil)
	editor := f.call(200, f.dev, path+"draft", "", "", nil)
	original := f.tag
	draft := editor["draft"].(object)
	templates := editor["templates"].(object)
	if len(templates) != 8 || draft["activeVersionId"] != f.ticket["workflowVersionId"] {
		t.Fatal(editor)
	}
	f.call(404, f.dev, path+"draft?compareVersionId="+id(), "", "", nil)
	f.call(400, f.dev, path+"draft?compareVersionId=x", "", "", nil)
	body := object{"draftRevision": draft["draftRevision"], "definition": templates["feature"]}
	workflowPut(f, 428, "missing", "", body)
	workflowPut(f, 400, "invalid", original, object{"draftRevision": 1, "definition": object{"nodes": []any{}, "edges": []any{}, "secret": "unsafe"}})
	saved := workflowPut(f, 200, "save", original, body)
	tag := f.tag
	if tag == "" || tag == original || hash(workflowPut(f, 200, "save", original, body)) != hash(saved) || tag != f.tag {
		t.Fatal("save replay")
	}
	workflowPut(f, 412, "stale", original, body)
	workflowPut(f, 409, "save", original, object{"draftRevision": 1, "definition": templates["blank"]})
	compare := f.call(200, f.dev, path+"draft?compareVersionId="+draft["activeVersionId"].(string), "", "", nil)
	if len(compare["comparison"].(object)["changes"].([]any)) == 0 || tag == f.tag {
		t.Fatal("comparison")
	}
	d := f.call(200, f.dev, path+"draft", "", "", nil)["draft"].(object)
	if tag != f.tag {
		t.Fatal("new draft tag")
	}
	validate := object{"draftRevision": d["draftRevision"]}
	valid := f.call(200, f.dev, path+"validation", "validate", tag, validate)
	if valid["valid"] != true {
		t.Fatal(valid)
	}
	f.call(412, f.dev, path+"versions", "wrong", tag, object{"draftRevision": 2, "validationId": id()})
	publish := object{"draftRevision": d["draftRevision"], "validationId": valid["validationId"]}
	published := f.call(201, f.dev, path+"versions", "publish", tag, publish)
	if hash(f.call(201, f.dev, path+"versions", "publish", tag, publish)) != hash(published) {
		t.Fatal("publish replay")
	}
	f.call(412, f.dev, path+"versions", "repeat", tag, publish)
	target := published["workflowVersionId"]
	for _, r := range []object{saved, valid, published} {
		f.call(200, f.dev, f.path+"/operations/"+r["receipt"].(object)["operationId"].(string), "", "", nil)
	}
	legacy := func(want bool) {
		t.Helper()
		board := f.call(200, f.dev, f.path+"/board?search=absent", "", "", nil)
		for _, raw := range board["columns"].([]any) {
			c := raw.(object)
			if c["nodeId"] == "work" && c["legacy"] == true {
				if !want {
					t.Fatal("legacy remains")
				}
				return
			}
		}
		if want {
			t.Fatal("legacy hidden by filter")
		}
	}
	legacy(true)
	newID := f.call(202, f.dev, f.path+"/tickets", "new", "", object{"summary": "Synthetic", "description": "D03"})["ticketId"].(string)
	if f.parent(f.dev, f.path+"/tickets/"+newID)["workflowVersionId"] != target {
		t.Fatal("new ticket")
	}
	if hash(f.parent(f.dev, parent)) != hash(f.ticket) {
		t.Fatal("old ticket moved")
	}
	tag = f.tag
	preview := object{"ticket": f.ticket, "targetVersionId": target}
	missing := f.call(200, f.dev, parent+"/workflow-preview", "missing", tag, preview)
	apply := func(p object) object {
		return object{"ticket": f.ticket, "targetVersionId": target, "previewId": p["previewId"], "previewRevision": p["previewRevision"], "reason": "D03"}
	}
	f.call(409, f.dev, parent+"/workflow-transfer", "blocked", tag, apply(missing))
	mapping := object{"from": "work", "to": "requirements"}
	preview["mappings"] = []object{mapping, mapping}
	f.call(400, f.dev, parent+"/workflow-preview", "duplicate", tag, preview)
	preview["mappings"] = []object{mapping}
	f.sql("UPDATE work_items SET state='stopping',waiting_reason='停止待查' WHERE ticket_id=$1", f.tid)
	f.parent(f.dev, parent)
	tag = f.tag
	blocked := f.call(200, f.dev, parent+"/workflow-preview", "stopping", tag, preview)
	f.call(409, f.dev, parent+"/workflow-transfer", "stopping", tag, apply(blocked))
	f.sql("UPDATE work_items SET state='waiting_human',waiting_reason='等待人工' WHERE ticket_id=$1", f.tid)
	f.parent(f.dev, parent)
	tag = f.tag
	p := f.call(200, f.dev, parent+"/workflow-preview", "preview", tag, preview)
	impacts := p["impacts"].([]any)
	if len(impacts) != 2 || len(impacts[1].(object)["invalidatedResults"].([]any))+len(impacts[0].(object)["invalidatedResults"].([]any)) != 1 {
		t.Fatal(p)
	}
	f.sql("UPDATE work_items SET priority='high' WHERE ticket_id=$1", f.tid)
	f.call(412, f.dev, parent+"/workflow-transfer", "stale", tag, apply(p))
	f.parent(f.dev, parent)
	tag = f.tag
	p = f.call(200, f.dev, parent+"/workflow-preview", "current", tag, preview)
	req := apply(p)
	before := f.counts()
	f.interruptOutbox()
	f.call(503, f.dev, parent+"/workflow-transfer", "transfer", tag, req)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if before != f.counts() || hash(f.parent(f.dev, parent)) != hash(f.ticket) || tag != f.tag {
		t.Fatal("partial transfer")
	}
	got := f.call(200, f.dev, parent+"/workflow-transfer", "transfer", tag, req)
	counts := f.counts()
	replay := f.call(200, f.dev, parent+"/workflow-transfer", "transfer", tag, req)
	if hash(replay) != hash(got) || counts != f.counts() || len(got["items"].([]any)) != 2 || got["ticket"].(object)["workflowVersionId"] != target {
		t.Fatal(got)
	}
	legacy(false)
	view := f.call(200, f.dev, card, "", "", nil)
	if view["detail"].(object)["results"].([]any)[0].(object)["valid"] != false {
		t.Fatal("stale result")
	}
	receipt := f.path + "/operations/" + got["receipt"].(object)["operationId"].(string)
	f.call(200, f.dev, receipt, "", "", nil)
	workflowNegativeCases(f)
	workflowPolicyPublication(f)
	workflowVersionGrants(f)
	f.revokeDeveloper()
	f.call(404, f.dev, receipt, "", "", nil)
	f.call(403, f.dev, parent+"/workflow-transfer", "transfer", tag, req)
}

func workflowNegativeCases(f *sdlcFixture) {
	path := f.path + "/workflow/"
	save := func(d object) (any, string) {
		draft := f.call(200, f.dev, path+"draft", "", "", nil)["draft"].(object)
		saved := workflowPut(f, 200, id(), f.tag, object{"definition": d, "draftRevision": draft["draftRevision"]})
		return saved["draft"].(object)["draftRevision"], f.tag
	}
	checkInvalid := func(d object, codes ...string) {
		rev, tag := save(d)
		result := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": rev})
		if result["validationId"] != nil || result["valid"] != false {
			f.t.Fatal(result)
		}
		found := map[any]bool{}
		for _, raw := range result["diagnostics"].([]any) {
			diag := raw.(object)
			if diag["pointer"] == "" || diag["message"] == "" {
				f.t.Fatal(diag)
			}
			found[diag["code"]] = true
		}
		for _, code := range codes {
			if !found[code] {
				f.t.Fatalf("missing %s: %v", code, result)
			}
		}
	}
	templates := workflowTemplates()
	checkInvalid(templates["blank"].(object), "entry", "terminal")
	ai := templates["bugfix"].(object)
	proc := workflowProcessor(workflowStages(ai)["triage"])
	proc["manualNodeId"] = "missing"
	proc["exceptionNodeId"] = "end"
	checkInvalid(ai, "missing_agent", "missing_manual", "missing_exception")
	d := templates["manual"].(object)
	stage := workflowStages(d)["work"]
	stage["limits"] = object{"stallSeconds": 90, "totalSeconds": 30}
	edge := d["edges"].([]any)[0].(object)
	edge["to"] = "work"
	d["edges"] = []any{edge, edge}
	checkInvalid(d, "unbounded", "terminal", "invalid_limits", "conflict")
	rev, tag := save(templates["maintenance"].(object))
	valid := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": rev})
	newer, tag := save(templates["maintenance"].(object))
	f.call(412, f.dev, path+"versions", "", tag, object{"draftRevision": newer, "validationId": valid["validationId"]})
}

func TestWorkflowValidation(t *testing.T) {
	templates := workflowTemplates()
	for _, raw := range templates {
		workflowShape(raw.(object))
	}
	d := templates["manual"].(object)
	condition := func(value string) object { return object{"field": "priority", "operator": "equals", "value": value} }
	edge := d["edges"].([]any)[0].(object)
	edge["condition"] = object{"operator": "or", "conditions": []any{condition("high"), condition("medium")}}
	other := object{"from": "work", "to": "end", "event": "complete", "priority": int64(0), "condition": condition("low")}
	d["edges"] = []any{edge, other}
	workflowShape(d)
	q := &request{}
	if got := q.workflowDiagnostics(d); len(got) != 0 {
		t.Fatal(got)
	}
	other["condition"] = object{"field": "priority", "operator": "in", "values": []any{"high", "low"}}
	if got := q.workflowDiagnostics(d); len(got) != 1 || got[0]["code"] != "conflict" {
		t.Fatal(got)
	}
	other["condition"] = object{"operator": "and", "conditions": []any{condition("low"), condition("high")}}
	if got := q.workflowDiagnostics(d); len(got) != 1 || got[0]["code"] != "condition" {
		t.Fatal(got)
	}
	old := workflowTemplates()["manual"].(object)
	next := workflowTemplates()["manual"].(object)
	nodes := next["nodes"].([]any)
	nodes[0], nodes[1] = nodes[1], nodes[0]
	if changes := workflowDiff(old, next); len(changes) != 2 || changes[0]["kind"] != "moved" || changes[1]["kind"] != "moved" {
		t.Fatal(changes)
	}
}

func TestWorkflowJoinValidation(t *testing.T) {
	d := workflowTemplates()["maintenance"].(object)
	d["nodes"] = append(d["nodes"].([]any), object{"kind": "fork", "nodeId": "split", "joinNodeId": "merge"}, object{"kind": "join_all", "nodeId": "merge"})
	edges := []any{}
	for _, pair := range [][2]string{{"scope", "split"}, {"split", "maintenance"}, {"split", "test"}, {"maintenance", "merge"}, {"test", "merge"}, {"merge", "end"}} {
		edges = append(edges, object{"from": pair[0], "to": pair[1], "event": "complete", "priority": int64(0)})
	}
	d["edges"] = edges
	workflowShape(d)
	q := &request{}
	if got := q.workflowDiagnostics(d); len(got) != 0 {
		t.Fatal(got)
	}
	edges[3].(object)["to"] = "end"
	if got := q.workflowDiagnostics(d); len(got) != 1 || got[0]["code"] != "invalid_join" {
		t.Fatal(got)
	}
}

// Exercise version grants as postgres fixtures. No dispatcher or external
// endpoint is enabled. This case needs the S3 registry in the unified V1.
func workflowVersionGrants(f *sdlcFixture) {
	provider, agent, instance := id(), id(), id()
	f.sql(`INSERT INTO providers(organization_id,workspace_id,id,grant_id,kind,protocol,binding_state,enabled,dispatch_allowed)
 SELECT organization_id,id,$2,$3,'external','bridge','active',true,true FROM workspaces WHERE id=$1`, f.ws, provider, id())
	f.sql(`INSERT INTO agent_definitions(organization_id,workspace_id,id,provider_id,role,instruction_revision,capabilities)
 SELECT organization_id,id,$2,$3,'pm',1,ARRAY['text'] FROM workspaces WHERE id=$1`, f.ws, agent, provider)
	f.sql(`INSERT INTO agent_instances(organization_id,workspace_id,id,definition_id,instance_name,concurrency,code_digest,expires_at)
 SELECT organization_id,id,$2,$3,'fixture',1,repeat('a',64),now()+interval '1 hour' FROM workspaces WHERE id=$1`, f.ws, instance, agent)
	f.sql("UPDATE agent_instances SET state='paired',code_digest=NULL,credential_digest=repeat('b',64) WHERE id=$1", instance)
	skill, rule, foreign := id(), id(), id()
	for _, r := range [][3]string{{f.ws, skill, "skill"}, {f.ws, rule, "rule"}, {f.ws2, foreign, "skill"}} {
		f.sql(`INSERT INTO workflow_resource_versions(organization_id,workspace_id,id,kind,state)
 SELECT organization_id,id,$2,$3,'active' FROM workspaces WHERE id=$1`, r[0], r[1], r[2])
	}
	d := workflowTemplates()["manual"].(object)
	nodes := d["nodes"].([]any)
	ai := workflowStages(workflowTemplates()["bugfix"].(object))["triage"]
	ai["ruleVersionIds"] = []any{rule}
	proc := workflowProcessor(ai)
	proc["manualNodeId"], proc["exceptionNodeId"] = "work", "work"
	d["entryNodeId"] = "triage"
	d["nodes"] = append(nodes, ai)
	d["edges"] = append(d["edges"].([]any), object{"from": "triage", "to": "end", "event": "complete", "priority": 0})
	path := f.path + "/workflow/"
	var revision any
	var tag string
	validate := func(ref string) object {
		draft := f.call(200, f.dev, path+"draft", "", "", nil)["draft"].(object)
		proc["skillVersionIds"] = []any{ref}
		saved := workflowPut(f, 200, id(), f.tag, object{"draftRevision": draft["draftRevision"], "definition": d})
		revision, tag = saved["draft"].(object)["draftRevision"], f.tag
		return f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": revision})
	}
	for _, ref := range []string{foreign, rule, agent} {
		if v := validate(ref); v["valid"] != false || v["validationId"] != nil {
			f.t.Fatal("unauthorized version", v)
		}
	}
	valid := validate(skill)
	if valid["valid"] != true {
		f.t.Fatal(valid)
	}
	f.sql("UPDATE workflow_resource_versions SET state='revoked' WHERE id=$1", skill)
	f.call(409, f.dev, path+"versions", "", tag, object{"draftRevision": revision, "validationId": valid["validationId"]})
	f.sql("UPDATE workflow_resource_versions SET state='revoked' WHERE id=$1", rule)
	failed := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": revision})
	found := map[any]bool{}
	for _, v := range failed["diagnostics"].([]any) {
		found[v.(object)["code"]] = true
	}
	if !found["revoked_skill"] || !found["revoked_rule"] || failed["validationId"] != nil {
		f.t.Fatal(failed)
	}
}

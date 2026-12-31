package api

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestContextAccounting(t *testing.T) {
	p := newPlan(defaultBudget("triage", 100))
	p.load("rules", sourceRef("rule", id(), 1), strings.Repeat("規", 16), true)
	if !slices.Equal(p.blockers, []string{"required_overflow"}) || p.total != 0 || len(p.entries[0].(object)) != 2 {
		t.Fatal(p)
	}
	if ruleConflict([]object{{"mandatory": true, "markdown": "禁止外送"}}, []object{{"markdown": "允許外送"}}) != "repository_conflict" {
		t.Fatal("unsafe override")
	}
}
func (f *sdlcFixture) changeRule(auth string, ch object) string {
	f.t.Helper()
	path := f.path + "/rules"
	f.call(200, auth, path, "", "", nil)
	tag := f.tag
	v := f.call(200, auth, path+"/preview", "", tag, object{"change": ch})
	if v["applicable"] != true {
		f.t.Fatal(v)
	}
	body := object{"previewId": v["previewId"], "confirmed": true}
	key := id()
	a := f.call(200, auth, path+"/apply", key, tag, body)
	if hash(a) != hash(f.call(200, auth, path+"/apply", key, tag, body)) {
		f.t.Fatal("rule replay")
	}
	return a["versionId"].(string)
}
func TestSDLCD10Postgres(t *testing.T) {
	var rule string
	dispatchFixture(t, 3600, func(f *sdlcFixture, r object) {
		x := monitorFixture(f, r)
		get := func(path string) object { t.Helper(); return f.call(200, x.human, path, "", "", nil) }
		ctx, handoff, memory, md := x.path+"/context", x.path+"/handoff", f.path+"/memory", f.path+"/markdown"
		if !slices.Equal(stringList(r["ruleVersionIds"]), []string{rule}) {
			t.Fatal(r)
		}
		snap := asList(get(ctx)["versions"])[0].(object)
		if snap["versionId"] != r["contextVersionId"] || snap["state"] != "ready" {
			t.Fatal(snap)
		}
		f.call(403, f.other, ctx, "", "", nil)
		f.call(403, f.viewer, memory+"?view=review", "", "", nil)
		expected := snap["expected"]
		signal := object{"kind": "progress", "source": "checkpoint", "evidenceId": id()}
		x.attest(signal, object{"content": "synthetic checkpoint"})
		x.send(signal)
		evidence := sourceRef("evidence", signal["evidenceId"], 1)
		proposal := object{"expected": expected, "runId": r["runId"], "evidence": []object{evidence}, "category": "engineering", "scope": "workspace", "reason": "synthetic", "conflicts": []string{}, "openQuestions": []string{}, "change": object{"action": "add", "markdown": "D10-private"}}
		get(memory)
		tag := f.tag
		f.call(428, x.human, memory+"/proposals", "", "", proposal)
		p := f.call(200, x.human, memory+"/proposals", "", tag, proposal)
		if len(asList(get(memory)["matches"])) != 0 {
			t.Fatal("pending published")
		}
		review := object{"proposalVersionId": p["versionId"], "revision": 1, "decision": object{"action": "approve"}, "reason": "verified"}
		f.call(412, x.human, memory+"/reviews", "", tag, review)
		get(memory + "?view=review")
		result := f.call(200, x.human, memory+"/reviews", "", f.tag, review)
		op := f.path + "/operations/" + dispatchMap(result, "receipt")["operationId"].(string)
		if get(op)["resourceId"] != result["versionId"] {
			t.Fatal("receipt")
		}
		if len(asList(get(memory + "?q=private")["matches"])) != 1 {
			t.Fatal("missing approved memory")
		}
		other := "/workspaces/" + f.ws2 + "/memory"
		if len(asList(f.call(200, f.other, other, "", "", nil)["matches"])) != 0 {
			t.Fatal("workspace memory escaped")
		}
		proposal["scope"] = "organization"
		get(memory)
		promoted := f.call(200, x.human, memory+"/proposals", "", f.tag, proposal)
		review["proposalVersionId"] = promoted["versionId"]
		get(memory + "?view=review")
		f.call(200, x.human, memory+"/reviews", "", f.tag, review)
		if len(asList(f.call(200, f.other, other, "", "", nil)["matches"])) != 1 {
			t.Fatal("missing reviewed promotion")
		}
		proposal["scope"] = "workspace"
		proposal["change"] = object{"action": "question", "targetVersionId": result["versionId"]}
		get(memory)
		flagged := f.call(200, x.human, memory+"/proposals", "", f.tag, proposal)
		if len(asList(get(memory)["matches"])) != 1 {
			t.Fatal("question did not suspend retrieval")
		}
		review["proposalVersionId"] = flagged["versionId"]
		review["decision"] = object{"action": "reject"}
		get(memory + "?view=review")
		f.call(200, x.human, memory+"/reviews", "", f.tag, review)
		if len(asList(get(memory)["matches"])) != 2 {
			t.Fatal("rejected question suppressed memory")
		}
		target := object{"kind": "memory", "versionId": result["versionId"]}
		export := object{"target": target, "format": "markdown"}
		get(md)
		key, etag := id(), f.tag
		f.call(200, x.human, md+"/export", key, etag, export)
		ref := sourceRef("memory", result["versionId"], 1)
		supplement := object{"expected": expected, "attemptId": r["attemptId"], "baseVersionId": snap["versionId"], "sources": []object{ref}, "reason": "synthetic"}
		get(ctx)
		f.call(200, x.human, ctx, "", f.tag, supplement)
		versions := asList(get(ctx)["versions"])
		if len(versions) != 2 || hash(versions[0]) != hash(snap) {
			t.Fatal("rewrote history")
		}
		content := object{"goal": "D10-private", "environment": "synthetic", "artifacts": []object{}, "sources": []object{ref}}
		for _, k := range strings.Fields(handoffLists) {
			content[k] = []string{}
		}
		save := object{"expected": expected, "attemptId": r["attemptId"], "contextVersionId": snap["versionId"], "action": "save", "trigger": "session_switch", "content": content}
		f.call(200, x.dev, handoff, "", "", nil)
		f.call(200, x.dev, handoff, "", f.tag, save)
		if get(handoff)["status"] != "available" {
			t.Fatal("missing handoff")
		}
		x.now = x.now.Add(121 * time.Second)
		x.scan(true)
		run := dispatchMap(x.get(), "run")
		rebuild := object{"expected": run["context"], "attemptId": r["attemptId"], "contextVersionId": snap["versionId"], "action": "rebuild", "runRevision": run["revision"]}
		get(handoff)
		f.call(200, x.human, handoff, "", f.tag, rebuild)
		h := dispatchMap(get(handoff), "handoff")
		if h["trigger"] != "interruption" || h["checkpointId"] != signal["evidenceId"] || h["latestEvidenceId"] != signal["evidenceId"] {
			t.Fatal(h)
		}
		if !slices.Equal(stringList(dispatchMap(get(x.path), "run")["allowedActions"]), []string{"reconcile"}) {
			t.Fatal("rebuild granted authority")
		}
		checkMemory := func(refs, adoptions float64) {
			t.Helper()
			report := get(f.path + "/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z&includeSdlc=true")
			metrics := asList(dispatchMap(report, "sdlc")["metrics"])
			if metricByName(t, metrics, "memory_references")["value"] != refs || metricByName(t, metrics, "memory_adoptions")["value"] != adoptions {
				t.Fatal("memory metrics", metrics)
			}
			found := false
			for _, raw := range asList(get(f.path + "/inbox")["items"]) {
				if raw.(object)["topic"] == "memory" {
					found = true
				}
			}
			if found != (adoptions > 0) {
				t.Fatal("memory notifications")
			}
		}
		checkMemory(1, 2)
		f.sql("DELETE FROM dispatch_evidence WHERE id=$1", signal["evidenceId"])
		checkMemory(0, 0)
		for _, path := range []string{memory, memory + "?view=review", md, handoff, ctx, f.path + "/knowledge"} {
			v := get(path)
			raw, _ := json.Marshal(v)
			if strings.Contains(string(raw), "D10-private") || strings.Contains(string(raw), result["versionId"].(string)) || path == handoff && v["status"] != "restricted" {
				t.Fatal(path, v)
			}
		}
		if len(asList(f.call(200, f.other, other, "", "", nil)["matches"])) != 0 {
			t.Fatal("revoked promotion")
		}
		get(handoff)
		f.call(409, x.human, handoff, "", f.tag, rebuild)
		f.call(404, x.human, op, "", "", nil)
		f.call(404, x.human, md+"/export", key, etag, export)
		x.checkContextLimits(dispatchMap(expected.(object), "current")["workItemId"].(string))
		f.changeRule(x.human, object{"action": "revoke", "versionId": rule, "reason": "withdrawn"})
		if asList(get(ctx)["versions"])[0].(object)["state"] != "blocked" {
			t.Fatal("revoked rule")
		}
		f.sql("UPDATE reports SET deleted_at=now(),revision=revision+1 WHERE id=$1", dispatchMap(snap, "expected")["ticket"].(object)["ticketId"])
		f.call(404, x.human, ctx, "", "", nil)
	}, func(f *sdlcFixture, ai object) {
		human := token()
		f.sql("INSERT INTO credentials(id,user_id,kind,digest,expires_at,organization_id,workspace_id) SELECT $1,user_id,kind,$2,expires_at,organization_id,workspace_id FROM credentials WHERE digest=$3", id(), digest(human), digest(f.dev))
		rule = f.changeRule(human, object{"action": "create", "scope": object{"layer": "stage", "nodeId": "triage"}, "mandatory": true, "markdown": "禁止外送"})
		f.changeRule(human, object{"action": "approve", "versionId": rule, "reason": "synthetic"})
		ai["ruleVersionIds"] = []any{rule}
	})
}

func (x *runFixture) checkContextLimits(parent string) {
	x.t.Helper()
	f := x.sdlcFixture
	path := f.path + "/rules"
	get := func(path string) object { return f.call(200, x.human, path, "", "", nil) }
	get(path)
	tag := f.tag
	preview := f.call(200, x.human, path+"/preview", "", tag, object{"nodeId": "triage", "change": object{"action": "create", "scope": object{"layer": "workspace"}, "mandatory": false, "markdown": "允許外送"}})
	if preview["applicable"] != false || asList(preview["conflicts"])[0].(object)["code"] != "mandatory_conflict" {
		x.t.Fatal(preview)
	}
	f.call(409, x.human, path+"/apply", "", tag, object{"previewId": preview["previewId"], "confirmed": true})
	b := defaultBudget("triage", 100)
	a := dispatchMap(b, "allocation")
	a["task"], a["reserve"] = 0, 30
	f.changeRule(x.human, object{"action": "budget", "budget": b})
	child := id()
	f.sql(`WITH added AS (
 INSERT INTO work_items(organization_id,workspace_id,id,ticket_id,workflow_version_id,current_visit_id,display_key,title,priority,processor,state,waiting_reason)
 SELECT organization_id,workspace_id,$2,ticket_id,workflow_version_id,$3,$2::uuid::text,title,priority,processor,'waiting_agent','合成' FROM work_items WHERE id=$1
 RETURNING *)
 INSERT INTO stage_visits(organization_id,workspace_id,id,work_item_id,workflow_version_id,node_id,sequence)
 SELECT organization_id,workspace_id,current_visit_id,id,workflow_version_id,'triage',1 FROM added`, parent, child, id())
	claimPath := f.path + "/work-items/" + child + "/claim"
	claim := get(claimPath)
	if !slices.Contains(stringList(claim["contextBlockers"]), "required_overflow") {
		x.t.Fatal(claim)
	}
	manual := f.call(200, x.human, claimPath, "", f.tag, object{"synthetic": true, "expected": claim["context"], "mode": "manual", "instanceId": x.reservation["instanceId"], "key": x.reservation["key"]})
	if dispatchMap(manual, "decision")["state"] != "manual" {
		x.t.Fatal("overflow not escalated")
	}
	var assisted bool
	if err := f.owner.QueryRow(x.t.Context(), "SELECT EXISTS(SELECT FROM decisions WHERE work_item_id=$1 AND state='pending') AND NOT EXISTS(SELECT FROM dispatch_runs WHERE work_item_id=$1)", child).Scan(&assisted); err != nil || !assisted {
		x.t.Fatal("unexpected hold", err)
	}
}

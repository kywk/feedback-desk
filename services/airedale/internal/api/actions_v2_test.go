package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestActionsV2Postgres(t *testing.T) {
	f := newSDLCFixture(t)
	call := func(want int, auth, path, key, match string, body object) object {
		t.Helper()
		method := "GET"
		var buf bytes.Buffer
		if body != nil {
			method = "POST"
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, "/api/v2"+path, &buf)
		r.Header.Set("Authorization", "Bearer "+auth)
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		f.tag = w.Header().Get("ETag")
		var out object
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	lookup := f.path + "/operation-receipt-lookup"
	verify := func(auth, op, target, key string, result object) {
		t.Helper()
		before := f.counts()
		intent := object{"operation": op, "targetId": target, "idempotencyKey": key}
		got := call(200, auth, lookup, "", "", intent)
		receipt := result["receipt"].(object)
		if len(got) != 3 || got["operationId"] != receipt["operationId"] || got["receiptId"] != receipt["receiptId"] || got["state"] != "recorded" {
			t.Fatal("wrong receipt projection")
		}
		read := call(200, auth, f.path+"/operations/"+got["operationId"].(string), "", "", nil)
		if read["receiptId"] != got["receiptId"] || read["resourceId"] == nil || f.tag == "" {
			t.Fatal("operation read lost receipt identity")
		}
		call(400, auth, lookup, key, "", intent)
		call(400, auth, lookup, "", `"stale"`, intent)
		call(403, f.other, lookup, "", "", intent)
		intent["idempotencyKey"] = "unknown"
		call(404, auth, lookup, "", "", intent)
		if f.counts() != before {
			t.Fatal("lookup changed ledger")
		}
	}

	card := f.add("Duke manual")
	v := call(200, f.dev, card, "", "", nil)
	tag := f.tag
	item := v["current"].(object)["workItemId"].(string)
	path := card + "/actions"
	body := object{"ticket": v["ticket"], "expected": v["current"], "action": "submit", "result": object{"summary": "人工成果", "evidenceIds": []string{}}, "includeThread": true}
	call(428, f.dev, path, "submit", "", body)
	call(403, f.viewer, path, "submit", tag, body)
	call(412, f.dev, path, "submit", `"stale"`, body)
	ref := object{"annotationId": id(), "artifactId": id(), "revision": 1, "artifactRevision": 1}
	body["feedbackRefs"] = []object{ref, ref}
	call(400, f.dev, path, "submit", tag, body)
	delete(body, "feedbackRefs")
	result := call(200, f.dev, path, "submit", tag, body)
	if result["thread"].(object)["visitId"] != v["current"].(object)["visit"].(object)["visitId"] {
		t.Fatal("wrong thread visit")
	}
	before := f.counts()
	replay := call(200, f.dev, path, "submit", tag, body)
	if hash(replay["receipt"]) != hash(result["receipt"]) || before != f.counts() {
		t.Fatal("action replay")
	}
	body["includeThread"] = false
	call(409, f.dev, path, "submit", tag, body)
	call(412, f.dev, path, "new", tag, body)
	verify(f.dev, "actOnWorkItemV2", item, "submit", result)
	var bound int
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM action_dispatch_inputs WHERE operation_id=$1 AND work_item_id=$2 AND feedback_set_id IS NULL`, result["receipt"].(object)["operationId"], item).Scan(&bound); err != nil || bound != 1 {
		t.Fatalf("dispatch binding: %d %v", bound, err)
	}

	// Select a real annotation on the captured result. A stale reference
	// rolls back the receipt, so the original key is still available.
	version := asList(result["item"].(object)["detail"].(object)["results"])[0].(object)["version"].(object)
	artifact := version["resultId"].(string)
	resource := card + "/artifacts/" + artifact + "/versions/1"
	call(200, f.dev, resource, "", "", nil)
	visit := v["current"].(object)["visit"].(object)["visitId"]
	note := call(201, f.dev, resource+"/annotations", "note", f.tag, object{"visitId": visit, "anchor": object{"kind": "global"}, "body": "確認測試結果"})
	verify(f.dev, "createAnnotation", artifact, "note", note)
	v = call(200, f.dev, card, "", "", nil)
	tag = f.tag
	ref = object{"annotationId": note["annotationId"], "revision": 2, "artifactId": artifact, "artifactRevision": 1}
	answer := object{"action": "answer", "answer": "已確認", "ticket": v["ticket"], "expected": v["current"], "feedbackRefs": []object{ref}}
	before = f.counts()
	call(409, f.dev, path, "answer", tag, answer)
	if f.counts() != before {
		t.Fatal("stale feedback left a receipt")
	}
	ref["revision"] = 1
	answered := call(200, f.dev, path, "answer", tag, answer)
	set := answered["feedbackSet"].(object)
	if set["operationId"] != answered["receipt"].(object)["operationId"] || set["visitId"] != visit || hash(set["feedbackRefs"]) != hash(answer["feedbackRefs"]) {
		t.Fatal("wrong frozen selection")
	}
	replay = call(200, f.dev, path, "answer", tag, answer)
	if hash(replay["receipt"]) != hash(answered["receipt"]) {
		t.Fatal("feedback replay")
	}
	if err := f.owner.QueryRow(t.Context(), `SELECT count(*) FROM action_dispatch_inputs a JOIN review_feedback_sets s
 ON s.operation_id=a.operation_id AND s.id=a.feedback_set_id
 WHERE a.operation_id=$1 AND a.work_item_id=$2 AND s.id=$3`, set["operationId"], item, set["feedbackSetId"]).Scan(&bound); err != nil || bound != 1 {
		t.Fatalf("feedback binding: %d %v", bound, err)
	}

	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,w.organization_id,w.workspace_id,w.id,'reviewer'
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.login IN ('viewer','reporter') AND w.workspace_id=$1`, f.ws)
	submitted := f.submit(f.approvalCard("quorum"))
	decision := pendingRef(submitted)["decisionId"].(string)
	detail := f.path + "/decisions/" + decision
	d := call(200, f.viewer, detail, "", "", nil)
	tag = f.tag
	ballot := object{"expected": d["binding"], "reason": "證據齊全", "vote": "approve"}
	votes := detail + "/votes"
	call(403, f.dev, votes, "vote", tag, ballot)
	vote := call(200, f.viewer, votes, "vote", tag, ballot)
	before = f.counts()
	replay = call(200, f.viewer, votes, "vote", tag, ballot)
	if hash(replay["receipt"]) != hash(vote["receipt"]) || before != f.counts() {
		t.Fatal("vote replay")
	}
	verify(f.viewer, "voteDecisionV2", decision, "vote", vote)
	call(404, f.reporter, lookup, "", "", object{"operation": "voteDecisionV2", "targetId": decision, "idempotencyKey": "vote"})
	call(412, f.viewer, votes, "old", tag, ballot)
	ballot["expected"] = call(200, f.viewer, detail, "", "", nil)["binding"]
	call(409, f.viewer, votes, "duplicate", f.tag, ballot)
}

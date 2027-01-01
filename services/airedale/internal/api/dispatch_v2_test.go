package api

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDispatchV2Postgres(t *testing.T) {
	dispatchFixture(t, 3600, func(f *sdlcFixture, prior object) {
		// Free the single fixture slot through the existing stop protocol.
		x := monitorFixture(f, prior)
		old := dispatchMap(f.call(200, x.human, x.path, "", "", nil), "run")
		f.call(200, x.human, x.path+"/actions", "", f.tag, object{"synthetic": true, "expected": old["context"], "action": "stop", "attemptId": prior["attemptId"]})
		cleanup := func(query any) object {
			return object{"kind": "cleanup", "queryId": query, "stopReceiptId": id(), "releaseReceiptId": id(), "reconciliationId": id()}
		}
		stop := cleanup(x.query("cleanup"))
		x.attest(stop, object{})
		x.send(stop)

		create := func() string {
			t.Helper()
			tid := f.call(202, f.dev, f.path+"/tickets", "", "", object{"summary": "Synthetic A5", "description": "Dispatch"})["ticketId"]
			var item string
			if err := f.owner.QueryRow(t.Context(), "SELECT id FROM work_items WHERE ticket_id=$1", tid).Scan(&item); err != nil {
				t.Fatal(err)
			}
			return f.path + "/work-items/" + item
		}
		call := func(want int, auth, path, key, match string, body object) object {
			t.Helper()
			method := "GET"
			var b bytes.Buffer
			if body != nil {
				method = "POST"
				if err := json.NewEncoder(&b).Encode(body); err != nil {
					t.Fatal(err)
				}
			}
			req := httptest.NewRequest(method, "/api/v2"+path, &b)
			req.Header.Set("Authorization", "Bearer "+auth)
			if body != nil {
				if key == "" {
					key = id()
				}
				req.Header.Set("Idempotency-Key", key)
			}
			if match != "" {
				req.Header.Set("If-Match", match)
			}
			w := httptest.NewRecorder()
			f.h.ServeHTTP(w, req)
			if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s %s got %d want %d %s", method, path, w.Code, want, w.Body)
			}
			f.tag = w.Header().Get("ETag")
			var out object
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			return out
		}
		get := func(path string) object { t.Helper(); return call(200, f.dev, path, "", "", nil) }
		reserve := func(path string, operation any) (object, object) {
			t.Helper()
			view := get(path)
			body := object{"synthetic": true, "expected": view["context"], "mode": "pull", "key": prior["key"], "instanceId": prior["instanceId"]}
			tag, key := f.tag, id()
			call(428, f.dev, path, "", "", body)
			call(412, f.dev, path, "", `"stale"`, body)
			first := call(200, f.dev, path, key, tag, body)
			if first["leaseId"] == nil || hash(first) != hash(call(200, f.dev, path, key, tag, body)) {
				t.Fatal("claim replay", first)
			}
			call(409, f.dev, path, "", tag, body)
			r := dispatchMap(dispatchMap(first, "decision"), "reservation")
			in := dispatchMap(first, "dispatchInput")
			if operation == nil {
				operation = dispatchMap(first, "receipt")["operationId"]
			}
			if in["attemptId"] != r["attemptId"] || in["feedbackSetId"] == nil || in["operationId"] != operation {
				t.Fatal(first)
			}
			a := object{"attemptId": r["attemptId"], "reservationId": r["reservationId"], "key": r["key"], "instanceId": r["instanceId"], "state": "sent_unknown"}
			return r, object{"synthetic": true, "expected": view["context"], "dispatchInput": in, "leaseId": first["leaseId"], "acceptance": a}
		}
		card := create()
		act := func(action string) object {
			t.Helper()
			v := get(card)
			return dispatchMap(call(200, f.dev, card+"/actions", "", f.tag, object{
				"action": action, "reason": "合成派工", "ticket": v["ticket"], "expected": v["current"],
			}), "receipt")
		}
		paused := act("pause")
		resumed := act("resume")
		path := card + "/claim"
		call(403, f.viewer, path, "", "", nil)
		r, accept := reserve(path, resumed["operationId"])
		x.reservation = r
		run := f.path + "/runs/" + r["runId"].(string)
		input := dispatchMap(accept, "dispatchInput")
		follow := func(receipt object) object {
			t.Helper()
			return call(200, x.human, f.path+"/operations/"+receipt["operationId"].(string)+"/follow-up", "", "", nil)
		}
		checkRoute := func(state string, acceptance, version any) {
			t.Helper()
			got := follow(resumed)
			if got["receiptId"] != resumed["receiptId"] || got["inputRevision"] != input["inputRevision"] ||
				got["runId"] != r["runId"] || got["attemptId"] != r["attemptId"] || got["feedbackSetId"] != input["feedbackSetId"] ||
				got["routeState"] != state || got["acceptanceReceiptId"] != acceptance || hash(got["resultVersion"]) != hash(version) {
				t.Fatalf("follow-up want %s, got %v", state, got)
			}
		}
		checkRoute("queued", nil, nil)
		report := func(d, s object) object {
			b := x.body(d, s)
			b["dispatchInput"] = input
			return b
		}
		beat := object{"kind": "heartbeat"}
		if call(200, x.human, path, "", "", nil)["leaseId"] != nil {
			t.Fatal("lease leaked")
		}
		call(403, x.human, path+"/acceptance", "", f.tag, accept)
		get(path)
		call(200, f.dev, path+"/acceptance", "", f.tag, accept)
		checkRoute("held", nil, nil)
		d := get(run)
		if dispatchMap(d, "run")["state"] != "sent_unknown" {
			t.Fatal(d)
		}
		call(409, f.dev, run+"/events", "", f.tag, report(d, beat))
		a := dispatchMap(accept, "acceptance")
		a["state"], a["externalWorkId"], a["acceptanceVersion"] = "accepted", id(), 1
		a["acceptanceReceiptId"], a["evidenceId"], a["acceptedInput"] = id(), id(), input
		get(path)
		tag, key := f.tag, id()
		call(409, f.dev, path+"/acceptance", "", tag, accept)
		f.sql(`INSERT INTO dispatch_evidence SELECT organization_id,workspace_id,$2,id,reservation,$3,$4,'{}' FROM dispatch_runs WHERE id=$1`, r["runId"], a["evidenceId"], a, object{"kind": "acceptance", "leaseId": accept["leaseId"]})
		wrong := maps.Clone(accept)
		wrong["leaseId"] = id()
		call(409, f.dev, path+"/acceptance", "", tag, wrong)
		wrong = maps.Clone(input)
		wrong["feedbackSetId"] = id()
		a["acceptedInput"] = wrong
		call(409, f.dev, path+"/acceptance", "", tag, accept)
		a["acceptedInput"] = input
		first := call(200, f.dev, path+"/acceptance", key, tag, accept)
		if hash(first) != hash(call(200, f.dev, path+"/acceptance", key, tag, accept)) {
			t.Fatal("acceptance replay")
		}
		checkRoute("accepted", a["acceptanceReceiptId"], nil)
		get(run + "/context")
		get(run + "/handoff")
		if call(200, x.human, run, "", "", nil)["leaseId"] != nil {
			t.Fatal("lease leaked")
		}
		d = get(run)
		if d["leaseId"] != accept["leaseId"] || hash(dispatchMap(d, "run")["dispatchInput"]) != hash(input) {
			t.Fatal(d)
		}
		b := report(d, beat)
		tag = f.tag
		b["dispatchInput"] = wrong
		call(409, f.dev, run+"/events", "", tag, b)
		b["dispatchInput"] = input
		call(403, x.human, run+"/events", "", tag, b)
		eventKey := id()
		recorded := call(200, f.dev, run+"/events", eventKey, tag, b)
		if hash(recorded) != hash(call(200, f.dev, run+"/events", eventKey, tag, b)) {
			t.Fatal("heartbeat replay")
		}
		call(409, f.dev, run+"/events", "", tag, b)
		d = get(run)
		tag = f.tag
		result := object{"kind": "result", "result": "COMPLETED", "reasonId": id(), "receiptId": id(), "evidenceId": id(), "acceptanceReceiptId": a["acceptanceReceiptId"]}
		call(400, f.dev, run+"/events", "", tag, report(d, result))
		version := object{"resultId": id(), "revision": 1}
		result["resultVersion"] = version
		call(409, f.dev, run+"/events", "", tag, report(d, result))
		x.attest(result, object{"summary": "合成成果"})
		version["revision"] = 2
		call(409, f.dev, run+"/events", "", tag, report(d, result))
		version["revision"] = 1
		result["acceptanceReceiptId"] = id()
		call(409, f.dev, run+"/events", "", tag, report(d, result))
		result["acceptanceReceiptId"] = a["acceptanceReceiptId"]
		if dispatchMap(call(200, f.dev, run+"/events", "", tag, report(d, result)), "run")["state"] != "pending" {
			t.Fatal("expected cleanup")
		}
		checkRoute("held", a["acceptanceReceiptId"], nil)
		d = get(run)
		var query any
		for _, v := range asList(d["events"]) {
			e := v.(object)
			if e["kind"] == "cleanup_requested" {
				query = e["queryId"]
			}
		}
		stop = cleanup(query)
		x.now = x.now.Add(121 * time.Second)
		x.attest(stop, object{})
		if dispatchMap(call(200, f.dev, run+"/events", "", f.tag, report(d, stop)), "run")["state"] != "released" {
			t.Fatal("release")
		}
		current := dispatchMap(dispatchMap(accept, "expected"), "current")
		var saved object
		if err := f.owner.QueryRow(t.Context(), `SELECT manual_detail#>'{results,0,version}' FROM work_items WHERE id=$1`, current["workItemId"]).Scan(&saved); err != nil || hash(saved) != hash(version) {
			t.Fatal("result version", saved, err)
		}
		checkRoute("result_ready", a["acceptanceReceiptId"], version)
		if got := follow(paused); got["routeState"] != "recorded" || got["runId"] != nil || got["acceptanceReceiptId"] != nil || got["resultVersion"] != nil {
			t.Fatal("unrelated operation inherited dispatch", got)
		}
		visit := dispatchMap(current, "visit")["visitId"].(string)
		items := asList(call(200, x.human, card+"/artifacts?visitId="+visit, "", "", nil)["items"])
		if len(items) != 1 || hash(items[0].(object)["resultVersion"]) != hash(version) {
			t.Fatal("review artifact", items)
		}
		// A human reread must not advertise a result that has since been invalidated.
		f.sql(`UPDATE work_items SET manual_detail=jsonb_set(manual_detail,'{results,0,valid}','false') WHERE id=$1`, current["workItemId"])
		checkRoute("held", a["acceptanceReceiptId"], nil)
		path = create() + "/claim"
		_, accept = reserve(path, nil)
		get(path)
		x.now = x.now.Add(121 * time.Second)
		call(409, f.dev, path+"/acceptance", "", f.tag, accept)
	})
}

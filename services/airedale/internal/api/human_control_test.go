package api

import (
	"slices"
	"testing"
)

// Reuse the synthetic PM route from testPMDrafts. No worker or external call.
func testHumanControl(t *testing.T, ws, devID, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	ticket := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "direction", "description": "synthetic"})
	path := ws + "/tickets/" + ticket["ticketId"].(string)
	get := func() object { t.Helper(); return call(200, "GET", path, team, "", "", nil) }
	act := func(want int, body object) object {
		t.Helper()
		get()
		return call(want, "POST", path+"/actions", team, "", *tag, body)
	}
	task := func() any {
		t.Helper()
		var queued any
		for _, item := range get()["tasks"].([]any) {
			row := item.(object)
			if row["state"] == "reconciling" {
				t.Fatal("unclaimed task awaiting reconciliation")
			}
			if row["state"] == "queued" {
				if queued != nil {
					t.Fatal("duplicate dispatch")
				}
				queued = row["taskId"]
			}
		}
		if queued == nil {
			t.Fatal("missing dispatch")
		}
		return queued
	}
	// The PM risk fixtures are committed but not yet acknowledged.
	handoffs := call(200, "GET", ws+"/tickets?keyword=risk&control=awaiting_human&awaitingHuman=true", team, "", "", nil)["items"].([]any)
	if len(handoffs) == 0 {
		t.Fatal("missing PM handoff")
	}
	original := path
	path = ws + "/tickets/" + handoffs[0].(object)["ticketId"].(string)
	direction := object{"action": "guide", "body": "檢查影響範圍"}
	act(409, direction)
	act(202, object{"action": "reconcile"})
	if !slices.Contains(get()["allowedActions"].([]any), any("guide")) {
		t.Fatal("verified PM handoff cannot be guided")
	}
	if act(202, direction)["resourceId"] != task() {
		t.Fatal("PM handoff not reassessed")
	}
	path = original
	first := task()
	stale := *tag
	assigned := act(202, object{"action": "assign", "assigneeId": devID})
	if assigned["sourceRevision"] != ticket["sourceRevision"] || task() != first {
		t.Fatal("assignment fenced work")
	}
	guide := object{"action": "guide", "body": "檢查權限"}
	call(412, "POST", path+"/actions", team, "", stale, guide)
	guided := act(202, guide)
	if guided["inputRevision"] != "i2" || guided["resourceId"] == first || guided["resourceId"] != task() {
		t.Fatal("guide did not replace queued input")
	}
	call(403, "GET", path+"/handoffs", reporter, "", "", nil)
	if notes := call(200, "GET", path+"/handoffs", team, "", "", nil)["items"].([]any); len(notes) != 1 || notes[0].(object)["body"] != guide["body"] {
		t.Fatal("private direction")
	}
	act(202, object{"action": "pause"})
	act(409, guide)
	resume := object{"action": "return_ai"}
	if !slices.Contains(get()["allowedActions"].([]any), any("return_ai")) {
		t.Fatal("paused unclaimed task blocked return")
	}
	key, match := id(), *tag
	returned := call(202, "POST", path+"/actions", team, key, match, resume)
	if returned["control"] != "active" || returned["resourceId"] != task() || returned["resourceId"] == guided["resourceId"] || call(202, "POST", path+"/actions", team, key, match, resume)["operationId"] != returned["operationId"] {
		t.Fatal("resume or replay")
	}
	call(200, "GET", path, reporter, "", "", nil)
	call(202, "POST", path+"/acceptance", reporter, "", *tag, object{"outcome": "help"})
	act(409, resume)
	act(409, guide)
	act(202, object{"action": "takeover"})
	call(200, "GET", path, reporter, "", "", nil)
	call(202, "POST", path+"/supplements", reporter, "", *tag, object{"body": "new evidence"})
	latest := act(202, resume)
	if latest["inputRevision"] != "i3" || latest["resourceId"] != task() {
		t.Fatal("stale input on handback")
	}
}

package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// Called from the synthetic resolution ledger fixture, before A's invitation.
// Return the independent B check to run after A has stopped.
func testCases(t *testing.T, q *request, fixture func(func()), ws, reporter, team, a, plan string, tag *string, call func(int, string, string, string, string, string, object) object) func() {
	t.Helper()
	b := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "peer", "description": "private peer", "steps": "test"})["ticketId"].(string)
	path := ws + "/tickets/" + b
	get := func(path string) object { t.Helper(); return call(200, "GET", path, team, "", "", nil) }
	read := func() object { t.Helper(); return get(path + "/resolution") }
	list := ws + "/cases"
	link := path + "/case-links"
	body := object{"ticketIds": []string{a, b}, "reason": "restricted reason"}
	call(403, "POST", list, reporter, "", "", body)
	call(400, "POST", list, team, "", "", object{"ticketIds": []string{a, a}, "reason": "duplicate"})
	call(404, "POST", list, team, "", "", object{"ticketIds": []string{a, id()}, "reason": "missing"})
	read()
	stale := *tag
	key := id()
	receipt := call(202, "POST", list, team, key, "", body)
	cid := receipt["resourceId"].(string)
	if call(202, "POST", list, team, key, "", body)["resourceId"] != cid {
		t.Fatal("duplicate case")
	}
	operation := ws + "/operations/" + receipt["operationId"].(string)
	get(operation)
	if len(read()["deliveries"].([]any)) != 0 {
		t.Fatal("shared pending plan")
	}
	release := object{"action": "release", "caseId": cid}
	call(412, "POST", link, team, "", stale, release)
	read()
	old, k := *tag, id()
	op := call(202, "POST", link, team, k, old, release)
	if call(202, "POST", link, team, k, old, release)["operationId"] != op["operationId"] {
		t.Fatal("release replay")
	}
	get(ws + "/operations/" + op["operationId"].(string))
	if len(read()["cases"].([]any)) != 0 {
		t.Fatal("released link")
	}
	call(202, "POST", link, team, "", *tag, object{"action": "confirm", "caseId": cid})
	fixture(func() {
		q.exec(`UPDATE repair_plans SET state='approved',reviewer_id=o.actor_ref::uuid,receipt_id=o.id,reason='synthetic',decided_at=clock_timestamp()
 FROM operation_receipts o WHERE repair_plans.id=$1 AND o.id=$2`, plan, receipt["receiptId"])
	})
	v := read()
	deliveries := v["deliveries"].([]any)
	if len(deliveries) != 1 || deliveries[0].(object)["planId"] != plan || len(v["checks"].([]any)) != 0 {
		t.Fatal("shared delivery or isolated verification")
	}
	call(409, "POST", path+"/verifications", team, "", *tag, object{"mode": "inspect", "planId": plan, "environmentId": id()})
	read()
	call(202, "POST", link, team, "", *tag, object{"action": "create", "title": "restricted title"})
	page := get(list + "?limit=1")
	get(list + "?limit=1&cursor=" + page["nextCursor"].(string))
	return func() {
		v := read()
		if len(v["deliveries"].([]any)) != 0 || len(v["checks"].([]any)) != 0 || v["inputRevision"] != "i1" {
			t.Fatal("stop or verification crossed tickets")
		}
		fixture(func() {
			var independent bool
			check(q.row(`SELECT status='open' AND completed_at IS NULL AND confirmation_started_at IS NULL
 AND NOT EXISTS(SELECT FROM repair_invitations WHERE ticket_id=$1) FROM reports WHERE id=$1`, b).Scan(&independent))
			require(independent, 409)
			q.exec("UPDATE reports SET deleted_at=clock_timestamp(),revision=revision+1 WHERE id=$1", a)
		})
		for _, result := range []object{read(), get(list)} {
			raw, _ := json.Marshal(result)
			for _, hidden := range []string{a, plan, "restricted", "private peer"} {
				if strings.Contains(string(raw), hidden) {
					t.Fatal("case leaked hidden evidence")
				}
			}
		}
		call(404, "GET", operation, team, "", "", nil)
		call(404, "POST", list, team, key, "", body)
	}
}

func TestCaseInput(t *testing.T) {
	a, b := id(), id()
	if got := caseTickets(object{"ticketIds": []string{a, b}, "reason": "synthetic"}); len(got) != 2 || got[0] >= got[1] {
		t.Fatal("expected ordered locks")
	}
	for _, ids := range [][]string{{a}, {a, strings.ToUpper(a)}, {a, "invalid"}} {
		func() {
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != 400 {
					t.Fatal("accepted invalid ticket ids")
				}
			}()
			caseTickets(object{"ticketIds": ids, "reason": "synthetic"})
		}()
	}
}

package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func (f *sdlcFixture) add(title string) string {
	parent := f.path + "/tickets/" + f.tid
	f.ticket = f.parent(f.dev, parent)
	return f.card(f.call(201, f.dev, parent+"/work-items", "", f.tag, f.create(title)))
}

func (f *sdlcFixture) submit(card string) object {
	v := f.call(200, f.dev, card, "", "", nil)
	f.call(200, f.dev, card+"/actions", "", f.tag, object{"action": "submit", "ticket": v["ticket"], "expected": v["current"], "result": object{"summary": "完成", "tests": "通過"}})
	return f.call(200, f.dev, card, "", "", nil)
}

func (f *sdlcFixture) board(auth, query string, want int) {
	f.t.Helper()
	board := f.call(200, auth, f.path+"/board"+query, "", "", nil)
	columns := board["columns"].([]any)
	if len(columns) != 1 {
		f.t.Fatal("missing manual column")
	}
	c := columns[0].(object)
	cards := c["cards"].([]any)
	if c["processorName"] != "developer" || c["count"] != float64(want) || len(cards) != want {
		f.t.Fatalf("board %s got %v", query, c)
	}
	for _, raw := range cards {
		card := raw.(object)
		if card["detail"] != nil || card["summary"] == nil || card["warnings"] == nil || card["nextStep"] == nil {
			f.t.Fatal("card projection")
		}
	}
}

func (f *sdlcFixture) manualActions() {
	card := f.add("Manual")
	f.board(f.dev, "?filter=mine&search=MANUAL", 1)
	f.board(f.viewer, "?filter=mine&search=manual", 0)
	f.board(f.viewer, "?search=manual", 1)
	f.call(403, f.reporter, f.path+"/board", "", "", nil)
	f.call(400, f.dev, f.path+"/board?filter=unknown", "", "", nil)
	f.call(400, f.dev, f.path+"/board?search="+strings.Repeat("x", 201), "", "", nil)
	act := func(action string) object {
		v := f.call(200, f.dev, card, "", "", nil)
		body := object{"ticket": v["ticket"], "expected": v["current"], "action": action}
		key := "reason"
		if action == "answer" {
			key = "answer"
		}
		body[key] = "人工查核"
		return f.call(200, f.dev, card+"/actions", "", f.tag, body)["item"].(object)
	}
	if act("pause")["state"] != "paused" {
		f.t.Fatal("pause")
	}
	f.board(f.dev, "?filter=exception&search=manual", 1)
	if act("resume")["state"] != "waiting_human" || act("takeover")["assignee"] != f.user || act("answer")["state"] != "human_running" {
		f.t.Fatal("manual control")
	}
	v := f.call(200, f.dev, card, "", "", nil)
	tag := f.tag
	result := object{"summary": "第一版"}
	body := object{"ticket": v["ticket"], "expected": v["current"], "action": "submit", "result": result}
	path := card + "/actions"
	f.call(428, f.dev, path, "", "", body)
	f.call(403, f.viewer, path, "", tag, body)
	result["publish"] = true
	f.call(400, f.dev, path, "", tag, body)
	delete(result, "publish")
	result["evidenceIds"] = []string{id()}
	f.call(404, f.dev, path, "", tag, body)
	delete(result, "evidenceIds")
	before := f.counts()
	f.sql("CREATE TRIGGER interrupt BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION break_event()")
	f.call(503, f.dev, path, "submit", tag, body)
	f.sql("DROP TRIGGER interrupt ON outbox_events")
	if f.counts() != before || hash(f.call(200, f.dev, card, "", "", nil)) != hash(v) {
		f.t.Fatal("partial submit")
	}
	saved := f.call(200, f.dev, path, "submit", tag, body)
	f.checkOperation(saved, "actOnWorkItem")
	if hash(saved) != hash(f.call(200, f.dev, path, "submit", tag, body)) {
		f.t.Fatal("action replay")
	}
	f.call(412, f.dev, path, "other", tag, body)
	result["summary"] = "changed"
	f.call(409, f.dev, path, "submit", tag, body)
	view := f.submit(card)
	detail := view["detail"].(object)
	results := detail["results"].([]any)
	if len(results) != 2 || len(detail["runs"].([]any)) != 2 || len(detail["decisions"].([]any)) != 4 {
		f.t.Fatal("missing history")
	}
	first, last := results[0].(object), results[1].(object)
	if first["valid"] != false || last["valid"] != true || first["version"].(object)["resultId"] != last["version"].(object)["resultId"] || last["version"].(object)["revision"] != float64(2) || last["authorId"] != f.user {
		f.t.Fatal("version history")
	}
	if f.call(200, f.viewer, card, "", "", nil)["detail"] != nil {
		f.t.Fatal("viewer evidence")
	}
	f.board(f.dev, "?search=manual", 1)
	if act("terminate")["state"] != "failed" {
		f.t.Fatal("terminate")
	}
}

func TestSDLCDeliveryDecode(t *testing.T) {
	d := json.NewDecoder(strings.NewReader(`{"delivery":{"results":[{"revision":2}],"publicResults":[{"version":{"revision":2}}],"confirmed":true}}`))
	body := readObject(d, 0, false)
	fields(body, "delivery", "")
	delivery := body["delivery"].(object)
	if delivery["results"].([]object)[0]["revision"] != int64(2) || delivery["publicResults"].([]object)[0]["version"].(object)["revision"] != int64(2) {
		t.Fatal("result revisions")
	}
}

// Only the running attempt and verifier receipts are synthetic. The API must
// never accept a human's reason as proof that the worker released its lease.
func (f *sdlcFixture) itemStop() {
	card := f.add("Running")
	item := f.call(200, f.dev, card, "", "", nil)["current"].(object)["workItemId"]
	attempt := f.runningAttempt(item)
	act := func(action string, want int) object {
		v := f.call(200, f.dev, card, "", "", nil)
		return f.call(want, f.dev, card+"/actions", "", f.tag, object{"action": action, "reason": "查核", "ticket": v["ticket"], "expected": v["current"]})
	}
	stopping := act("pause", 200)["item"].(object)
	if stopping["state"] != "stopping" || hash(stopping["allowedActions"]) != hash([]string{"reconcile"}) {
		f.t.Fatal("missing stop fence")
	}
	act("resume", 409)
	if act("reconcile", 200)["item"].(object)["state"] != "stopping" {
		f.t.Fatal("unverified release")
	}
	for _, action := range []string{"reconcile", "stop", "release"} {
		f.sql(`INSERT INTO operation_receipts(id,organization_id,workspace_id,actor_ref,operation_id,operation_key,action,target_ref,request_digest,state,checked_at,external_ref,result)
 SELECT $1,organization_id,workspace_id,'worker',$1,$2,$2,id::text,'synthetic','recorded',now(),$2,'{"proofRef":"verified","stopRef":"stop","releaseRef":"release","status":"cancelled"}'
 FROM task_attempts WHERE id=$3`, id(), action, attempt)
	}
	if act("reconcile", 200)["item"].(object)["state"] != "paused" {
		f.t.Fatal("missing verified pause")
	}
}

func (f *sdlcFixture) checkTicketCards(want int) {
	f.t.Helper()
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+f.dev)
	r.SetPathValue("ticketId", f.tid)
	q := &request{r: r, ws: f.ws, ctx: f.t.Context(), op: "readTicket"}
	err := transaction(q, f.app, func() {
		q.authorize("tickets:read")
		q.etag, q.output = "parent", object{"before": true}
		cards := q.ticketCards(f.tid)
		if len(cards) != want || q.etag != "parent" || hash(q.output) != hash(object{"before": true}) {
			f.t.Fatal("ticket projection mutated its parent or included a hidden card")
		}
		for _, card := range cards {
			if card["detail"] != nil {
				f.t.Fatal("detail on ticket")
			}
		}
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *sdlcFixture) runningAttempt(item any) string {
	task, attempt := id(), id()
	f.sql("UPDATE work_items SET processor='ai',state='agent_running',control_version=control_version+1 WHERE id=$1", item)
	f.sql(`INSERT INTO tasks(organization_id,workspace_id,id,ticket_id,work_item_id,visit_id,subtask_key,
 item_input_revision,item_control_version,round,input_revision,source_revision,control_version,binding_version,stage,target)
 SELECT i.organization_id,i.workspace_id,$1,t.id,i.id,i.current_visit_id,'qa',i.input_revision,i.control_version,t.round,
 t.input_revision,t.source_revision,t.control_version,b.row_version,'qa','synthetic'
 FROM work_items i JOIN tickets t ON t.id=i.ticket_id JOIN source_refs s ON s.id=t.source_ref_id
 JOIN source_bindings b ON b.id=s.binding_id WHERE i.id=$2`, task, item)
	f.sql(`INSERT INTO task_attempts(organization_id,workspace_id,id,task_id,attempt,source_revision,control_version,binding_version,holder_ref,lease_until)
 SELECT organization_id,workspace_id,$1,id,1,source_revision,control_version,binding_version,'synthetic',now()+interval '1 minute' FROM tasks WHERE id=$2`, attempt, task)
	f.sql("UPDATE task_attempts SET phase='running',execution_ref='synthetic',started_at=now() WHERE id=$1", attempt)
	return attempt
}

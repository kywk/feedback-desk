package api

import (
	"testing"
	"time"
)

func (f *sdlcFixture) duties(auth, query string) []object {
	f.t.Helper()
	out := f.call(200, auth, f.path+"/board?filter=requires_me&include=responsibility"+query, "", "", nil)
	var rows []object
	for _, raw := range asList(out["columns"]) {
		column := raw.(object)
		cards := asList(column["cards"])
		if int(amount(column, "count")) != len(cards) {
			f.t.Fatal("filtered count")
		}
		for _, raw := range cards {
			card := raw.(object)
			if card["workspaceId"] != f.ws || card["responsibility"] == nil {
				f.t.Fatal("wrong scope")
			}
			rows = append(rows, card)
		}
	}
	return rows
}

func TestBoardResponsibilityPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	for _, bad := range []string{"", "health,health", "alerts", "responsibility,", "responsibility,responsibility", "responsibility&include=responsibility"} {
		f.call(400, f.dev, f.path+"/board?include="+bad, "", "", nil)
	}
	f.board(f.dev, "?filter=mine", 1)
	if len(f.duties(f.dev, "")) != 0 {
		t.Fatal("takeover")
	}
	f.call(403, f.reporter, f.path+"/board?include=responsibility", "", "", nil)
	f.call(403, f.other, f.path+"/board?filter=requires_me", "", "", nil)
	create := func(title string, deps ...string) string {
		parent := f.path + "/tickets/" + f.tid
		f.ticket = f.parent(f.dev, parent)
		body := f.create(title)
		body["assigneeId"] = f.user
		if len(deps) > 0 {
			body["dependencies"].(object)["itemIds"] = deps
		}
		return f.call(201, f.dev, parent+"/work-items", "", f.tag, body)["item"].(object)["current"].(object)["workItemId"].(string)
	}
	a := create("alpha")
	b := create("beta")
	c := create("gamma", a)
	if rows := f.duties(f.dev, ""); len(rows) != 2 || rows[0]["title"] != "alpha" || rows[0]["responsibility"].(object)["kind"] != "execute" || rows[0]["responsibility"].(object)["waitingSince"] == nil {
		t.Fatal(rows)
	}
	f.board(f.dev, "?filter=mine&include=responsibility", 3)
	all := f.call(200, f.dev, f.path+"/board?include=responsibility", "", "", nil)
	tag := f.tag
	cards := asList(asList(all["columns"])[0].(object)["cards"])
	if len(cards) != 4 || cards[0].(object)["responsibility"] != nil || cards[1].(object)["responsibility"] == nil {
		t.Fatal("optional projection")
	}
	f.board(f.dev, "", 4)
	if f.tag == tag || tag == "" {
		t.Fatal("projection etag")
	}
	if len(f.duties(f.viewer, "")) != 0 {
		t.Fatal("viewer")
	}
	f.sql("UPDATE work_items SET responsibility_since=NULL WHERE id=$1", a)
	if rows := f.duties(f.dev, ""); rows[1]["title"] != "alpha" || rows[1]["responsibility"].(object)["waitingSince"] != nil {
		t.Fatal(rows)
	}
	f.sql("UPDATE work_items SET priority='critical' WHERE id=$1", a)
	if rows := f.duties(f.dev, ""); rows[0]["title"] != "alpha" {
		t.Fatal(rows)
	}
	f.board(f.dev, "?filter=requires_me&search=BETA", 1)
	legacy := f.call(200, f.dev, f.path+"/board?filter=requires_me", "", "", nil)
	if asList(asList(legacy["columns"])[0].(object)["cards"])[0].(object)["responsibility"] != nil {
		t.Fatal("legacy shape")
	}
	path := f.path + "/work-items/" + a
	v := f.submit(path)
	f.call(200, f.dev, path+"/transitions", "", f.tag, completeItem(v))
	if rows := f.duties(f.dev, "&search=gamma"); len(rows) != 1 || rows[0]["responsibility"].(object)["waitingSince"] == nil {
		t.Fatal(rows)
	}
	f.sql("UPDATE work_items SET processor='ai',state='agent_running',control_version=control_version+1 WHERE id=$1", c)
	path = f.path + "/work-items/" + b
	f.decisionAct(path, 200, object{"action": "pause", "reason": "暫停"})
	if len(f.duties(f.dev, "")) != 0 {
		t.Fatal("paused or agent")
	}
	f.decisionAct(path, 200, object{"action": "resume", "reason": "繼續"})
	h := object{"background": "背景", "question": "問題", "suggestion": "建議", "options": []string{}, "evidenceIds": []string{}, "impact": "影響", "waitingItemIds": []string{}}
	f.decisionAct(path, 200, object{"action": "help", "help": h})
	if len(f.duties(f.dev, "")) != 0 {
		t.Fatal("pool")
	}
	v = f.decisionAct(path, 200, object{"action": "assign", "assignee": object{"type": "person", "id": f.user}})["item"].(object)
	ref := pendingRef(v)
	second := id()
	f.sql(`INSERT INTO decisions(organization_id,workspace_id,id,work_item_id,visit_id,opened_at,due_at,schedule,snapshot,state,assignee)
 SELECT organization_id,workspace_id,$2,work_item_id,visit_id,opened_at,due_at,schedule,jsonb_set(snapshot,'{id}',to_jsonb($2::uuid)),state,assignee FROM decisions WHERE id=$1`, ref["decisionId"], second)
	duty := func() object {
		t.Helper()
		rows := f.duties(f.dev, "")
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		return rows[0]["responsibility"].(object)
	}
	if d := duty(); d["decisionCount"] != float64(2) || d["kind"] != "direct" || d["decisionId"] != ref["decisionId"] {
		t.Fatal(d)
	}
	f.sql("UPDATE decisions SET responsibility_since=NULL WHERE id=$1", ref["decisionId"])
	if d := duty(); d["decisionId"] != second {
		t.Fatal("unknown decision ordered first")
	}
	f.sql("UPDATE decisions SET responsibility_since=NULL WHERE id=$1", second)
	if d := duty(); d["decisionId"] != min(ref["decisionId"].(string), second) || d["waitingSince"] != nil {
		t.Fatal("unstable decision tie")
	}
	v = f.call(200, f.dev, path, "", "", nil)
	if len(asList(v["detail"].(object)["pendingDecisions"])) != 2 {
		t.Fatal("lost decision")
	}
	// With two pending questions, the action union cannot grant an answer
	// for a question that belongs to somebody else.
	f.sql(`UPDATE decisions SET assignee=jsonb_build_object('type','person','id',$2::uuid) WHERE id=$1`, second, id())
	other := f.call(200, f.dev, f.path+"/decisions/"+second, "", "", nil)["summary"].(object)["ref"]
	f.decisionAct(path, 409, object{"action": "answer", "answer": "不應接受", "decision": other})
	if d := duty(); d["decisionCount"] != float64(1) {
		t.Fatal(d)
	}
	f.sql(`UPDATE decisions SET assignee=jsonb_build_object('type','person','id',$2::uuid) WHERE id=$1`, second, f.user)
	f.decisionAct(path, 200, object{"action": "answer", "answer": "一", "decision": ref})
	if d := duty(); d["decisionCount"] != float64(1) || d["decisionId"] != second {
		t.Fatal(d)
	}
	f.decisionAct(path, 200, object{"action": "assign", "assignee": object{"type": "role", "role": "developer"}})
	f.sql(`UPDATE decisions SET snapshot=jsonb_set(snapshot,'{policy,escalations}',jsonb_build_array(jsonb_build_object('target',jsonb_build_object('type','person','id',$2::uuid)))),
 schedule=jsonb_build_array(jsonb_build_object('at',now()-interval '1 hour')) WHERE id=$1`, second, f.user)
	if len(f.duties(f.dev, "")) != 0 {
		t.Fatal("reminder")
	}
	f.sql(`UPDATE decisions SET schedule=jsonb_build_array(jsonb_build_object('at',now(),'level',1)) WHERE id=$1`, second)
	if d := duty(); d["kind"] != "escalated" || d["waitingSince"] == nil {
		t.Fatal(d)
	}
	f.sql("UPDATE work_items SET control_version=control_version+1 WHERE id=$1", b)
	if len(f.duties(f.dev, "")) != 0 {
		t.Fatal("stale decision")
	}
}

func TestBoardVotesPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT overlay(gen_random_uuid()::text placing '7' from 15)::uuid,w.organization_id,w.workspace_id,w.id,'reviewer'
 FROM workspace_members w JOIN organization_members o ON o.id=w.member_id JOIN users u ON u.id=o.user_id
 WHERE u.login IN ('viewer','reporter') AND w.workspace_id=$1`, f.ws)
	// A prohibited proposer cannot fill an all-ballot. With independent
	// review, only the other voter is indispensable in a two-person any vote.
	vote := func(mode string, prohibit bool, users ...string) string {
		v := f.submit(f.approvalWith(mode, prohibit, users...))
		return f.path + "/decisions/" + pendingRef(v)["decisionId"].(string)
	}
	vote("all", true, "dev", "viewer")
	if len(f.duties(f.dev, "")) != 0 || len(f.duties(f.viewer, "")) != 0 {
		t.Fatal("unattainable approval")
	}
	independent := vote("any", false, "dev", "viewer")
	if len(f.duties(f.dev, "")) != 0 || len(f.duties(f.viewer, "")) != 1 {
		t.Fatal("independent review")
	}
	approve := func(path string) {
		detail := f.call(200, f.viewer, path, "", "", nil)
		f.call(200, f.viewer, path+"/votes", "", f.tag, object{"expected": detail["binding"], "vote": "approve", "reason": "查核"})
	}
	approve(independent)
	approve(vote("quorum", false, "dev", "viewer", "reporter"))
	if len(f.duties(f.dev, "")) != 0 || len(f.duties(f.reporter, "")) != 0 {
		t.Fatal("one of two remaining")
	}
	for _, mode := range []string{"any", "all", "single", "sequential", "quorum"} {
		card := f.approvalCard(mode)
		v := f.submit(card)
		key := pendingRef(v)["decisionId"]
		path := f.path + "/decisions/" + key.(string)
		checkVote := func(auth string, want bool) any {
			t.Helper()
			for _, row := range f.duties(auth, "") {
				d := row["responsibility"].(object)
				if d["decisionId"] == key {
					if !want || d["kind"] != "required_vote" || d["waitingSince"] == nil {
						t.Fatal(mode, d)
					}
					return d["waitingSince"]
				}
			}
			if want {
				t.Fatal("missing vote", mode)
			}
			return nil
		}
		checkVote(f.dev, false)
		start := checkVote(f.viewer, mode != "any")
		checkVote(f.reporter, mode == "all" || mode == "quorum")
		view := f.call(200, f.viewer, path, "", "", nil)
		f.call(200, f.viewer, path+"/votes", "", f.tag, object{"expected": view["binding"], "vote": "approve", "reason": "確認"})
		checkVote(f.viewer, false)
		next := checkVote(f.reporter, mode != "single" && mode != "any")
		if mode == "sequential" {
			a, _ := time.Parse(time.RFC3339Nano, start.(string))
			b, _ := time.Parse(time.RFC3339Nano, next.(string))
			if !b.After(a) {
				t.Fatal("turn start")
			}
		}
		if mode == "quorum" {
			f.sql("UPDATE users SET disabled_at=now() WHERE login='viewer'")
			checkVote(f.reporter, false)
		}
	}
}

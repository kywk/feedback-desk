package api

import (
	"slices"
	"testing"
)

func testQueue(t *testing.T, ws, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	get := func(path string) object { t.Helper(); return call(200, "GET", ws+path, team, "", "", nil) }
	board := get("/workbench")
	if board["aiConfigured"] != false || !slices.Equal(board["capabilities"].([]any), []any{"report", "comment", "assign", "takeover"}) || !slices.Contains(board["missing"].([]any), any("ai")) {
		t.Fatal(board)
	}
	call(403, "GET", ws+"/decisions", reporter, "", "", nil)
	call(400, "GET", ws+"/decisions?kind=unknown", team, "", "", nil)
	ids := []string{}
	for _, title := range []string{"first", "second"} {
		tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": title, "description": "synthetic"})["ticketId"].(string)
		ids = append(ids, tid)
		path := ws + "/tickets/" + tid
		call(200, "GET", path, reporter, "", "", nil)
		call(202, "POST", path+"/acceptance", reporter, "", *tag, object{"outcome": "help"})
	}
	slices.Sort(ids)
	action := func(tid, verb string) {
		t.Helper()
		path := "/tickets/" + tid
		get(path)
		call(202, "POST", ws+path+"/actions", team, "", *tag, object{"action": verb})
	}
	action(ids[0], "claim")
	mine := get("/decisions?kind=todo")["items"].([]any)
	if len(mine) != 1 || mine[0].(object)["ticketId"] != ids[0] || mine[0].(object)["kind"] != "handover" || mine[0].(object)["reason"] != "報案人要求人工協助" {
		t.Fatal(mine)
	}
	page := "/decisions?kind=handover&limit=1"
	first := get(page)
	cursor := first["nextCursor"].(string)
	call(400, "GET", ws+"/decisions?kind=review&cursor="+cursor, team, "", "", nil)
	second := get(page + "&cursor=" + cursor)
	if _, ok := second["nextCursor"]; ok || second["items"].([]any)[0].(object)["ticketId"] != ids[1] {
		t.Fatal(second)
	}
	action(ids[0], "takeover")
	if rows := get(page)["items"].([]any); len(rows) != 1 || rows[0].(object)["ticketId"] != ids[1] {
		t.Fatal(rows)
	}
	action(ids[0], "close")
	action(ids[1], "close")
	if rows := get("/decisions")["items"].([]any); len(rows) != 0 {
		t.Fatal(rows)
	}
}

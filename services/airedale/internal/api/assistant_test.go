package api

import (
	"strings"
	"testing"
)

func testAssistant(t *testing.T, ws, reporter, team string, tag *string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	tid := call(202, "POST", ws+"/tickets", reporter, "", "", object{"summary": "登入失敗", "description": "403 synthetic-private"})["ticketId"].(string)
	path := ws + "/tickets/" + tid
	get := func() object { return call(200, "GET", path, team, "", "", nil) }
	get()
	old := *tag
	analysis := object{"kind": "analysis"}
	call(409, "POST", path+"/assist", team, "", *tag, analysis)
	get()
	call(202, "POST", path+"/actions", team, "", *tag, object{"action": "takeover"})
	before := get()
	match, key := *tag, id()
	call(412, "POST", path+"/assist", team, "", old, analysis)
	call(403, "POST", path+"/assist", reporter, "", match, analysis)
	call(400, "POST", path+"/assist", team, "", match, object{"kind": "draft", "publish": true})
	first := call(200, "POST", path+"/assist", team, key, match, analysis)
	if first["method"] != "local_rules" || first["inputRevision"] != before["inputRevision"] || !strings.Contains(first["body"].(string), "角色授權") || strings.Contains(first["body"].(string), "synthetic-private") {
		t.Fatal("unexpected internal analysis")
	}
	if call(200, "POST", path+"/assist", team, key, match, analysis)["body"] != first["body"] {
		t.Fatal("replay")
	}
	draft := call(200, "POST", path+"/assist", team, "", match, object{"kind": "draft"})
	if !strings.Contains(draft["body"].(string), "拒絕存取") || draft["body"] == first["body"] || strings.Contains(draft["body"].(string), "synthetic-private") {
		t.Fatal("unsafe draft")
	}
	if after := get(); *tag != match || after["control"] != "manual_takeover" || after["messageCount"] != before["messageCount"] {
		t.Fatal("assistant changed ticket")
	}
	call(202, "POST", path+"/actions", team, "", match, object{"action": "close"})
	call(409, "POST", path+"/assist", team, key, match, analysis)
}

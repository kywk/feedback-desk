package api

import (
	"strings"
	"testing"
)

func workflowTestPolicy() object {
	return object{
		"kind": "approval", "owner": object{"type": "ticket_owner"}, "calendarId": id(), "fallbackGroupId": id(),
		"dueMinutes": int64(60), "reminderMinutes": []any{int64(30)},
		"escalations": []any{object{"afterMinutes": int64(60), "target": object{"type": "workspace_admin"}}},
		"approval": object{"mode": "quorum", "minimum": int64(2), "independentReview": true, "prohibitSelfApproval": true,
			"requiredEvidence": []any{"測試"}, "targets": []any{object{"type": "person", "id": id()}, object{"type": "person", "id": id()}}},
	}
}

func TestWorkflowPolicyShape(t *testing.T) {
	for _, mode := range []string{"single", "any", "all", "quorum", "sequential"} {
		p := workflowTestPolicy()
		a := p["approval"].(object)
		a["mode"] = mode
		if mode != "quorum" {
			delete(a, "minimum")
		}
		if mode == "single" {
			a["targets"] = a["targets"].([]any)[:1]
		}
		workflowPolicyShape(p, true)
	}
	for name, edit := range map[string]func(object, object){
		"unknown":            func(p, a object) { p["autoApprove"] = true },
		"bad owner":          func(p, a object) { p["owner"] = object{"type": "reporter", "id": id()} },
		"missing role":       func(p, a object) { p["owner"] = object{"type": "role"} },
		"missing approval":   func(p, a object) { delete(p, "approval") },
		"bad fallback":       func(p, a object) { p["fallbackGroupId"] = "group" },
		"duplicate reminder": func(p, a object) { p["reminderMinutes"] = []any{int64(1), int64(1)} },
		"bad escalation":     func(p, a object) { p["escalations"].([]any)[0].(object)["target"] = object{"type": "group"} },
		"bad evidence":       func(p, a object) { a["requiredEvidence"] = []any{strings.Repeat("證", 4001)} },
		"missing minimum":    func(p, a object) { delete(a, "minimum") },
		"unexpected minimum": func(p, a object) { a["mode"] = "any" },
		"single group": func(p, a object) {
			delete(a, "minimum")
			a["mode"] = "single"
			a["targets"] = []any{object{"type": "group", "id": id()}}
		},
		"duplicate voter": func(p, a object) {
			v := a["targets"].([]any)
			v[1].(object)["id"] = strings.ToUpper(v[0].(object)["id"].(string))
		},
		"missing flag": func(p, a object) { delete(a, "independentReview") },
	} {
		t.Run(name, func(t *testing.T) {
			p := workflowTestPolicy()
			edit(p, p["approval"].(object))
			defer func() {
				if got := recover(); got != (failure{problem(400)}) {
					t.Fatalf("want 400, got %v", got)
				}
			}()
			workflowPolicyShape(p, true)
		})
	}
}

func TestWorkflowPolicyDiagnostics(t *testing.T) {
	d := workflowTemplates()["manual"].(object)
	proc := workflowProcessor(workflowStages(d)["work"])
	p := workflowTestPolicy()
	proc["decisionPolicy"], proc["approvalRequired"] = p, true
	a := p["approval"].(object)
	a["targets"] = []any{object{"type": "role", "role": "developer"}}
	p["escalations"] = append(p["escalations"].([]any), object{"afterMinutes": int64(60), "target": object{"type": "reporter"}})
	check := func(paths ...string) {
		t.Helper()
		workflowShape(d)
		got := (&request{}).workflowDiagnostics(d)
		if len(got) != len(paths) {
			t.Fatal(got)
		}
		for i, path := range paths {
			if got[i]["pointer"] != "/nodes/0/processor/decisionPolicy"+path {
				t.Fatal(got)
			}
		}
	}
	check("/escalations/1/afterMinutes", "/approval/minimum")
	p["escalations"] = []any{}
	delete(a, "minimum")
	a["mode"] = "sequential"
	check("/approval/targets/0")
	delete(p, "approval")
	proc["approvalRequired"], p["kind"] = false, "assistance"
	check()
}

func workflowPolicyPublication(f *sdlcFixture) {
	path := f.path + "/workflow/"
	d := workflowTemplates()["manual"].(object)
	proc := workflowProcessor(workflowStages(d)["work"])
	p := workflowTestPolicy()
	proc["decisionPolicy"] = p
	draft := f.call(200, f.dev, path+"draft", "", "", nil)["draft"].(object)
	tag := f.tag
	body := object{"definition": d, "draftRevision": draft["draftRevision"]}
	workflowPut(f, 400, id(), tag, body)
	proc["approvalRequired"] = true
	var viewer string
	if err := f.owner.QueryRow(f.t.Context(), "SELECT id FROM users WHERE login='viewer'").Scan(&viewer); err != nil {
		f.t.Fatal(err)
	}
	p["approval"].(object)["targets"] = []any{object{"type": "person", "id": f.user}, object{"type": "person", "id": viewer}}
	p["owner"] = object{"type": "repository_maintainer", "id": id()}
	bad := workflowPut(f, 200, id(), tag, body)["draft"].(object)
	tag = f.tag
	invalid := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": bad["draftRevision"]})
	if invalid["valid"] != false || invalid["validationId"] != nil || invalid["diagnostics"].([]any)[0].(object)["pointer"] != "/nodes/0/processor/decisionPolicy/owner/id" {
		f.t.Fatal(invalid)
	}
	body["draftRevision"] = bad["draftRevision"]
	p["owner"] = object{"type": "ticket_owner"}
	saved := workflowPut(f, 200, id(), tag, body)["draft"].(object)
	tag = f.tag
	rev := saved["draftRevision"]
	valid := f.call(200, f.dev, path+"validation", "", tag, object{"draftRevision": rev})
	if valid["valid"] != true || hash(saved["definition"]) != hash(d) {
		f.t.Fatal(saved, valid)
	}
	publish := object{"draftRevision": rev, "validationId": valid["validationId"]}
	f.sql("UPDATE users SET disabled_at=now() WHERE id=$1", viewer)
	f.call(409, f.dev, path+"versions", "", tag, publish)
	f.sql("UPDATE users SET disabled_at=NULL WHERE id=$1", viewer)
	version := f.call(201, f.dev, path+"versions", "", tag, publish)
	if hash(version["definition"]) != hash(d) {
		f.t.Fatal(version)
	}
}

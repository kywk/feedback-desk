package api

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestDirectoryPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	org := strings.TrimSuffix(f.hubPath(), "/me")
	groups, matrix := org+"/groups", org+"/access-matrix"
	viewer := f.call(200, f.viewer, "/me", "", "", nil)["userId"].(string)
	f.call(403, f.viewer, matrix, "", "", nil)
	f.call(401, "", groups, "", "", nil)
	foreignOrg, foreignUser := id(), id()
	f.sql("INSERT INTO organizations(id,slug,name,state) VALUES($1,'remote','Remote','active')", foreignOrg)
	f.sql("INSERT INTO users(id,kind,display_name,platform_admin) VALUES($1,'human','Remote',false)", foreignUser)
	f.sql("INSERT INTO organization_members(id,organization_id,user_id,role,state) VALUES($1,$2,$3,'member','active')", id(), foreignOrg, foreignUser)
	f.call(404, f.dev, "/organizations/"+foreignOrg+"/groups", "", "", nil)
	f.call(404, f.dev, matrix+"?workspaceIds="+id(), "", "", nil)
	for _, query := range []string{"?limit=101", "?workspaceIds=" + f.ws + "," + strings.ToUpper(f.ws), "?search=+", "?groupId=invalid", "?foo=bar", "?limit=1&limit=2"} {
		f.call(400, f.dev, matrix+query, "", "", nil)
	}
	input := func(name string, users ...string) object {
		return object{"name": name, "userIds": append([]string{}, users...)}
	}
	f.call(400, f.dev, groups, id(), "", input("Ops", viewer, strings.ToUpper(viewer)))
	f.call(404, f.dev, groups, "invalid", "", input("Ops", viewer, foreignUser))
	body := input(" Ops ", viewer, f.user)
	created := f.call(200, f.dev, groups, "create", "", body)
	if !reflect.DeepEqual(created, f.call(200, f.dev, groups, "create", "", body)) {
		t.Fatal("replayed create")
	}
	f.call(409, f.dev, groups, "create", "", input("Other"))
	f.call(409, f.dev, groups, id(), "", input("ops"))
	f.call(200, f.dev, groups, id(), "", input("Ops 2"))
	page := f.call(200, f.dev, groups+"?search=+OPS+&limit=1", "", "", nil)
	next := page["nextCursor"].(string)
	if last := f.call(200, f.dev, groups+"?limit=1&search=OPS&cursor="+next, "", "", nil); last["nextCursor"] != nil || len(last["items"].([]any)) != 1 {
		t.Fatal(last)
	}
	group := created["target"].(string)
	path := groups + "/" + group
	view := f.call(200, f.dev, path, "", "", nil)
	tag := f.tag
	if view["name"] != "Ops" || len(view["userIds"].([]any)) != 2 || !strongTag.MatchString(tag) {
		t.Fatal(view)
	}
	window := matrix + "?groupId=" + group + "&limit=1&workspaceIds=" + f.ws2 + "," + f.ws
	first := f.call(200, f.dev, window, "", "", nil)
	cursor := first["nextCursor"].(string)
	for _, suffix := range []string{"x", "&search=viewer"} {
		f.call(400, f.dev, window+"&cursor="+cursor+suffix, "", "", nil)
	}
	f.call(400, f.dev, strings.Replace(window, f.ws2+","+f.ws, f.ws+","+f.ws2, 1)+"&cursor="+cursor, "", "", nil)
	second := f.call(200, f.dev, window+"&cursor="+cursor, "", "", nil)
	if second["nextCursor"] != nil {
		t.Fatal(second)
	}
	prev := ""
	for _, p := range []object{first, second} {
		row := p["items"].([]any)[0].(object)
		user := row["member"].(object)["userId"].(string)
		if user <= prev || row["groupIds"].([]any)[0] != group {
			t.Fatal(row)
		}
		prev = user
		cells := row["cells"].([]any)
		for i, ws := range []string{f.ws2, f.ws} {
			cell := cells[i].(object)
			if cell["workspaceId"] != ws || cell["canManage"] != true {
				t.Fatal(cell)
			}
			if user == viewer && i == 0 {
				if cell["state"] != "none" || cell["roles"] != nil {
					t.Fatal(cell)
				}
			} else {
				auth := f.dev
				if ws == f.ws2 {
					auth = f.other
				}
				direct := f.call(200, auth, "/workspaces/"+ws+"/members/"+user, "", "", nil)
				if cell["state"] != "granted" || !reflect.DeepEqual(cell["roles"], direct["roles"]) {
					t.Fatal(cell, direct)
				}
			}
		}
	}
	filtered := f.call(200, f.dev, matrix+"?search="+viewer+"&groupId="+group, "", "", nil)
	if len(filtered["items"].([]any)) != 1 || len(filtered["items"].([]any)[0].(object)["cells"].([]any)) != 0 {
		t.Fatal(filtered)
	}
	empty := input("Empty")
	f.writeHub(428, f.dev, path, id(), "", empty)
	f.writeHub(404, f.dev, path, "bad", tag, input("Changed", foreignUser))
	if !reflect.DeepEqual(view, f.call(200, f.dev, path, "", "", nil)) || f.tag != tag {
		t.Fatal("partial replacement")
	}
	replaced := f.writeHub(200, f.dev, path, "clear", tag, empty)
	if !reflect.DeepEqual(replaced, f.writeHub(200, f.dev, path, "clear", tag, empty)) {
		t.Fatal("replayed replace")
	}
	f.writeHub(412, f.dev, path, id(), tag, body)
	if got := f.call(200, f.dev, path, "", "", nil); len(got["userIds"].([]any)) != 0 {
		t.Fatal(got)
	}
	f.writeHub(200, f.dev, path, "restore", f.tag, body)
	f.call(200, f.dev, path, "", "", nil)
	var deleted object
	for range 2 {
		r := httptest.NewRequest("DELETE", "/api/v1"+path, nil)
		r.Header.Set("Authorization", "Bearer "+f.dev)
		r.Header.Set("Idempotency-Key", "delete")
		r.Header.Set("If-Match", f.tag)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		var got object
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || deleted != nil && !reflect.DeepEqual(deleted, got) {
			t.Fatal(w.Code, got)
		}
		deleted = got
	}
	f.call(404, f.dev, path, "", "", nil)
	for key, receipt := range map[string]object{"create": created, "clear": replaced, "delete": deleted} {
		target := group
		if key == "create" {
			target = "groups"
		}
		lookup := object{"target": target, "operation": receipt["operation"], "idempotencyKey": key}
		got := f.writeHub(200, f.dev, org+"/group-receipt-lookup", "", "", lookup)
		if !reflect.DeepEqual(got, receipt) || len(got) != 4 {
			t.Fatal(got)
		}
	}
	f.writeHub(404, f.dev, org+"/group-receipt-lookup", "", "", object{"operation": "replaceOrganizationGroup", "target": group, "idempotencyKey": "bad"})
	for _, p := range []object{first, second} {
		row := p["items"].([]any)[0].(object)
		user := row["member"].(object)["userId"].(string)
		got := f.call(200, f.dev, matrix+"?search="+user+"&workspaceIds="+f.ws2+","+f.ws, "", "", nil)["items"].([]any)[0].(object)
		if len(got["groupIds"].([]any)) != 0 || !reflect.DeepEqual(got["cells"], row["cells"]) {
			t.Fatal(got)
		}
	}

	// An organization administrator with no assignment in the second
	// workspace may inspect direct roles but cannot manage either workspace.
	memberPath := org + "/members/" + viewer
	f.call(200, f.dev, memberPath, "", "", nil)
	f.writeHub(200, f.dev, memberPath, id(), f.tag, object{"role": "organization_admin", "state": "active"})
	f.viewer = f.renew(f.viewer, f.ws)
	readOnly := f.call(200, f.viewer, matrix+"?search="+f.user+"&workspaceIds="+f.ws2+","+f.ws, "", "", nil)
	for _, v := range readOnly["items"].([]any)[0].(object)["cells"].([]any) {
		cell := v.(object)
		if cell["canManage"] != false || cell["state"] != "granted" {
			t.Fatal(cell)
		}
	}
	f.call(403, f.viewer, f.path+"/members", "", "", nil)
	f.writeHub(404, f.viewer, org+"/group-receipt-lookup", "", "", object{"operation": "createOrganizationGroup", "target": "groups", "idempotencyKey": "create"})
}

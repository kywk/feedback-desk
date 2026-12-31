package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMembershipPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	org := strings.TrimSuffix(f.hubPath(), "/me")
	viewer := f.call(200, f.viewer, "/me", "", "", nil)["userId"].(string)
	ws := f.path
	second := "/workspaces/" + f.ws2
	tag := func(auth, path string) string {
		t.Helper()
		f.call(200, auth, path, "", "", nil)
		return f.tag
	}
	roles := func(values ...string) object { return object{"roles": values} }
	lookup := func(want int, auth, scope, operation, user, key string) any {
		t.Helper()
		m := f.writeHub(want, auth, scope+"/membership-receipt-lookup", "", "", object{"operation": operation, "target": user, "idempotencyKey": key})
		if want == 200 && (len(m) != 4 || m["target"] != user || m["operation"] != operation || m["status"] != "committed" || m["receiptId"] == nil) {
			t.Fatal(m)
		}
		return m["receiptId"]
	}
	verify := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if err := f.owner.QueryRow(t.Context(), query, args...).Scan(&ok); err != nil || !ok {
			t.Fatalf("%s: %v", query, err)
		}
	}
	path := ws + "/members/" + viewer
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role)
 SELECT $1,w.organization_id,w.workspace_id,w.id,'reviewer' FROM workspace_members w
 JOIN organization_members o ON o.id=w.member_id WHERE w.workspace_id=$2 AND o.user_id=$3`, id(), f.ws, viewer)
	card := f.approvalCard("single")
	pending := f.submit(card)
	decision := ws + "/decisions/" + pendingRef(pending)["decisionId"].(string)
	vote := f.call(200, f.viewer, decision, "", "", nil)
	voteTag := f.tag
	before := tag(f.dev, path)
	grant := roles("workspace_admin", "viewer")
	for _, bad := range []object{roles("unknown"), roles("developer", "developer"), {"roles": []string{}}} {
		f.writeHub(400, f.dev, path, id(), before, bad)
	}
	service := f.call(200, f.dev, org+"/service-accounts", "", "", object{"displayName": "fixture"})["userId"].(string)
	svc := ws + "/members/" + service
	f.writeHub(403, f.dev, svc, id(), tag(f.dev, svc), grant)
	f.writeHub(403, f.other, path, id(), before, grant)
	f.writeHub(403, f.viewer, path, id(), before, grant)
	f.writeHub(428, f.dev, path, id(), "", grant)
	oldToken := f.call(200, f.viewer, ws+"/tokens", "", "", object{"userId": viewer, "kind": "api", "scopes": []string{"tickets:read"}, "expiresAt": time.Now().Add(time.Hour)})["accessToken"].(string)
	lookup(401, oldToken, ws, "putWorkspaceMember", viewer, "grant")
	first := f.writeHub(200, f.dev, path, "grant", before, grant)
	if hash(first) != hash(f.writeHub(200, f.dev, path, "grant", before, grant)) {
		t.Fatal("replay changed")
	}
	f.writeHub(409, f.dev, path, "grant", before, roles("viewer"))
	f.writeHub(412, f.dev, path, "stale", before, grant)
	f.call(401, oldToken, "/me", "", "", nil)
	f.call(404, f.viewer, ws+"/tokens", "", "", nil)
	f.call(404, f.viewer, decision+"/votes", "", voteTag, object{"expected": vote["binding"], "vote": "approve", "reason": "查核"})
	receipt := lookup(200, f.dev, ws, "putWorkspaceMember", viewer, "grant")
	verify(`SELECT count(*)=1 AND bool_and(a.id=$1 AND a.membership_change->'before'='["reporter","reviewer","viewer"]'::jsonb
 AND a.membership_change->'after'='["workspace_admin","viewer"]'::jsonb)
 FROM audit_logs a JOIN operation_receipts r USING(id) WHERE a.action='putWorkspaceMember'`, receipt)
	lookup(400, f.dev, ws, "putOrganizationMember", viewer, "grant")
	lookup(404, f.other, second, "putWorkspaceMember", viewer, "grant")
	lookup(404, f.dev, ws, "removeWorkspaceMember", viewer, "grant")
	lookup(404, f.dev, ws, "putWorkspaceMember", viewer, "stale")
	lookup(403, f.other, ws, "putWorkspaceMember", viewer, "grant")
	f.writeHub(400, f.dev, ws+"/membership-receipt-lookup", "extra", "", object{})
	r := httptest.NewRequest("POST", "/api/v1"+ws+"/membership-receipt-lookup?limit=5", strings.NewReader(`{"operation":"putWorkspaceMember","target":"`+viewer+`","idempotencyKey":"grant"}`))
	r.Header.Set("Authorization", "Bearer "+f.dev)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != 400 {
		t.Fatal(w.Code)
	}

	orgViewer := org + "/members/" + viewer
	admin := object{"role": "organization_admin", "state": "active"}
	member := object{"role": "member", "state": "active"}
	own := org + "/members/" + f.user
	f.writeHub(409, f.dev, own, id(), tag(f.dev, own), member)
	v := tag(f.dev, orgViewer)
	f.writeHub(200, f.dev, orgViewer, "promote", v, admin)
	f.writeHub(200, f.dev, orgViewer, "promote", v, admin)
	f.writeHub(409, f.dev, orgViewer, "promote", v, member)
	f.writeHub(412, f.dev, orgViewer, id(), v, admin)
	lookup(200, f.dev, org, "putOrganizationMember", viewer, "promote")
	f.viewer = f.renew(f.viewer, f.ws)
	lookup(404, f.viewer, ws, "putWorkspaceMember", viewer, "grant")
	lookup(404, f.viewer, org, "putOrganizationMember", viewer, "promote")

	// The second workspace blocks removal. The first must retain all grants and tokens.
	api := f.call(200, f.dev, ws+"/tokens", "", "", object{"userId": f.user, "kind": "api", "scopes": []string{"tickets:read"}, "expiresAt": time.Now().Add(time.Hour)})["accessToken"].(string)
	remove := func(auth, path, key, match string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("DELETE", "/api/v1"+path, nil)
		r.Header.Set("Authorization", "Bearer "+auth)
		r.Header.Set("If-Match", match)
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		return w
	}
	fav := org + "/me/favorites"
	f.writeHub(200, f.other, fav, id(), tag(f.other, fav), object{"workspaceIds": []string{f.ws, f.ws2}})
	oldCard := f.call(200, f.dev, card, "", "", nil)
	oldTag := f.tag
	group := f.call(200, f.viewer, org+"/groups", "roster", "", object{"name": "Operations", "userIds": []string{f.user}})
	groupPath := org + "/groups/" + group["target"].(string)
	rosterTag := tag(f.viewer, groupPath)
	disableTag := tag(f.viewer, own)
	if w := remove(f.viewer, own, "disable", disableTag); w.Code != 409 || !strings.Contains(w.Body.String(), f.ws2) {
		t.Fatal(w.Code, w.Body)
	}
	lookup(404, f.viewer, org, "removeOrganizationMember", f.user, "disable")
	f.call(200, api, "/me", "", "", nil)
	verify(`SELECT count(*)=2 FROM workspace_favorites`)
	if tag(f.viewer, groupPath) != rosterTag {
		t.Fatal("rollback changed roster")
	}
	verify(`SELECT count(*)=0 FROM system_audit WHERE action='removeOrganizationMember'`)
	otherPath := second + "/members/" + viewer
	if m := f.call(200, f.other, otherPath, "", "", nil); m["state"] != "eligible" {
		t.Fatal(m)
	}
	f.writeHub(200, f.other, otherPath, id(), f.tag, grant)
	for range 2 {
		if w := remove(f.viewer, own, "disable", disableTag); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	verify(`SELECT NOT EXISTS(SELECT FROM workspace_favorites) AND (SELECT revision>1 FROM favorite_sets)`)
	if roster := f.call(200, f.viewer, groupPath, "", "", nil); f.tag == rosterTag || len(roster["userIds"].([]any)) != 0 {
		t.Fatal(roster)
	}
	removed := lookup(200, f.viewer, org, "removeOrganizationMember", f.user, "disable")
	verify(`SELECT count(*)=1 AND bool_and(id=$1 AND jsonb_array_length(membership_change->'workspaces')=2)
 FROM system_audit WHERE action='removeOrganizationMember'`, removed)
	verify(`SELECT NOT EXISTS(SELECT FROM member_roles r JOIN workspace_members w ON w.id=r.member_id
 JOIN organization_members o ON o.id=w.member_id WHERE o.user_id=$1)`, f.user)
	f.call(401, api, "/me", "", "", nil)
	f.call(404, f.dev, card+"/actions", "", oldTag, object{"ticket": oldCard["ticket"], "expected": oldCard["current"], "action": "supplement", "reason": "查核"})
	lookup(404, f.dev, org, "putOrganizationMember", viewer, "promote")
	f.writeHub(200, f.viewer, own, id(), tag(f.viewer, own), admin)
	verify(`SELECT NOT EXISTS(SELECT FROM organization_group_members)`)
	self := ws + "/members/" + f.user
	if m := f.call(200, f.viewer, self, "", "", nil); m["state"] != "eligible" {
		t.Fatal(m)
	}
	f.writeHub(200, f.viewer, self, id(), f.tag, grant)
	f.call(404, f.dev, ws+"/members", "", "", nil)
	f.call(401, api, "/me", "", "", nil)
	f.dev = f.renew(f.dev, f.ws)

	// Race two independently authenticated sessions. Exactly one can commit.
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for auth, target := range map[string]string{f.dev: path, f.viewer: self} {
		match := tag(auth, target)
		go func() { <-start; results <- remove(auth, target, "race", match) }()
	}
	close(start)
	var winner object
	codes := map[int]int{}
	for range 2 {
		w := <-results
		codes[w.Code]++
		if w.Code == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &winner); err != nil {
				t.Fatal(err)
			}
		}
	}
	if codes[200] != 1 || codes[404] != 1 {
		t.Fatal(codes)
	}
	verify(`SELECT count(*)=1 AND bool_and(a.id=$1 AND a.membership_change->'after'='[]'::jsonb)
 FROM audit_logs a JOIN operation_receipts r USING(id) WHERE r.action='removeWorkspaceMember'`, winner["operationId"])
	verify(`SELECT count(*)=1 FROM member_roles WHERE workspace_id=$1 AND role='workspace_admin'`, f.ws)
	active, lost, target, last := f.dev, f.viewer, viewer, self
	if winner["resourceId"] == f.user {
		active, lost, target, last = f.viewer, f.dev, f.user, path
	}
	if lookup(200, active, ws, "removeWorkspaceMember", target, "race") != winner["operationId"] {
		t.Fatal("wrong receipt")
	}
	lookup(404, lost, ws, "removeWorkspaceMember", target, "race")

	if w := remove(active, last, "last", tag(active, last)); w.Code != 409 {
		t.Fatal(w.Code)
	}
	// Organization grants are independent of the removed workspace grant.
	// Both sessions may try to demote the other organization administrator.
	start = make(chan struct{})
	for auth, target := range map[string]string{f.dev: orgViewer, f.viewer: own} {
		match := tag(auth, target)
		go func() {
			r := httptest.NewRequest("PUT", "/api/v1"+target, strings.NewReader(`{"role":"member","state":"active"}`))
			r.Header.Set("Authorization", "Bearer "+auth)
			r.Header.Set("If-Match", match)
			r.Header.Set("Idempotency-Key", "demote")
			w := httptest.NewRecorder()
			<-start
			f.h.ServeHTTP(w, r)
			results <- w
		}()
	}
	close(start)
	codes = map[int]int{}
	for range 2 {
		codes[(<-results).Code]++
	}
	if codes[200] != 1 || codes[403] != 1 {
		t.Fatal(codes)
	}
	verify(`SELECT count(*)=1 FROM organization_members WHERE role='organization_admin' AND state='active'`)
	verify(`SELECT count(*)=1 FROM system_audit a JOIN identity_receipts r USING(id)
 WHERE a.action='putOrganizationMember' AND a.membership_change#>>'{after,role}'='member'`)
}

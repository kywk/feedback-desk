package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewPostgres(t *testing.T) {
	f := newSDLCFixture(t)
	card := f.add("Review")
	view := f.submit(card)
	current := view["current"].(object)
	item := current["workItemId"].(string)
	visit := current["visit"].(object)["visitId"].(string)
	root := "/api/v2" + card
	var tag string
	call := func(want int, auth, method, path, key, match string, body object) object {
		t.Helper()
		var b bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&b).Encode(body); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(method, path, &b)
		r.Header.Set("Authorization", "Bearer "+auth)
		if method != "GET" {
			if key == "" {
				key = id()
			}
			r.Header.Set("Idempotency-Key", key)
			r.Header.Set("Content-Type", "application/json")
		}
		if match != "" {
			h := "If-Match"
			if method == "GET" {
				h = "If-None-Match"
			}
			r.Header.Set(h, match)
		}
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
		tag = w.Header().Get("ETag")
		if want == 304 {
			if w.Body.Len() != 0 {
				t.Fatal("304 body")
			}
			return nil
		}
		if strings.HasSuffix(path, "/content") && want == 200 {
			if w.Body.String() != "完成" || tag == "" {
				t.Fatal("content")
			}
			return nil
		}
		var out object
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	get := func(path string) object { t.Helper(); return call(200, f.dev, "GET", path, "", "", nil) }
	list := root + "/artifacts?visitId=" + visit
	call(403, f.other, "GET", list, "", "", nil)
	call(403, f.reporter, "GET", list, "", "", nil)
	items := asList(get(list)["items"])
	if len(items) != 1 {
		t.Fatal(items)
	}
	meta := items[0].(object)
	artifact := root + "/artifacts/" + meta["artifactId"].(string) + "/versions/1"
	get(artifact + "/content")
	for _, tc := range []struct {
		span     string
		status   int
		expected string
	}{
		{"bytes=3-", 206, "bytes 3-5/6"}, {"bytes=6-", 416, "bytes */6"},
	} {
		r := httptest.NewRequest("GET", artifact+"/content", nil)
		r.Header.Set("Authorization", "Bearer "+f.dev)
		r.Header.Set("Range", tc.span)
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Content-Range") != tc.expected || (tc.status == 206 && w.Body.String() != "成") {
			t.Fatal("incorrect byte range", tc.span, w.Code)
		}
	}
	get(artifact)
	initial := tag
	body := object{"visitId": visit, "anchor": object{"kind": "text", "start": 0, "end": 1, "excerptDigest": digest("完")}, "body": "check"}
	path := artifact + "/annotations"
	key := id()
	saved := call(201, f.dev, "POST", path, key, initial, body)
	if hash(saved) != hash(call(201, f.dev, "POST", path, key, initial, body)) {
		t.Fatal("replay")
	}
	call(412, f.dev, "POST", path, "", initial, body)
	get(path)
	call(200, f.dev, "GET", path+"?since=0", "", tag, nil)
	call(304, f.dev, "GET", path+"?since=1", "", tag, nil)
	note := root + "/annotations/" + saved["annotationId"].(string)
	get(note)
	call(200, f.dev, "PATCH", note, "", tag, object{"text": "updated"})
	if get(note)["body"] != "updated" {
		t.Fatal("patch")
	}
	call(200, f.dev, "POST", note+"/actions", "", tag, object{"action": "resolve", "reason": "done"})
	if get(note)["state"] != "resolved" {
		t.Fatal("resolve")
	}
	call(200, f.dev, "DELETE", note, "", tag, nil)
	if e := get(note); e["body"] != nil || e["state"] != "withdrawn" {
		t.Fatal(e)
	}
	get(artifact)
	before := f.counts()
	a := object{"source": "tool", "type": "COMMENT", "text": "note", "originalText": "完成", "id": "a"}
	b := object{"source": "tool", "type": "GLOBAL_COMMENT", "text": "reply", "inReplyTo": "missing"}
	batch := object{"visitId": visit, "profile": "duke-plannotator-1", "mode": "plan", "payload": object{"annotations": []object{a, b}}}
	imports := artifact + "/annotation-imports"
	if amount(call(400, f.dev, "POST", imports, "", tag, batch), "index") != 1 || before != f.counts() {
		t.Fatal("invalid import")
	}
	if len(asList(get(path)["annotations"])) != 1 {
		t.Fatal("partial import")
	}
	b["inReplyTo"] = "a"
	get(artifact)
	imported := call(201, f.dev, "POST", imports, "", tag, batch)
	if len(asList(imported["mapping"])) != 2 {
		t.Fatal(imported)
	}
	ref := object{"artifactId": meta["artifactId"], "artifactRevision": int64(1), "annotationId": asList(imported["ids"])[0], "revision": int64(1)}
	q := &request{ctx: t.Context(), r: httptest.NewRequest("POST", root, nil), op: "voteDecisionV2", ws: f.ws, receipt: id(), key: id(), trace: id(), input: object{"visitId": visit}}
	q.r.SetPathValue("id", item)
	q.r.Header.Set("Authorization", "Bearer "+f.dev)
	if err := transaction(q, f.app, func() {
		q.authenticate()
		q.enter()
		q.actor = q.member
		checkThreadAnnotations(q, []any{ref})
		q.replay(item)
		set := freezeFeedback(q, item, []any{ref})
		q.output = object{"feedbackSetId": set}
		q.finish(false)
	}); err != nil {
		t.Fatal(err)
	}
	frozen := root + "/annotations/" + ref["annotationId"].(string)
	if get(frozen)["frozen"] != true {
		t.Fatal("missing freeze")
	}
	call(409, f.dev, "DELETE", frozen, "", tag, nil)

	// Synthetic local repository with an immutable review snapshot.
	f.sql(`INSERT INTO member_roles(id,organization_id,workspace_id,member_id,role) SELECT $1,organization_id,workspace_id,member_id,'reviewer' FROM member_roles WHERE workspace_id=$2 AND role='developer'`, id(), f.ws)
	base := t.TempDir()
	t.Setenv("AIREDALE_REPOSITORY_ROOT", base)
	dir := filepath.Join(base, "repo")
	if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0600); err != nil {
		t.Fatal(err)
	}
	config := object{"name": "Synthetic", "mode": "local", "locator": dir, "baseBranch": "main", "purpose": "fixture", "stack": []string{}, "dependencies": []string{},
		"rules": []object{{"action": "read", "effect": "allow", "pathPattern": "**", "riskFloor": 0, "sources": []string{}, "modules": []string{}, "keywords": []string{}}}}
	rid, aid, sid := id(), id(), id()
	f.sql("INSERT INTO repositories(organization_id,workspace_id,id,mode,config) SELECT organization_id,id,$2,'local',$3 FROM workspaces WHERE id=$1", f.ws, rid, config)
	f.sql("INSERT INTO item_repositories SELECT organization_id,id,$2,$3 FROM workspaces WHERE id=$1", f.ws, item, rid)
	file := object{"path": "a.go", "fingerprint": digest("a")}
	space := object{"kinds": []any{"diff", "file", "global"}, "snapshot": object{"snapshotId": sid, "repo": rid, "base": "old", "head": "new"}, "files": []any{file}}
	metadata := object{"artifactId": aid, "revision": int64(1), "visitId": visit, "kind": "diff", "resultVersion": meta["resultVersion"], "mediaType": "text/x-diff", "source": "fixture", "previewState": "ready"}
	if err := transaction(q, f.app, func() {
		q.scope(f.user)
		storeReviewArtifact(q, item, metadata, space, []byte("--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-a\n+b\n"))
	}); err != nil {
		t.Fatal(err)
	}
	diff := root + "/artifacts/" + aid + "/versions/1"
	progress := diff + "/review-progress"
	call(403, f.viewer, "GET", progress, "", "", nil)
	if p := get(progress); p["snapshotId"] != sid || len(asList(p["viewedFiles"])) != 0 {
		t.Fatal(p)
	}
	old := tag
	viewed := object{"snapshotId": sid, "viewedFiles": []object{file}}
	call(200, f.dev, "PUT", progress, "", old, viewed)
	call(412, f.dev, "PUT", progress, "", old, viewed)
	if hash(get(progress)) != hash(viewed) {
		t.Fatal("progress")
	}
	get(diff)
	code := object{"source": "tool", "role": "context", "filePath": "a.go", "lineStart": 1, "lineEnd": 1, "text": "background"}
	batch["mode"], batch["payload"] = "review", code
	call(201, f.dev, "POST", diff+"/annotation-imports", "", tag, batch)
	if len(asList(call(200, f.viewer, "GET", diff, "", "", nil)["annotations"])) != 0 {
		t.Fatal("context disclosed")
	}
	entries := asList(get(diff)["annotations"])
	if len(entries) != 1 {
		t.Fatal("missing context")
	}
	ref["artifactId"], ref["annotationId"] = aid, entries[0].(object)["annotationId"]
	q.receipt, q.key, q.trace = id(), id(), id()
	if err := transaction(q, f.app, func() {
		q.authenticate()
		q.enter()
		q.actor = q.member
		q.replay(item)
		freezeFeedback(q, item, []any{ref})
	}); err == nil || statusOf(err) != 409 {
		t.Fatal("context accepted as feedback", err)
	}
	get(progress)
	call(200, f.dev, "PUT", progress, "", tag, object{"snapshotId": sid, "viewedFiles": []object{}})
	if len(asList(get(progress)["viewedFiles"])) != 0 {
		t.Fatal("clear progress")
	}
	f.submit(card)
	if old := get(artifact); len(asList(old["annotations"])) != 3 {
		t.Fatal("lost history")
	}
	call(409, f.dev, "POST", path, "", tag, body)
	if len(asList(get(root + "/artifacts/" + meta["artifactId"].(string) + "/versions/2")["annotations"])) != 0 {
		t.Fatal("annotations moved to new version")
	}
}

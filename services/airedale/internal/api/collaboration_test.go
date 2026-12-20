package api

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func localStorage(t *testing.T) {
	var files sync.Map
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/synthetic/") || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("X-Amz-Date") == "" {
			w.WriteHeader(403)
			return
		}
		if r.Method == "PUT" {
			b, err := io.ReadAll(r.Body)
			if err != nil || digest(string(b)) != r.Header.Get("X-Amz-Content-Sha256") {
				w.WriteHeader(400)
				return
			}
			files.Store(r.URL.Path, b)
			return
		}
		v, ok := files.Load(r.URL.Path)
		if !ok {
			w.WriteHeader(404)
			return
		}
		w.Write(v.([]byte))
	}))
	t.Cleanup(s.Close)
	t.Setenv("AIREDALE_S3_ENDPOINT", s.URL)
	t.Setenv("AIREDALE_S3_BUCKET", "synthetic")
	t.Setenv("AIREDALE_S3_REGION", "local")
	t.Setenv("AIREDALE_S3_ACCESS_KEY", token())
	t.Setenv("AIREDALE_S3_SECRET_KEY", token())
}

func testConversation(t *testing.T, server *httptest.Server, tag *string, call func(int, string, string, string, string, string, object) object, w, path, admin, single, source, alice string) {
	t.Helper()
	get := func(p, a string) object { t.Helper(); return call(200, "GET", p, a, "", "", nil) }
	write := func(status int, method, p, a string, m object) object {
		t.Helper()
		get(path, a)
		return call(status, method, path+p, a, "", *tag, m)
	}
	data := []byte("synthetic evidence")
	binary := func(want int, method, p, a, nonce string) {
		t.Helper()
		var buf bytes.Buffer
		if method == "PUT" {
			buf.Write(data)
		}
		r, _ := http.NewRequest(method, server.URL+"/api/v1"+p, &buf)
		r.Header.Set("Authorization", "Bearer "+a)
		if method == "PUT" {
			r.Header.Set("Content-Type", "application/octet-stream")
			r.Header.Set("Upload-Token", nonce)
			r.Header.Set("Idempotency-Key", id())
			r.Header.Set("If-Match", *tag)
		}
		res, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want || method == "GET" && !bytes.Equal(b, data) {
			t.Fatalf("binary %s got %d want %d", method, res.StatusCode, want)
		}
		if want == 200 {
			*tag = res.Header.Get("ETag")
		}
	}
	upload := func(a string) string {
		t.Helper()
		sum := digest(string(data))
		u := call(200, "POST", w+"/attachments", a, "", "", object{"size": len(data), "name": "sample.txt", "mediaType": "text/plain", "digest": sum})
		aid := u["attachmentId"].(string)
		p := w + "/attachments/" + aid
		old := *tag
		get(p, a)
		if old != *tag {
			t.Fatal("upload version")
		}
		binary(403, "PUT", p+"/content", a, token())
		binary(200, "PUT", p+"/content", a, u["uploadToken"].(string))
		call(422, "POST", p+"/complete", a, "", *tag, object{"digest": digest("other")})
		get(p, a)
		result := call(200, "POST", p+"/complete", a, "", *tag, object{"digest": sum})
		if result["state"] != "available" {
			t.Fatal("completion")
		}
		return aid
	}
	start := call(200, "POST", w+"/public/sessions", "", "", "", nil)["accessToken"].(string)
	temp := upload(start)
	report := call(200, "POST", w+"/public/tickets", start, "", "", object{"summary": "new", "description": "new", "attachmentIds": []string{temp}})
	other := w + "/tickets/" + report["ticketId"].(string)
	binary(200, "GET", other+"/attachments/"+temp, report["ticketToken"].(string), "")
	call(401, "GET", other+"/attachments/"+temp, single, "", "", nil)
	cursor := get(w+"/changes", source)["nextCursor"].(string)
	aid := upload(admin)
	file := path + "/attachments/" + aid
	draft := object{"body": "private", "attachmentIds": []string{aid}}
	did := write(200, "POST", "/drafts", admin, draft)["resourceId"].(string)
	dp := "/drafts/" + did
	write(200, "PUT", dp, admin, draft)
	binary(200, "GET", file, admin, "")
	for _, actor := range []string{single, source} {
		call(404, "GET", file, actor, "", "", nil)
		if len(get(path+"/attachments", actor)["items"].([]any)) != 0 || get(path, actor)["attachmentCount"] != float64(0) {
			t.Fatal("draft exposure")
		}
	}
	write(404, "POST", "/messages", admin, object{"body": "leak", "visibility": "public", "attachmentIds": []string{aid}})
	write(202, "POST", "/messages", admin, object{"body": "note", "visibility": "internal"})
	write(403, "POST", "/messages", single, object{"body": "note", "visibility": "internal"})
	if len(get(path+"/messages", single)["items"].([]any)) != 0 || len(get(w+"/changes?cursor="+cursor, source)["changes"].([]any)) != 0 {
		t.Fatal("private output")
	}
	mid := write(200, "POST", dp+"/actions", admin, object{"action": "publish"})["resourceId"].(string)
	binary(200, "GET", file, single, "")
	binary(200, "GET", file, source, "")
	call(404, "GET", file, alice, "", "", nil)
	before := get(path, single)
	if before["unread"] != true || before["version"] != "2" {
		t.Fatal("unread or revision")
	}
	write(422, "PUT", "/read-position", single, object{"through": "2099-01-01T00:00:00Z"})
	write(200, "PUT", "/read-position", single, object{"through": before["latestActivityAt"]})
	write(200, "PUT", "/read-position", single, object{"through": before["createdAt"]})
	if get(path, single)["unread"] != false {
		t.Fatal("mark read")
	}
	mp := "/messages/" + mid
	write(403, "DELETE", mp, single, nil)
	write(200, "PATCH", mp, admin, object{"body": "corrected"})
	if get(path+"/messages", single)["items"].([]any)[0].(object)["body"] != "corrected" {
		t.Fatal("edit")
	}
	get(path, admin)
	key, oldTag := id(), *tag
	removed := call(200, "DELETE", path+mp, admin, key, oldTag, nil)
	if call(200, "DELETE", path+mp, admin, key, oldTag, nil)["operationId"] != removed["operationId"] {
		t.Fatal("withdraw replay")
	}
	call(412, "POST", path+"/messages", admin, "", oldTag, object{"body": "stale", "visibility": "public"})
	for _, a := range []string{admin, single, source} {
		call(404, "GET", file, a, "", "", nil)
	}
	after := get(path, single)
	if after["latestActivityAt"] != before["latestActivityAt"] || after["version"] != "4" || after["attachmentCount"] != float64(0) {
		t.Fatal("withdraw")
	}
	events := get(w+"/changes?cursor="+cursor, source)["changes"].([]any)
	if len(events) != 3 {
		t.Fatal("events")
	}
	for i, k := range []string{"comment.created", "comment.updated", "comment.deleted"} {
		if events[i].(object)["kind"] != k || events[i].(object)["commentId"] != mid {
			t.Fatal(k)
		}
	}
	extra := upload(single)
	msg := object{"body": "more", "visibility": "public", "attachmentIds": []string{extra}}
	write(404, "POST", "/messages", admin, msg)
	posted := write(202, "POST", "/messages", single, msg)
	own := posted["resourceId"].(string)
	if get(path+"/messages", single)["items"].([]any)[0].(object)["operationId"] != posted["operationId"] {
		t.Fatal("source echo")
	}
	write(404, "POST", "/messages", single, msg)
	write(403, "DELETE", "/messages/"+own, admin, nil)
	write(200, "DELETE", "/messages/"+own, single, nil)
	aid = upload(admin)
	draft["attachmentIds"] = []string{aid}
	did = write(200, "POST", "/drafts", admin, draft)["resourceId"].(string)
	get(path+"/drafts", admin)
	write(200, "POST", "/drafts/"+did+"/actions", admin, object{"action": "discard"})
	call(404, "GET", path+"/attachments/"+aid, admin, "", "", nil)
	customerFile := upload(alice)
	ticket := call(202, "POST", w+"/tickets", alice, "", "", object{"summary": "customer", "description": "customer"})["resourceId"].(string)
	path = w + "/tickets/" + ticket
	customerMsg := object{"body": "customer", "visibility": "public", "attachmentIds": []string{customerFile}}
	comment := write(202, "POST", "/messages", alice, customerMsg)["resourceId"].(string)
	binary(200, "GET", path+"/attachments/"+customerFile, alice, "")
	write(200, "PATCH", "/messages/"+comment, alice, object{"body": "new"})
	write(200, "DELETE", "/messages/"+comment, alice, nil)
	call(404, "GET", path+"/attachments/"+customerFile, alice, "", "", nil)
	call(403, "GET", path+"/drafts", alice, "", "", nil)
	get(path, alice)
	call(403, "POST", path+"/drafts", alice, "", *tag, draft)
	t.Log("T07 public upload, ownership, draft isolation, publish/discard, unread, edit, withdrawal, events")
}

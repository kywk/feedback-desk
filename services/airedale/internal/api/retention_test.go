package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"airedale/internal/retention"
)

func TestRetentionAccess(t *testing.T) {
	for _, op := range []string{"readRetention", "setRetention", "setOrganizationRetention", "holdResource", "previewCleanup", "executeCleanup", "scheduleCleanup"} {
		if retentionAccess(op, false, false) || !retentionAccess(op, true, true) ||
			retentionAccess(op, true, false) != (op == "readRetention" || op == "setOrganizationRetention") ||
			retentionAccess(op, false, true) != (op != "setOrganizationRetention") {
			t.Fatal(op)
		}
	}
}

func TestRetentionRoutes(t *testing.T) {
	h := handler(nil)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "?limit=5", ""}, {"PUT", "/policy", `{"days":1.2}`}, {"PUT", "/organization-policy", `{"days":null}`},
		{"PUT", "/hold", `{"held":true,"held":false}`}, {"POST", "/preview", `{"before":null}`}, {"POST", "/execute", `{"previewId":""}`},
	} {
		r := httptest.NewRequest(tc.method, "/api/v1/workspaces/"+id()+"/retention"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Idempotency-Key", id())
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestRetentionVersions(t *testing.T) {
	p := retention.Policy{Days: 1, Revision: "hold:1"}
	q := request{}
	q.tag("org", "ws", p)
	original := q.etag
	uploadReject(t, 428, q.precondition)
	p.Revision = "hold:2"
	q.tag("org", "ws", p)
	q.match = original
	uploadReject(t, 412, q.precondition)
	q.match = q.etag
	q.precondition()
}

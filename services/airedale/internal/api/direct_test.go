package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDirectBoundary(t *testing.T) {
	t.Setenv("AIREDALE_SOURCE_VERIFIERS", "[]")
	h := WithDirect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), nil, nil)
	url := "https://fixture.invalid/webhooks/gitlab/" + id()
	for _, tc := range []struct {
		url, body, duplicate string
		status               int
	}{
		{url, "{}", "", 404},
		{strings.Replace(url, "gitlab", "jira", 1), "{}", "", 404},
		{strings.Replace(url, "https", "http", 1), "{}", "", 400},
		{url + "?workspaceId=" + id(), "{}", "", 400},
		{url, "{}", "X-Gitlab-Token", 400},
		{url, "{}", "X-Atlassian-Webhook-Identifier", 400},
		{url, strings.Repeat("x", 1<<20+1), "", 413},
		{"/api/v1/tickets", "", "", 204},
	} {
		r := httptest.NewRequest("POST", tc.url, strings.NewReader(tc.body))
		r.Header.Set("X-Forwarded-Proto", "https")
		if tc.duplicate != "" {
			r.Header.Add(tc.duplicate, "a")
			r.Header.Add(tc.duplicate, "b")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || tc.status != 204 && w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got %d", tc.url, tc.duplicate, w.Code)
		}
	}
}

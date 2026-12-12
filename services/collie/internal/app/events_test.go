package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"collie/internal/adapters"
	"collie/internal/intake"
	"collie/internal/workflow"
)

func TestEventsRejectBeforeIntake(t *testing.T) {
	verified := func(*http.Request) (workflow.Flow, error) {
		return workflow.Flow{Rules: intake.Rules{Connection: adapters.Connection{ID: "bound"}}}, nil
	}
	for _, tc := range []struct {
		auth   Authenticate
		id     string
		status int
	}{{nil, "bound", 401}, {verified, "other", 403}, {verified, "bound", 400}} {
		w := httptest.NewRecorder()
		Events(tc.auth).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/connections/"+tc.id+"/events", strings.NewReader(`{"organization_id":"other"}`)))
		if w.Code != tc.status {
			t.Fatalf("got %d want %d", w.Code, tc.status)
		}
	}
}

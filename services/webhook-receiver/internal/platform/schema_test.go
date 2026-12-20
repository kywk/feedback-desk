package platform

import (
	"net/http/httptest"
	"testing"
)

func TestReadinessWithoutManifest(t *testing.T) {
	path := t.TempDir() + "/absent.json"
	t.Setenv("DB_MANIFEST", path)
	if manifestPath() != path || databaseName != "receiver" {
		t.Fatal("incorrect service configuration")
	}
	w := httptest.NewRecorder()
	Readiness(nil).ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 503 || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("expected uncached, sanitized refusal")
	}
}

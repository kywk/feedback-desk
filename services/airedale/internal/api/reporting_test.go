package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReporting(t *testing.T) {
	q := request{op: "readReport", r: httptest.NewRequest("GET", "/?from=2026-03-08T00:00:00-05:00&until=2026-03-09T00:00:00-04:00", nil)}
	q.parse(httptest.NewRecorder())
	from, until := q.reportWindow()
	if until.Sub(from) != 23*time.Hour {
		t.Fatal("offset lost")
	}
	q = request{op: "createTemplate", r: httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"example","defaults":{"routes":[{"role":"qa","mode":"hosted_llm"}],"minimumConfidence":0.85}}`))}
	q.r.Header.Set("Idempotency-Key", "template")
	q.parse(httptest.NewRecorder())
	fields(q.input, "name defaults", "")
	defaults := q.input["defaults"].(object)
	if defaults["minimumConfidence"] != 0.85 || defaults["routes"].([]object)[0]["role"] != "qa" {
		t.Fatal("nested template fields")
	}
}

// Reuse the two native tickets created by testQueue, without adding a new database.
func testReporting(t *testing.T, ws, manager, reporter, team string, call func(int, string, string, string, string, string, object) object) {
	t.Helper()
	report := ws + "/reports?from=2000-01-01T00:00:00Z&until=2100-01-01T00:00:00Z"
	for _, auth := range []string{manager, reporter} {
		call(403, "GET", report, auth, "", "", nil)
	}
	result := call(200, "GET", report, team, "", "", nil)
	metrics := map[string]object{}
	for _, item := range result["metrics"].([]any) {
		m := item.(object)
		if m["group"] == "all" {
			metrics[m["name"].(string)] = m
		}
	}
	if result["timeZone"] != "UTC" || metrics["new"]["value"] != float64(2) || metrics["new"]["numerator"] != float64(2) || metrics["new"]["denominator"] != float64(1) {
		t.Fatal("incorrect authorized totals")
	}
	if v, ok := metrics["resolution_rate"]["value"]; !ok || v != nil {
		t.Fatal("help must not count as an explicit answer")
	}
	audit := ws + "/audit?limit=1"
	call(403, "GET", audit, team, "", "", nil)
	page := call(200, "GET", audit, manager, "", "", nil)
	row := page["items"].([]any)[0].(object)
	if len(row) != 4 || len(row["actorRef"].(string)) != 64 || row["operationId"] == nil || row["action"] == nil || row["at"] == nil {
		t.Fatal("unsafe audit projection")
	}
	next := audit + "&cursor=" + page["nextCursor"].(string)
	call(400, "GET", next+"x", manager, "", "", nil)
	if call(200, "GET", next, manager, "", "", nil)["items"].([]any)[0].(object)["operationId"] == row["operationId"] {
		t.Fatal("repeated audit event")
	}
}

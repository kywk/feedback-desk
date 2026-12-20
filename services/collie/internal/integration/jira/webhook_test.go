package jira

import "testing"

func TestUnambiguousJSON(t *testing.T) {
	for _, raw := range []string{
		`{"issue":{"status":1,"\u017Ftatus":2}}`,
		`[{"Key":1,"Key":2}]`,
		`{"Σ":1,"ς":2}`,
	} {
		if UnambiguousJSON([]byte(raw)) {
			t.Errorf("accepted %s", raw)
		}
	}
	if !UnambiguousJSON([]byte(`[{"key":"ſ"},{"Key":"s"}]`)) {
		t.Error("independent objects rejected")
	}
}

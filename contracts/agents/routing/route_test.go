package routing

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestMatrix(t *testing.T) {
	raw, err := os.ReadFile("../operations.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct{ Sources map[string][]string }
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"managed", "external", "corgi", "", "legacy"} {
		for _, protocol := range []string{"responses", "chat_completions", "mcp", "bridge", "a2a_1.0", "", "poll"} {
			got, ok := Resolve(source, protocol)
			if ok != slices.Contains(spec.Sources[source], protocol) || ok != (got.Executor != "" && got.ConnectionKind != "") {
				t.Errorf("unexpected %s/%s: %+v", source, protocol, got)
			}
		}
	}
	for source, want := range map[string]Route{"external": {ExternalA2A, "a2a"}, "corgi": {Corgi, "corgi"}} {
		if got, _ := Resolve(source, "a2a_1.0"); got != want {
			t.Errorf("%s: %+v", source, got)
		}
	}
}

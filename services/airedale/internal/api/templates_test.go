package api

import "testing"

func TestTemplateDefaults(t *testing.T) {
	route := object{"role": "qa", "mode": "external_a2a"}
	defaults := func() object {
		return object{
			"routes": []object{route}, "analysisTriggers": []string{"manual"},
			"minimumConfidence": 0.85, "riskCeiling": "low",
			"repositorySelection": []string{"module", "keyword"},
			"buildCommands":       []string{"go build ./..."}, "testCommands": []string{"make test"},
			"repair": "proposal", "mergeRequest": "draft", "notifications": []string{},
		}
	}
	validateTemplateDefaults(defaults())
	for _, tc := range []struct {
		name, field string
		value       any
		status      int
	}{
		{"members", "members", []string{"synthetic"}, 400},
		{"grants", "grants", []string{}, 400},
		{"credential", "routes", []object{{"role": "qa", "mode": "hosted_llm", "secretId": "synthetic"}}, 400},
		{"duplicate route", "routes", []object{route, route}, 400},
		{"empty routes", "routes", []object{}, 400},
		{"confidence type", "minimumConfidence", "0.85", 400},
		{"confidence range", "minimumConfidence", 1.1, 400},
		{"trigger", "analysisTriggers", []string{}, 400},
		{"selection", "repositorySelection", []string{"module", "module"}, 400},
		{"notification", "notifications", []string{"unknown"}, 400},
		{"repair", "repair", "automatic", 400},
		{"duplicate command", "testCommands", []string{"pytest", "pytest"}, 400},
		{"environment", "buildCommands", []string{"make build TOKEN=synthetic"}, 422},
		{"shell", "testCommands", []string{"make test && echo synthetic"}, 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := defaults()
			m[tc.field] = tc.value
			defer func() {
				f, ok := recover().(failure)
				if !ok || statusOf(f.err) != tc.status {
					t.Fatalf("expected rejection with %d, got %v", tc.status, f.err)
				}
			}()
			validateTemplateDefaults(m)
		})
	}
}

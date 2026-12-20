package template

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPolicyBoundary(t *testing.T) {
	const body = `{"name":"Basic","defaults":{"routes":[{"role":"pm","mode":"hosted_llm"}],"analysisTriggers":["manual"],"minimumConfidence":0,"riskCeiling":"low","repositorySelection":["module"],"buildCommands":["go build ./..."],"testCommands":[],"repair":"disabled","mergeRequest":"disabled","notifications":[]}}`
	for _, c := range []struct {
		from, to string
		want     error
	}{
		{"", "", nil},
		{`"role"`, `"role":"qa","role"`, invalid},
		{`"name"`, `"Name"`, badInput},
		{`"mode"`, `"secretRef":"demo","mode"`, badInput},
		{`"defaults"`, `"members":[],"defaults"`, badInput},
		{`"minimumConfidence":0,`, "", badInput},
		{`"minimumConfidence":0`, `"minimumConfidence":1.01`, badInput},
		{`["manual"]`, `["manual","manual"]`, badInput},
		{`"notifications":[]`, `"notifications":null`, badInput},
		{"go build ./...", "go build ./...; echo $TOKEN", badInput},
		{"go build ./...", "curl https://demo:demo@example.invalid", badInput},
		{"go build ./...", "make build --password demo", badInput},
		{"go build ./...", "make build\\nmake test", badInput},
	} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(strings.Replace(body, c.from, c.to, 1)))
		if _, e := parse(r); e != c.want {
			t.Errorf("replacement %q: got %v want %v", c.to, e, c.want)
		}
	}
}

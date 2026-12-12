package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"collie/internal/corgi"
)

func TestRoles(t *testing.T) {
	raw, err := os.ReadFile("../../contracts/agent-results/roles.json")
	var roles map[string]struct{ Input, Output json.RawMessage }
	if err != nil || json.Unmarshal(raw, &roles) != nil || len(roles) != 4 {
		t.Fatal("role fixtures")
	}
	for role, pair := range roles {
		r := corgi.Request{Ref: corgi.Ref{Binding: corgi.Binding{Role: role, TicketRef: "tk_12", InputRevision: "42"}}, Input: pair.Input}
		d, e := ValidateResult(r, pair.Output, Limits{})
		if e != nil || d.Route != map[string]string{"pm": "ask", "rd": "candidate", "reviewer": "pass", "qa": "passed"}[role] {
			t.Fatal(role, d, e)
		}
		for _, bad := range [][]byte{
			bytes.Replace(pair.Output, []byte(`"42"`), []byte(`"41"`), 1),
			bytes.Replace(pair.Output, []byte(`"1.0"`), []byte(`"2.0"`), 1),
			bytes.Replace(pair.Output, []byte(`"role"`), []byte(`"role":"pm","role"`), 1),
			bytes.Replace(pair.Output, []byte(`"summary"`), []byte(`"approval"`), 1),
			bytes.Replace(pair.Output, []byte(`"evidence_refs":`), []byte(`"evidence_refs":["outside"],"extra":`), 1),
		} {
			if _, e = ValidateResult(r, bad, Limits{}); e == nil {
				t.Errorf("%s accepted invalid output", role)
			}
		}
		for _, field := range []string{"evidence_refs", "diff_refs", "run_refs", "repositories"} {
			o := parse(pair.Output)
			if o[field] == nil {
				continue
			}
			o[field] = json.RawMessage(`["outside"]`)
			bad, _ := json.Marshal(o)
			if _, e = ValidateResult(r, bad, Limits{}); e == nil {
				t.Errorf("%s accepted unauthorized %s", role, field)
			}
		}
		for k := range parse(pair.Input) {
			if k == "rounds_used" || k == "deployment_ref" {
				continue
			}
			o := parse(pair.Input)
			delete(o, k)
			bad, _ := json.Marshal(o)
			if ValidateInput(r.Binding, bad) == nil {
				t.Errorf("%s missing %s", role, k)
			}
		}
		if role == "pm" {
			if d, e = ValidateResult(r, pair.Output, Limits{RoundsUsed: 2}); e != nil || d.Route != "handoff" {
				t.Fatal(d, e)
			}
		}
		if role == "rd" {
			for _, tc := range []struct {
				scores string
				route  string
			}{{"11110", "collect"}, {"11111", "review"}, {"22210", "review"}, {"22220", "collect"}, {"22211", "candidate"}, {"22222", "candidate"}} {
				o := parse(pair.Output)
				a := parse(o["assessment"])
				i := 0
				for k, v := range a {
					f := parse(v)
					f["score"] = json.RawMessage(tc.scores[i : i+1])
					a[k], _ = json.Marshal(f)
					i++
				}
				o["assessment"], _ = json.Marshal(a)
				out, _ := json.Marshal(o)
				if d, e = ValidateResult(r, out, Limits{}); e != nil || d.Route != tc.route {
					t.Error(tc, d, e)
				}
			}
		}
	}
}

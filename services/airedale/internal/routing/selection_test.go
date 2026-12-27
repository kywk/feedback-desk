package routing

import "testing"

func TestRoutingEngineeringGrants(t *testing.T) {
	caps := []string{"text", "structured", "read", "modify", "test"}
	read := Candidate{DataLevel: "development", RepositoryIDs: []string{"repo"}, Tools: []string{"read"}}
	repair := read
	repair.Tools = []string{"read", "modify", "test"}
	for _, role := range []string{"rd", "reviewer", "qa"} {
		if !read.permits(role, caps, "execution") || read.permits(role, caps, "consultation") ||
			read.permits(role, []string{"text", "read"}, "execution") || read.permits(role, caps[:2], "execution") {
			t.Fatalf("%s must support structured execution and read", role)
		}
		if repair.permits(role, caps, "execution") != (role == "rd") || repair.permits(role, caps[:4], "execution") {
			t.Fatalf("incorrect repair grant for %s", role)
		}
		for _, invalid := range []Candidate{
			{DataLevel: "basic", RepositoryIDs: read.RepositoryIDs, Tools: read.Tools},
			{DataLevel: "development", Tools: read.Tools},
			{DataLevel: "development", RepositoryIDs: read.RepositoryIDs},
			{DataLevel: "development", RepositoryIDs: read.RepositoryIDs, Tools: []string{"read", "command"}},
		} {
			if invalid.permits(role, append(caps, "command"), "execution") {
				t.Fatalf("%s accepted unsafe scope", role)
			}
		}
	}
	if read.permits("pm", caps, "execution") || (policy{stage: "repair"}).eligible(Selection{Tools: read.Tools}) {
		t.Fatal("scope expanded beyond stage")
	}
}

func TestRoutingStageAndPolicy(t *testing.T) {
	for stage, owner := range map[string]string{"analysis": "rd", "repair": "rd", "plan": "reviewer", "diff": "reviewer", "qa": "qa", "unknown": ""} {
		for _, role := range []string{"rd", "reviewer", "qa"} {
			if validStage(role, stage) != (role == owner) {
				t.Fatalf("%s/%s", role, stage)
			}
			p := policy{role: role, routes: []route{{Role: owner, DefinitionID: "def", Enabled: true}, {Role: role, DefinitionID: "disabled"}}}
			if p.allowed("def") != (role == owner) || p.allowed("disabled") || p.allowed("missing") {
				t.Fatalf("incorrect route for %s", role)
			}
		}
	}
}

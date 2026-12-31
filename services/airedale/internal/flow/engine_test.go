package flow

import (
	"encoding/json"
	"testing"
)

func TestConditionsAndRoutes(t *testing.T) {
	var f Definition
	if err := json.Unmarshal([]byte(`{"nodes":[{"nodeId":"pick","kind":"branch"},{"nodeId":"one","kind":"end"},{"nodeId":"two","kind":"end"}],
 "edges":[{"from":"pick","to":"one","event":"complete","priority":9},{"from":"pick","to":"two","event":"complete","priority":1,
 "condition":{"operator":"and","conditions":[{"operator":"equals","field":"priority","value":"P0"},
 {"operator":"or","conditions":[{"artifact":"test"},{"operator":"in","field":"result","values":["ok","done"]}]}]}}]}`), &f); err != nil {
		t.Fatal(err)
	}
	x := Facts{Priority: "P0"}
	if f.Resolve("pick", x).NodeID != "one" {
		t.Fatal("missing result")
	}
	x.Result = "ok"
	if f.Resolve("pick", x).NodeID != "two" {
		t.Fatal("priority")
	}
	f.Edges[0].Priority = 1
	if f.Resolve("pick", x).Kind != "" {
		t.Fatal("ambiguous branch")
	}
	f.Edges[0].To = "pick"
	if f.Resolve("pick", Facts{}).Kind != "" {
		t.Fatal("unbounded branch cycle")
	}
}

func TestOutputVerification(t *testing.T) {
	result := map[string]any{"changes": "diff", "tests": "ok"}
	output := Output{Source: "changes", Format: "diff", Verification: "evidence"}
	if output.Present(result, true) {
		t.Fatal("no evidence")
	}
	result["evidenceIds"] = []string{"e"}
	if !output.Present(result, false) {
		t.Fatal("verified diff")
	}
	output = Output{Source: "tests", Format: "test_report", Verification: "human_review"}
	if output.Present(result, false) || !output.Present(result, true) {
		t.Fatal("review bypass")
	}
	output.Source = "changes"
	if output.Present(result, true) {
		t.Fatal("format mismatch")
	}
}

func TestSelectPriorityAndForkOrder(t *testing.T) {
	f := Definition{Nodes: []Node{{NodeID: "pick", Kind: "branch"}}, Edges: []Edge{
		{From: "pick", Event: "complete", To: "a", Priority: 9},
		{From: "pick", Event: "complete", To: "b", Priority: 9},
		{From: "pick", Event: "complete", To: "best", Priority: 1},
		{From: "pick", Event: "complete", To: "hidden", Condition: &Condition{Artifact: "absent"}},
		{From: "pick", Event: "skip", To: "other"},
		{From: "elsewhere", Event: "complete", To: "other"},
	}}
	if got := f.Select("pick", "complete", Facts{}); len(got) != 1 || got[0].To != "best" {
		t.Fatalf("late winner: %v", got)
	}
	f.Nodes[0].Kind = "fork"
	if got := f.Select("pick", "complete", Facts{}); len(got) != 3 || got[0].To != "best" || got[1].To != "a" || got[2].To != "b" {
		t.Fatalf("stable fork order: %v", got)
	}
	if f.Select("pick", "approve", Facts{}) != nil {
		t.Fatal("expected nil without matches")
	}
}

func BenchmarkSelectBranch(b *testing.B) {
	f := Definition{Nodes: []Node{{NodeID: "pick", Kind: "branch"}}}
	for i := int64(64); i > 0; i-- {
		f.Edges = append(f.Edges, Edge{From: "pick", Event: "complete", Priority: i})
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := f.Select("pick", "complete", Facts{}); len(got) != 1 || got[0].Priority != 1 {
			b.Fatal(got)
		}
	}
}

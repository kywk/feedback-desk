package agent

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

func fixture(t *testing.T, role string) (Task, Grant, json.RawMessage) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/agents/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	var examples map[string]struct{ Input, Output json.RawMessage }
	if err = json.Unmarshal(raw, &examples); err != nil {
		t.Fatal(err)
	}
	ex := examples[role]
	task := Task{Request: Request{Task: "task_ref-" + role, Authorization: "g", Input: ex.Input, Required: []string{"text"}, Deadline: time.Unix(300, 0), MaxTokens: 10, MaxCost: 20}, Attempt: "attempt_ref-" + role, Lease: 1, State: "running", Until: time.Unix(90, 0)}
	g := Grant{Workspace: true, Source: true, Egress: true, Digest: "g", Capabilities: []string{"text"}, References: []string{"e1", "e2", "r1", "d1", "v1", "req1", "build1"}}
	task.Route = Route{Source: "managed", Protocol: "responses"}
	return task, g, ex.Output
}

func TestRoleContracts(t *testing.T) {
	for _, role := range []string{"pm", "rd", "reviewer", "qa"} {
		a, g, out := fixture(t, role)
		if !validInput(a, g) || !validResult(a, out, g) {
			t.Fatal(role)
		}
		for source, modes := range protocols {
			for _, mode := range modes {
				a.Route = Route{Source: source, Protocol: mode}
				if source == "external" {
					a.Route.Instance = "bridge1"
				}
				if !a.allowed(g, Event{}) {
					t.Fatal(role, source, mode)
				}
			}
		}
		for _, key := range []string{"role", "input_revision", "policy_revision", "instruction_revision", "task_ref", "attempt_ref", "extra", "evidence_refs"} {
			p := parse(out)
			p[key] = "wrong"
			raw, _ := json.Marshal(p)
			if validResult(a, raw, g) {
				t.Fatal(role, key)
			}
		}
	}
}

func TestExpiredRequiresTrustedLookup(t *testing.T) {
	a, g, out := fixture(t, "pm")
	now := time.Unix(90, 0)
	e := Event{Action: "completed", Attempt: a.Attempt, Lease: 1, Result: out, Proof: "p", External: "x", Context: "c"}
	if a.advance(now, e, g) != nil || a.State != "reconciling" || a.Result != nil {
		t.Fatal("late result")
	}
	if a.advance(now, e, g) != ErrConflict {
		t.Fatal("late replay")
	}
	e.Action = "found_completed"
	if a.advance(now, e, g) != nil || a.State != "completed" {
		t.Fatal("verified lookup")
	}
	if a.advance(now, e, g) != ErrConflict {
		t.Fatal("terminal replay")
	}
}

func TestRevocationBudgetAndStop(t *testing.T) {
	for _, kind := range []string{"revoked", "budget", "deadline", "policy", "egress"} {
		a, g, out := fixture(t, "pm")
		now := time.Unix(30, 0)
		e := Event{Action: "completed", Attempt: a.Attempt, Lease: 1, Result: out, Proof: "p", External: "x", Context: "c"}
		switch kind {
		case "revoked":
			g.Source = false
		case "budget":
			e.Tokens = 11
		case "deadline":
			now = a.Deadline
		case "policy":
			g.Digest = "changed"
		case "egress":
			g.Egress = false
		}
		if a.advance(now, e, g) != nil || a.State != "cancelling" || a.Result != nil {
			t.Fatal(kind)
		}
		e.Action = "unknown"
		if a.advance(now, e, g) != nil || a.State != "cancelling" {
			t.Fatal("lost stop")
		}
		e.Action = "cancelled"
		if a.advance(now, e, g) != ErrInvalid {
			t.Fatal("missing reclamation")
		}
	}
}

func TestToolScope(t *testing.T) {
	a, g, _ := fixture(t, "rd")
	a.Required = []string{"modify"}
	a.Route.Tools = a.Required
	if a.allowed(g, Event{}) {
		t.Fatal("capability")
	}
	g.Capabilities = a.Required
	g.Repositories = map[string][]string{"web": {"modify"}}
	if a.allowed(g, Event{}) {
		t.Fatal("analysis cannot modify")
	}
	p := parse(a.Input)
	p["stage"] = "repair"
	p["approval_ref"] = "approval"
	a.Input, _ = json.Marshal(p)
	if a.allowed(g, Event{}) {
		t.Fatal("approval not verified")
	}
	g.Approval = true
	e := Event{Action: "tool", Tool: "modify", Repository: "web", OperationKey: "k", ArgumentsDigest: "hash"}
	if !a.allowed(g, e) {
		t.Fatal("approved repair")
	}
	e.Repository = "other"
	if a.allowed(g, e) {
		t.Fatal("outside repository")
	}
	g.Repositories["web"] = []string{"read"}
	if a.allowed(g, Event{}) {
		t.Fatal("readonly")
	}
}

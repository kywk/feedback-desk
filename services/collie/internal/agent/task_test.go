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
		for source, modes := range map[string][]string{"managed": {"responses", "chat_completions"}, "external": {"mcp", "bridge", "a2a_1.0"}, "corgi": {"a2a_1.0"}} {
			for _, mode := range modes {
				a.Route = Route{Source: source, Protocol: mode}
				if a.Route.Claim() {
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

func TestRuleLimits(t *testing.T) {
	a, g, out := fixture(t, "rd")
	c := Candidate{Level: "basic"}
	c.Budget.TokenLimit, c.Budget.CostLimit = a.MaxTokens, a.MaxCost
	c.Conditions.TicketTypes = []string{"bug"}
	c.Conditions.RepositoryIds = []string{"web", "api"}
	c.Conditions.Capabilities = []string{"text"}
	if !c.matches("bug", []string{"web"}) || c.matches("change", []string{"web"}) || c.matches("bug", nil) || c.matches("bug", []string{"web", "other"}) {
		t.Fatal("conditions")
	}
	p := parse(a.Input)
	p["evidence_refs"] = []string{"e1"}
	a.Input, _ = json.Marshal(p)
	if c.permits(a, a.Route, g.Capabilities) {
		t.Fatal("basic evidence")
	}
	c.Level = "deep"
	if !c.permits(a, a.Route, g.Capabilities) || c.permits(a, a.Route, nil) {
		t.Fatal("deep capabilities")
	}
	a.Required = []string{"read"}
	if c.permits(a, a.Route, g.Capabilities) {
		t.Fatal("deep tool")
	}
	c.Level = "development"
	if c.permits(a, a.Route, g.Capabilities) {
		t.Fatal("missing required capability")
	}
	g.Capabilities = append(g.Capabilities, "read")
	c.Conditions.Capabilities = g.Capabilities
	if !c.permits(a, a.Route, g.Capabilities) {
		t.Fatal("development")
	}
	c.Budget.TokenLimit--
	if c.permits(a, a.Route, g.Capabilities) {
		t.Fatal("budget")
	}
	a.Route = Route{Source: "external", Protocol: "a2a_1.0", Instance: "unexpected"}
	a.Required = []string{"text"}
	if a.allowed(g, Event{}) || validResult(a, append([]byte(`{"role":"pm",`), out[1:]...), g) {
		t.Fatal("ambiguous result or paired A2A")
	}
}

func TestStopRequiresIndependentEvidence(t *testing.T) {
	a, g, _ := fixture(t, "pm")
	a.cancel("requested")
	e := Event{Attempt: a.Attempt, Lease: a.Lease, Action: "cancelled", External: "remote", Context: "ctx", Proof: "receipt"}
	for _, release := range []string{"", "stop", "release"} {
		e.Release = release
		if release != "" {
			e.Stop = "stop"
		}
		err := a.advance(time.Unix(10, 0), e, g)
		if release == "release" {
			if err != nil || a.State != "cancelled" {
				t.Fatal(err, a.State)
			}
		} else if err != ErrInvalid || a.State != "cancelling" {
			t.Fatal("missing or reused evidence")
		}
	}
}

func TestUnacceptedRequiresRecoveryAndNoRemoteTask(t *testing.T) {
	a, g, _ := fixture(t, "pm")
	a.Route = Route{Source: "corgi", Protocol: "a2a_1.0"}
	a.State = "reconciling"
	e := Event{Action: "unaccepted", Proof: "proof", OperationKey: a.Attempt, Attempt: a.Attempt, Lease: a.Lease}
	now := time.Unix(400, 0)
	if b := a; b.advance(now, e, g) == nil {
		t.Fatal("no recovery grant")
	}
	g = Grant{Workspace: true, Recovery: true}
	for _, state := range []string{"reconciling", "cancelling", "dispatched"} {
		b := a
		b.State = state
		if b.advance(now, e, g) != nil || b.State != "failed" || b.Reason != "unaccepted" || b.Stop != "" || b.Release != "" || b.Proof != e.Proof {
			t.Fatal("not settled", state)
		}
	}
	for _, bad := range []func(*Task, *Event){
		func(t *Task, e *Event) { t.External = "remote" },
		func(t *Task, e *Event) { e.Stop = "stop" },
		func(t *Task, e *Event) { e.Result = []byte("{}") },
		func(t *Task, e *Event) { e.Cost++ },
		func(t *Task, e *Event) { t.Route.Source = "external" },
		func(t *Task, e *Event) { e.Proof = "" },
	} {
		b, v := a, e
		bad(&b, &v)
		if b.advance(now, v, g) == nil {
			t.Fatal("invalid disposition accepted")
		}
	}
}

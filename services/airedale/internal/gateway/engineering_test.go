package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"airedale/internal/engineering/roles"
	"github.com/kywk/rudy"
	"github.com/kywk/rudy/model"
	rt "github.com/kywk/rudy/rudytest"
)

const (
	ticketID  = "00000000-0000-7000-8000-000000000001"
	taskID    = "00000000-0000-7000-8000-000000000002"
	attemptID = "00000000-0000-7000-8000-000000000003"
	diffID    = "00000000-0000-7000-8000-000000000004"
	runID     = "00000000-0000-7000-8000-000000000005"
)

func engineeringRequest(t *testing.T, r Request, role string) (Request, string) {
	t.Helper()
	in := roles.Input{Role: role, TicketRef: ticketID, TaskRef: taskID, AttemptRef: attemptID, InputRevision: "i1", PolicyRevision: "1", InstructionRevision: "engineering-v1", Summary: "合成需求", EvidenceRefs: []string{runID}}
	out := map[string]any{"schema_version": "1.0", "role": role, "task_ref": taskID, "attempt_ref": attemptID, "input_revision": "i1", "policy_revision": "1", "instruction_revision": "engineering-v1", "summary": "合成結果", "evidence_refs": in.EvidenceRefs}
	switch role {
	case "reviewer":
		in.Stage, in.RequirementRef, in.DiffRefs, in.VerificationRefs = "diff", ticketID, []string{diffID}, []string{runID}
		out["verdict"], out["findings"], out["diff_refs"] = "blocked", []string{"缺少紀錄"}, in.DiffRefs
	case "qa":
		in.Stage, in.AcceptanceCriteria, in.RunRefs = "qa", []string{"驗收"}, []string{runID}
		out["outcome"], out["coverage"], out["gaps"], out["run_refs"] = "passed", in.AcceptanceCriteria, []string{}, in.RunRefs
	case "rd":
		in.Stage, in.Repositories, in.AcceptanceCriteria = "analysis", []string{diffID}, []string{"驗收"}
		out["stage"], out["repositories"], out["acceptance_criteria"] = in.Stage, in.Repositories, in.AcceptanceCriteria
		out["root_cause"], out["risk_level"] = "原因", "R1"
		out["proposed_changes"], out["verification_plan"] = []string{"方案"}, []string{"測試"}
		assessment := map[string]any{}
		for _, key := range []string{"cause_or_requirement", "implementation", "impact", "scope_and_checks", "verification"} {
			assessment[key] = map[string]any{"score": 2, "reason": "依據", "evidence_refs": in.EvidenceRefs}
		}
		out["assessment"] = assessment
	}
	raw, err := roles.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	r.Role, r.Input, r.AttemptID = role, raw, attemptID
	result, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return r, string(result)
}

func TestManagedEngineering(t *testing.T) {
	for _, protocol := range []rudy.Protocol{rudy.Responses, rudy.ChatCompletions} {
		for _, role := range []string{"rd", "reviewer", "qa"} {
			t.Run(string(protocol)+"/"+role, func(t *testing.T) {
				m := rt.NewModel(t, protocol)
				r, answer := engineeringRequest(t, request(m.Source(), "managed"), role)
				g := Client{}
				cat, err := g.Discover(t.Context(), r.Connection)
				if err != nil || len(cat.Targets) != 1 || !slices.Contains(cat.Targets[0].Roles, role) || !slices.Contains(cat.Targets[0].Capabilities, "read") {
					t.Fatal("catalog", err)
				}
				m.Reply(rt.ModelReply{Text: answer, InputTokens: new(int64(20)), OutputTokens: new(int64(5))})
				out, err := g.Dispatch(t.Context(), r)
				if err != nil || out.Status != "completed" || string(out.Output) != answer || out.Tokens == nil || *out.Tokens != 25 {
					t.Fatal(out.Status, err)
				}
				body := string(m.Requests(rt.Inference)[0].Body)
				if !strings.Contains(body, `"type":"json_object"`) || strings.Contains(body, `"tools"`) || strings.Contains(body, "以 PM") || !strings.Contains(body, "禁止呼叫工具") {
					t.Fatal("role or tools")
				}
				for _, bad := range []string{strings.Replace(answer, attemptID, ticketID, 1), strings.Replace(answer, "合成結果", r.Connection.Secret, 1), strings.Replace(answer, "{", `{"tools":[],`, 1)} {
					if r.acceptOutput([]byte(bad)) {
						t.Fatal("unsafe result")
					}
				}
			})
		}
	}
}

func TestEngineeringDenied(t *testing.T) {
	m := rt.NewModel(t, rudy.Responses)
	r, _ := engineeringRequest(t, request(m.Source(), "managed"), "qa")
	g := Client{}
	for _, mutate := range []func(*Request){
		func(x *Request) { x.Role = "reviewer" },
		func(x *Request) { x.AttemptID = taskID },
		func(x *Request) { x.Input = []byte(strings.Replace(string(x.Input), "{", `{"tools":["modify"],`, 1)) },
		func(x *Request) {
			x.Input = []byte(strings.Replace(string(x.Input), "合成需求", x.Connection.Secret, 1))
		},
	} {
		x := r
		mutate(&x)
		if out, err := g.Dispatch(t.Context(), x); err != ErrDenied || out.Status != "unsent" {
			t.Fatal("accepted unsafe input")
		}
	}
	if m.Count(rt.Models)+m.Count(rt.Inference) != 0 {
		t.Fatal("contact before validation")
	}
	m.Reply(rt.ModelReply{ToolCalls: []model.ToolCall{{ID: "call", Name: "modify", Arguments: "{}"}}, InputTokens: new(int64(10)), OutputTokens: new(int64(2))})
	if out, err := g.Dispatch(t.Context(), r); err != ErrUnknown || out.Output != nil || out.Tokens == nil || m.Count(rt.Inference) != 1 {
		t.Fatal("tool call or retry", err)
	}
	a := rt.NewAgent(t, rudy.A2AHTTPJSON)
	external, _ := engineeringRequest(t, request(a.Source(), "external"), "qa")
	cat, err := g.Discover(t.Context(), external.Connection)
	if err != nil || !slices.Equal(cat.Targets[0].Roles, []string{"pm"}) {
		t.Fatal("consultation roles")
	}
	external.Connection.CardDigest = cat.Targets[0].CardDigest
	if out, _ := g.Dispatch(t.Context(), external); out.Status != "unsent" {
		t.Fatal("consultation dispatch")
	}
	if out, _ := g.Reconcile(t.Context(), external); out.Status != "unknown" {
		t.Fatal("consultation query")
	}
	if a.Count(rt.Send)+a.Count(rt.Lookup) != 0 {
		t.Fatal("external execution")
	}
}

func TestEngineeringReconciliation(t *testing.T) {
	a, r := bound(t)
	r, answer := engineeringRequest(t, r, "reviewer")
	a.Reply(rt.CorgiReply{TaskReply: rt.TaskReply{Data: json.RawMessage(answer)}, Usage: &rt.CorgiUsage{InputTokens: new(int64(3)), OutputTokens: new(int64(4)), EstimatedCost: "0.01", Currency: "USD", ModelProfile: "test"}})
	a.Fail(rt.Send, rt.LoseResponse())
	g := Client{}
	if out, err := g.Dispatch(t.Context(), r); err != ErrUnknown || out.Status != "unknown" {
		t.Fatal("lost", out.Status, err)
	}
	out, err := g.Reconcile(t.Context(), r)
	if err != nil || out.Status != "completed" || out.ExecutionRef == "" || out.Tokens == nil || *out.Tokens != 7 || a.Count(rt.Send) != 1 {
		t.Fatal("recover", out.Status, err)
	}
	r.ExecutionRef = out.ExecutionRef
	r.DefinitionID = "another"
	if out, err = g.Cancel(t.Context(), r); err != ErrUnknown || out.Stopped || a.Count(rt.Cancel) != 0 {
		t.Fatal("changed definition")
	}
}

func TestRepairAndReviewScope(t *testing.T) {
	r := Request{Connection: Connection{Kind: "managed", Secret: "synthetic-key"}}
	rd, answer := engineeringRequest(t, r, "rd")
	in, err := roles.Decode(rd.Input)
	if err != nil {
		t.Fatal(err)
	}
	in.Stage = "repair"
	if _, err = roles.Encode(in); err == nil {
		t.Fatal("repair without approval")
	}
	in.ApprovalRef = ticketID
	rd.Input, err = roles.Encode(in)
	if err != nil || !rd.engineeringInput() {
		t.Fatal("repair input", err)
	}
	repair := strings.Replace(answer, `"stage":"analysis"`, `"stage":"repair"`, 1)
	if rd.acceptOutput([]byte(repair)) {
		t.Fatal("missing patch")
	}
	repair = strings.Replace(repair, "{", `{"diff_refs":["`+runID+`"],`, 1)
	if !rd.acceptOutput([]byte(repair)) {
		t.Fatal("repair response")
	}
	review, answer := engineeringRequest(t, r, "reviewer")
	if review.acceptOutput([]byte(strings.Replace(answer, diffID, ticketID, 1))) {
		t.Fatal("wrong diff")
	}
	review.Input = []byte(strings.Replace(string(review.Input), diffID, attemptID, 1))
	if review.engineeringInput() {
		t.Fatal("self review")
	}
}

package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// Synthetic runs have no tools, repository access, tests or real evidence.
// Accept only role outputs that can be supported by the fixed sample.
func sampleResult(input, raw json.RawMessage) bool {
	var in, r Object
	if !utf8.Valid(raw) || json.Unmarshal(input, &in) != nil || json.Unmarshal(raw, &r) != nil {
		return false
	}
	for _, k := range strings.Fields("schema_version role task_ref attempt_ref input_revision policy_revision instruction_revision") {
		if r[k] != in[k] {
			return false
		}
		delete(r, k)
	}
	text := func(v any) bool {
		s, ok := v.(string)
		return ok && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 2048
	}
	list := func(v any, allowed ...string) bool {
		a, ok := v.([]any)
		seen := map[string]bool{}
		for _, x := range a {
			if !text(x) || seen[x.(string)] || allowed != nil && !slices.Contains(allowed, x.(string)) {
				return false
			}
			seen[x.(string)] = true
		}
		return ok
	}
	empty := func(v any) bool { a, ok := v.([]any); return ok && len(a) == 0 }
	if !text(r["summary"]) || !empty(r["evidence_refs"]) {
		return false
	}
	delete(r, "summary")
	delete(r, "evidence_refs")
	one := func(k, options string) bool {
		s, ok := r[k].(string)
		return ok && slices.Contains(strings.Fields(options), s)
	}
	switch in["role"] {
	case "pm":
		if !one("classification", "explanation needs_information bug change_request environment data duplicate unclassified") || !one("next_action", "reply ask technical_analysis handoff") || !list(r["questions"]) || (r["next_action"] == "ask") == empty(r["questions"]) || r["next_action"] == "reply" && !text(r["reply_draft"]) {
			return false
		}
		for k, v := range r {
			switch k {
			case "classification", "next_action", "questions":
			case "reply_draft", "title", "expected", "actual", "impact", "urgency":
				if !text(v) {
					return false
				}
			case "steps", "missing", "suggested_repositories":
				if !list(v) {
					return false
				}
			default:
				return false
			}
		}
		return true
	case "qa":
		return one("outcome", "failed inconclusive plan") && list(r["coverage"]) && list(r["gaps"]) && (len(r) == 3 || len(r) == 4 && empty(r["run_refs"]))
	case "reviewer":
		return len(r) == 3 && one("verdict", "pass changes_requested blocked") && list(r["findings"]) && list(r["diff_refs"], "synthetic-diff") && !empty(r["diff_refs"])
	case "rd":
		for _, k := range []string{"pending_decisions", "acceptance_criteria", "diff_refs"} {
			if v, ok := r[k]; ok && (!list(v) || k == "diff_refs" && !empty(v)) {
				return false
			}
			delete(r, k)
		}
		if v, ok := r["root_cause"]; ok && !text(v) {
			return false
		}
		delete(r, "root_cause")
		a, _ := r["assessment"].(Object)
		if len(r) != 6 || len(a) != 5 || r["stage"] != "analysis" || !one("risk_level", "R0 R1 R2 R3 R4") || !list(r["repositories"], "synthetic-counter") || !list(r["verification_plan"]) || !list(r["proposed_changes"]) {
			return false
		}
		for _, k := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
			f, _ := a[k].(Object)
			score, ok := f["score"].(float64)
			if len(f) != 3 || !ok || score != 0 && score != 1 && score != 2 || !text(f["reason"]) || !empty(f["evidence_refs"]) {
				return false
			}
		}
		return true
	}
	return false
}

package agent

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

type payload map[string]any

// Reject duplicate names before jsonb or encoding/json can collapse them.
func unambiguous(d *json.Decoder, depth int) bool {
	if depth > 8 {
		return false
	}
	tok, err := d.Token()
	if err != nil {
		return false
	}
	if tok != json.Delim('{') && tok != json.Delim('[') {
		return true
	}
	seen := map[string]bool{}
	for d.More() {
		if tok == json.Delim('{') {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return false
			}
			seen[name] = true
		}
		if !unambiguous(d, depth+1) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}

func parse(raw json.RawMessage) payload {
	var p payload
	if !utf8.Valid(raw) || !unambiguous(json.NewDecoder(bytes.NewReader(raw)), 0) || json.Unmarshal(raw, &p) != nil {
		return nil
	}
	return p
}
func text(v any) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 2048
}
func list(v any, nonempty bool, allowed []string) bool {
	a, ok := v.([]any)
	if !ok || nonempty && len(a) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, x := range a {
		if !text(x) {
			return false
		}
		s := x.(string)
		if seen[s] || allowed != nil && !slices.Contains(allowed, s) {
			return false
		}
		seen[s] = true
	}
	return true
}

// fields checks a closed object. ? optional, * list, + nonempty list.
// Special fields (prefixed with @) are validated by the role branch.
func (p payload) fields(spec string) bool {
	n := 0
	for _, f := range strings.Fields(spec) {
		optional := strings.HasPrefix(f, "?")
		f = strings.TrimPrefix(f, "?")
		v, ok := p[strings.TrimLeft(f, "*+@")]
		if !ok {
			if optional {
				continue
			}
			return false
		}
		n++
		switch f[0] {
		case '@':
		case '*', '+':
			if !list(v, f[0] == '+', nil) {
				return false
			}
		default:
			if !text(v) {
				return false
			}
		}
	}
	return len(p) == n
}

const common = "schema_version role input_revision summary *evidence_refs task_ref attempt_ref policy_revision instruction_revision "

func (p payload) one(key, values string) bool {
	s, ok := p[key].(string)
	return ok && slices.Contains(strings.Fields(values), s)
}
func validInput(t Task, g Grant) bool {
	p := parse(t.Input)
	if p["schema_version"] != "1.0" || p["task_ref"] != t.Task || p["attempt_ref"] != t.Attempt || !list(p["evidence_refs"], false, append([]string{}, g.References...)) {
		return false
	}
	refs := append([]string{}, g.References...)
	for _, key := range []string{"diff_refs", "run_refs", "verification_refs"} {
		if v, ok := p[key]; ok && !list(v, false, refs) {
			return false
		}
	}
	for _, key := range []string{"requirement_ref", "deployment_ref"} {
		if v, ok := p[key]; ok && (!text(v) || !slices.Contains(refs, v.(string))) {
			return false
		}
	}
	spec := common + "ticket_ref "
	switch p["role"] {
	case "pm":
		if v, ok := p["rounds_used"]; ok {
			n, ok := v.(float64)
			if !ok || n < 0 || float64(int(n)) != n {
				return false
			}
		}
		return p.fields(spec + "?@rounds_used")
	case "rd":
		return p.fields(spec+"+repositories *acceptance_criteria stage ?approval_ref") && p.one("stage", "analysis repair") && (p["stage"] != "repair" || text(p["approval_ref"]))
	case "reviewer":
		return p.fields(spec + "requirement_ref +diff_refs *verification_refs")
	case "qa":
		return p.fields(spec + "+acceptance_criteria *run_refs ?deployment_ref")
	}
	return false
}
func validResult(t Task, raw json.RawMessage, g Grant) bool {
	p, in := parse(raw), parse(t.Input)
	for _, k := range strings.Fields("schema_version role task_ref attempt_ref input_revision policy_revision instruction_revision stage") {
		if p[k] != in[k] {
			return false
		}
	}
	refs := append([]string{}, g.References...)
	for _, k := range []string{"evidence_refs", "diff_refs", "run_refs"} {
		if v, ok := p[k]; ok && !list(v, false, refs) {
			return false
		}
	}
	switch p["role"] {
	case "pm":
		if !p.fields(common + "classification *questions next_action ?reply_draft ?title ?expected ?actual ?impact ?urgency ?*steps ?*missing ?*suggested_repositories") {
			return false
		}
		return p.one("classification", "explanation needs_information bug change_request environment data duplicate unclassified") && p.one("next_action", "reply ask technical_analysis handoff") && (p["next_action"] == "ask") == (len(p["questions"].([]any)) > 0) && (p["next_action"] != "reply" || text(p["reply_draft"]))
	case "rd":
		if !p.fields(common+"@assessment risk_level *repositories *verification_plan *proposed_changes stage ?*acceptance_criteria ?*pending_decisions ?root_cause ?*diff_refs") || !p.one("risk_level", "R0 R1 R2 R3 R4") || p["stage"] == "repair" && !list(p["diff_refs"], true, refs) {
			return false
		}
		for _, r := range p["repositories"].([]any) {
			if !slices.Contains(in["repositories"].([]any), r) {
				return false
			}
		}
		factors, _ := p["assessment"].(map[string]any)
		if len(factors) != 5 {
			return false
		}
		for _, name := range strings.Fields("cause_or_requirement implementation impact scope_and_checks verification") {
			f, _ := factors[name].(map[string]any)
			n, ok := f["score"].(float64)
			if len(f) != 3 || !ok || n != 0 && n != 1 && n != 2 || !text(f["reason"]) || !list(f["evidence_refs"], false, refs) {
				return false
			}
		}
		return true
	case "reviewer":
		return p.fields(common+"verdict *findings +diff_refs") && p.one("verdict", "pass changes_requested blocked") && slices.Equal(p["diff_refs"].([]any), in["diff_refs"].([]any))
	case "qa":
		return p.fields(common+"outcome *coverage *gaps ?*run_refs") && p.one("outcome", "passed failed inconclusive plan") && (p["outcome"] != "passed" || list(p["coverage"], true, nil) && list(p["run_refs"], true, refs) && len(p["gaps"].([]any)) == 0)
	}
	return false
}

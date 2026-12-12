// Package agents binds C2 work to Corgi tasks. Decisions are advisory only.
package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"collie/internal/corgi"
)

var ErrInvalid = errors.New("invalid agent document")

// Decode exact field names and reject duplicates even inside an assessment.
type object map[string]json.RawMessage

func (o *object) UnmarshalJSON(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(data))
	if t, e := d.Token(); e != nil || t != json.Delim('{') {
		return ErrInvalid
	}
	*o = object{}
	for d.More() {
		k, e := d.Token()
		key, ok := k.(string)
		var raw json.RawMessage
		if e != nil || !ok || (*o)[key] != nil || d.Decode(&raw) != nil || bytes.Equal(raw, []byte("null")) {
			return ErrInvalid
		}
		(*o)[key] = raw
	}
	if t, e := d.Token(); e != nil || t != json.Delim('}') {
		return ErrInvalid
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrInvalid
	}
	return nil
}
func parse(data []byte) object {
	var o object
	if !utf8.Valid(data) || json.Unmarshal(data, &o) != nil {
		return nil
	}
	return o
}
func text(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 2048 && !strings.ContainsRune(s, 0)
}
func (o object) str(k string) string {
	var s string
	if json.Unmarshal(o[k], &s) != nil || !text(s) {
		return ""
	}
	return s
}
func (o object) list(k string) []string {
	var a []string
	if json.Unmarshal(o[k], &a) != nil {
		return nil
	}
	seen := map[string]bool{}
	for _, s := range a {
		if !text(s) || seen[s] {
			return nil
		}
		seen[s] = true
	}
	return a
}
func (o object) fields(required, optional string) bool {
	for _, k := range strings.Fields(required) {
		if o[k] == nil {
			return false
		}
	}
	allowed := strings.Fields(required + " " + optional)
	for k := range o {
		if !slices.Contains(allowed, k) {
			return false
		}
	}
	return true
}

const base = "schema_version role input_revision summary evidence_refs "

func (o object) matches(b corgi.Binding) bool {
	return o.str("schema_version") == "1.0" && o.str("role") == b.Role && text(b.InputRevision) && o.str("input_revision") == b.InputRevision && o.str("summary") != "" && o.list("evidence_refs") != nil
}
func ValidateInput(b corgi.Binding, raw []byte) error {
	o := parse(raw)
	if !o.matches(b) || !text(b.TicketRef) || o.str("ticket_ref") != b.TicketRef {
		return ErrInvalid
	}
	const in = base + "ticket_ref "
	var ok bool
	switch b.Role {
	case "pm":
		var n int
		ok = o.fields(in, "rounds_used") && (o["rounds_used"] == nil || json.Unmarshal(o["rounds_used"], &n) == nil && n >= 0)
	case "rd":
		ok = o.fields(in+"repositories acceptance_criteria", "") && len(o.list("repositories")) > 0 && o.list("acceptance_criteria") != nil
	case "reviewer":
		ok = o.fields(in+"requirement_ref diff_refs verification_refs", "") && o.str("requirement_ref") != "" && len(o.list("diff_refs")) > 0 && o.list("verification_refs") != nil
	case "qa":
		ok = o.fields(in+"acceptance_criteria run_refs", "deployment_ref") && len(o.list("acceptance_criteria")) > 0 && o.list("run_refs") != nil && (o["deployment_ref"] == nil || o.str("deployment_ref") != "")
	}
	if !ok {
		return ErrInvalid
	}
	return nil
}

type Limits struct{ RoundsUsed, MaxRounds, MaxQuestions int }
type Decision struct {
	Route string
	Score int
}

func subset(values, allowed []string) bool {
	for _, v := range values {
		if !slices.Contains(allowed, v) {
			return false
		}
	}
	return true
}
func ValidateResult(r corgi.Request, raw []byte, limits Limits) (Decision, error) {
	if ValidateInput(r.Binding, r.Input) != nil {
		return Decision{}, ErrInvalid
	}
	in, o := parse(r.Input), parse(raw)
	allowed := append(in.list("evidence_refs"), in.list("verification_refs")...)
	allowed = append(allowed, in.list("run_refs")...)
	if !o.matches(r.Binding) || !subset(o.list("evidence_refs"), allowed) {
		return Decision{}, ErrInvalid
	}
	switch r.Binding.Role {
	case "pm":
		action := o.str("next_action")
		questions := o.list("questions")
		if !o.fields(base+"classification questions next_action", "reply_draft") || !slices.Contains([]string{"explanation", "needs_information", "bug", "change_request"}, o.str("classification")) ||
			!slices.Contains([]string{"reply", "ask", "technical_analysis", "handoff"}, action) || questions == nil || (action == "ask") != (len(questions) > 0) || (action == "reply" || o["reply_draft"] != nil) && o.str("reply_draft") == "" {
			return Decision{}, ErrInvalid
		}
		if limits.MaxRounds == 0 {
			limits.MaxRounds = 2
		}
		if limits.MaxQuestions == 0 {
			limits.MaxQuestions = 3
		}
		if action == "ask" && (limits.RoundsUsed < 0 || limits.RoundsUsed >= limits.MaxRounds || len(questions) > limits.MaxQuestions) {
			action = "handoff"
		}
		return Decision{Route: action}, nil
	case "rd":
		return assess(in, o, allowed)
	case "reviewer":
		verdict := o.str("verdict")
		diffs := o.list("diff_refs")
		if o.fields(base+"verdict findings diff_refs", "") && slices.Contains([]string{"pass", "changes_requested", "blocked"}, verdict) && o.list("findings") != nil && len(diffs) == len(in.list("diff_refs")) && subset(diffs, in.list("diff_refs")) {
			return Decision{Route: verdict}, nil
		}
	case "qa":
		outcome := o.str("outcome")
		runs, coverage, gaps := o.list("run_refs"), o.list("coverage"), o.list("gaps")
		if !o.fields(base+"outcome coverage gaps", "run_refs") || !slices.Contains([]string{"passed", "failed", "inconclusive", "plan"}, outcome) || coverage == nil || gaps == nil || o["run_refs"] != nil && runs == nil || !subset(runs, in.list("run_refs")) {
			return Decision{}, ErrInvalid
		}
		if outcome == "passed" && (len(runs) == 0 || len(gaps) > 0 || in.str("deployment_ref") == "" || !subset(in.list("acceptance_criteria"), coverage)) {
			return Decision{}, ErrInvalid
		}
		return Decision{Route: outcome}, nil
	}
	return Decision{}, ErrInvalid
}
func assess(in, o object, allowed []string) (Decision, error) {
	const factors = "cause_or_requirement implementation impact scope_and_checks verification"
	a := parse(o["assessment"])
	if !o.fields(base+"assessment risk_level repositories verification_plan proposed_changes", "acceptance_criteria pending_decisions root_cause diff_refs") || !a.fields(factors, "") ||
		!slices.Contains([]string{"R0", "R1", "R2", "R3", "R4"}, o.str("risk_level")) || !subset(o.list("repositories"), in.list("repositories")) || o["root_cause"] != nil && o.str("root_cause") == "" {
		return Decision{}, ErrInvalid
	}
	for _, k := range strings.Fields("repositories verification_plan proposed_changes acceptance_criteria pending_decisions diff_refs") {
		if o[k] != nil && o.list(k) == nil {
			return Decision{}, ErrInvalid
		}
	}
	d := Decision{Route: "collect"}
	complete := true
	for _, raw := range a {
		f := parse(raw)
		var score int
		refs := f.list("evidence_refs")
		if !f.fields("score reason evidence_refs", "") || json.Unmarshal(f["score"], &score) != nil || score < 0 || score > 2 || f.str("reason") == "" || refs == nil || !subset(refs, allowed) {
			return Decision{}, ErrInvalid
		}
		d.Score += score
		complete = complete && score > 0 && len(refs) > 0
	}
	if d.Score >= 5 && d.Score < 8 {
		d.Route = "review"
	}
	if d.Score >= 8 && complete && len(o.list("repositories")) > 0 && len(o.list("verification_plan")) > 0 && len(o.list("proposed_changes")) > 0 && len(o.list("acceptance_criteria")) > 0 {
		d.Route = "candidate"
	}
	return d, nil
}

// Package roles checks the engineering subset of contracts/agents. It never
// grants a lease, opens an artifact, or treats model output as authorization.
package roles

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const idPattern = "[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}"

var (
	invalid       = errors.New("invalid engineering evidence or role contract")
	uuid          = regexp.MustCompile("^" + idPattern + "$")
	report        = regexp.MustCompile("^report:" + idPattern + ":[1-9][0-9]*$")
	inputRevision = regexp.MustCompile("^i[1-9][0-9]*$")
	revision      = regexp.MustCompile("^[1-9][0-9]*$")
	key           = regexp.MustCompile("^[a-z_]+$")
	sensitive     = regexp.MustCompile(`(?i)-----BEGIN |https?://|[\w.+-]+@[\w.-]+|(?:bearer|basic)\s+|(?:password|passwd|token|secret|authorization|cookie|api[_ -]?key|密碼|金鑰)\s*["']?\s*[:=：]|\b(?:sk-|ghp_|glpat-)[\w-]+|09[0-9]{8}|eyJ[\w-]+\.|\x00`)
)

type Input struct {
	SchemaVersion       string   `json:"schema_version"`
	Role                string   `json:"role"`
	TicketRef           string   `json:"ticket_ref"`
	InputRevision       string   `json:"input_revision"`
	Summary             string   `json:"summary"`
	EvidenceRefs        []string `json:"evidence_refs"`
	TaskRef             string   `json:"task_ref"`
	AttemptRef          string   `json:"attempt_ref"`
	PolicyRevision      string   `json:"policy_revision"`
	InstructionRevision string   `json:"instruction_revision"`
	Stage               string   `json:"stage,omitempty"`
	ApprovalRef         string   `json:"approval_ref,omitempty"`
	RequirementRef      string   `json:"requirement_ref,omitempty"`
	Repositories        []string `json:"repositories,omitempty"`
	AcceptanceCriteria  []string `json:"acceptance_criteria,omitzero"`
	DiffRefs            []string `json:"diff_refs,omitempty"`
	VerificationRefs    []string `json:"verification_refs,omitzero"`
	RunRefs             []string `json:"run_refs,omitzero"`
	Mode                string   `json:"mode,omitempty"`
	MaxRisk             int      `json:"max_risk,omitempty"`
	AutoScore           int      `json:"auto_score,omitempty"`
	RiskFloor           int      `json:"risk_floor,omitempty"`
}

// Scan before decoding typed objects. encoding/json otherwise accepts case
// aliases, duplicate keys, and null in place of integer zero or an empty list.
func scan(d *json.Decoder, depth int) bool {
	t, err := d.Token()
	if err != nil || depth > 5 {
		return false
	}
	switch v := t.(type) {
	case json.Delim:
		if v != '{' && v != '[' {
			return false
		}
		seen := map[string]bool{}
		for d.More() {
			if v == '{' {
				k, e := d.Token()
				s, ok := k.(string)
				switch s {
				case "mode", "auto_score", "risk_floor", "max_risk":
					return false // Local snapshot fields never cross the wire.
				}
				if e != nil || !ok || !key.MatchString(s) || seen[s] {
					return false
				}
				seen[s] = true
			}
			if !scan(d, depth+1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	case string:
		return strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= 2048 && !strings.ContainsRune(v, utf8.RuneError) && (uuid.MatchString(v) || report.MatchString(v) || !sensitive.MatchString(v))
	case float64:
		return true
	}
	return false
}

func parse(raw []byte, v any) bool {
	if len(raw) > 65536 || !json.Valid(raw) || !scan(json.NewDecoder(bytes.NewReader(raw)), 0) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil
}

func unique(a []string) bool {
	seen := map[string]bool{}
	for _, s := range a {
		if seen[s] {
			return false
		}
		seen[s] = true
	}
	return true
}
func ids(a []string) bool {
	for _, s := range a {
		if !uuid.MatchString(s) {
			return false
		}
	}
	return unique(a)
}
func subset(a, b []string) bool {
	for _, s := range a {
		if !slices.Contains(b, s) {
			return false
		}
	}
	return unique(a)
}

// Encode removes trusted policy and stage metadata before crossing the gateway.
func Encode(in Input) (json.RawMessage, error) {
	in.Mode, in.MaxRisk, in.AutoScore, in.RiskFloor = "", 0, 0, 0
	in.SchemaVersion = "1.0"
	if in.EvidenceRefs == nil {
		in.EvidenceRefs = []string{}
	}
	switch in.Role {
	case "rd":
		if in.AcceptanceCriteria == nil {
			in.AcceptanceCriteria = []string{}
		}
		if in.Stage == "repair" {
			in.DiffRefs = nil
		}
	case "reviewer":
		if in.Stage != "plan" && in.Stage != "diff" || (in.Stage == "plan") != (len(in.VerificationRefs) == 0) {
			return nil, invalid
		}
		in.Stage = ""
		if in.VerificationRefs == nil {
			in.VerificationRefs = []string{}
		}
	case "qa":
		if in.Stage != "qa" {
			return nil, invalid
		}
		in.Stage = ""
		if in.RunRefs == nil {
			in.RunRefs = []string{}
		}
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, invalid
	}
	if _, err = Decode(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Decode reconstructs the review stage from the sealed verification references.
func Decode(raw json.RawMessage) (Input, error) {
	var i Input
	if len(raw) > 32768 || !parse(raw, &i) || i.SchemaVersion != "1.0" ||
		!uuid.MatchString(i.TicketRef) || !uuid.MatchString(i.TaskRef) ||
		!uuid.MatchString(i.AttemptRef) || i.TaskRef == i.AttemptRef ||
		!inputRevision.MatchString(i.InputRevision) || i.Summary == "" ||
		i.InstructionRevision != "engineering-v1" || !revision.MatchString(i.PolicyRevision) ||
		i.EvidenceRefs == nil || !unique(i.EvidenceRefs) || !unique(i.AcceptanceCriteria) {
		return Input{}, invalid
	}
	for _, ref := range i.EvidenceRefs {
		if !uuid.MatchString(ref) && !report.MatchString(ref) {
			return Input{}, invalid
		}
	}
	switch i.Role {
	case "rd":
		if i.Stage != "analysis" && i.Stage != "repair" || i.Stage == "repair" && !uuid.MatchString(i.ApprovalRef) ||
			i.Stage == "analysis" && i.ApprovalRef != "" ||
			len(i.Repositories) == 0 || !ids(i.Repositories) || i.AcceptanceCriteria == nil ||
			i.DiffRefs != nil || i.RequirementRef != "" || i.VerificationRefs != nil || i.RunRefs != nil {
			return Input{}, invalid
		}
	case "reviewer":
		if i.Stage != "" || i.ApprovalRef != "" || i.Repositories != nil || i.AcceptanceCriteria != nil || i.RunRefs != nil ||
			!uuid.MatchString(i.RequirementRef) || len(i.DiffRefs) == 0 || i.VerificationRefs == nil ||
			!ids(slices.Concat(i.DiffRefs, i.VerificationRefs, []string{i.TaskRef, i.AttemptRef})) {
			return Input{}, invalid
		}
		i.Stage = "plan"
		if len(i.VerificationRefs) > 0 {
			i.Stage = "diff"
			if len(i.DiffRefs) != len(i.VerificationRefs) {
				return Input{}, invalid
			}
		} else if len(i.DiffRefs) != 1 {
			return Input{}, invalid
		}
	case "qa":
		if i.Stage != "" || i.ApprovalRef != "" || i.Repositories != nil || i.RequirementRef != "" ||
			i.DiffRefs != nil || i.VerificationRefs != nil ||
			len(i.AcceptanceCriteria) == 0 || i.RunRefs == nil || !ids(slices.Concat(i.RunRefs, []string{i.TaskRef, i.AttemptRef})) {
			return Input{}, invalid
		}
		i.Stage = "qa"
	default:
		return Input{}, invalid
	}
	return i, nil
}

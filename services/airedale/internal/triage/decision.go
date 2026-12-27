// Package triage evaluates PM output against the current native ticket.
package triage

import (
	"encoding/json/v2"
	"regexp"
	"strings"
	"unicode/utf8"
)

type policy struct {
	Enabled                                          bool
	Mode                                             string
	MaxRounds, QuestionsPerRound, AutoScore, MaxRisk int
}

type input struct {
	Kind       string   `json:"kind"`
	Severity   string   `json:"severity"`
	Priority   string   `json:"priority"`
	Confidence *float64 `json:"confidence"`
	Impact     string   `json:"impact"`
	Rationale  string   `json:"rationale"`
	Summary    string   `json:"summary"`
	Evidence   []string `json:"evidenceRefs"`
	Gaps       []string `json:"gaps"`
	Missing    []string `json:"missingTools"`
	Risk       string   `json:"risk"`
	Questions  []string `json:"questions"`
	Reply      string   `json:"replyDraft"`
}

type classification struct {
	Kind             string   `json:"kind"`
	Severity         string   `json:"severity"`
	Priority         string   `json:"priority"`
	Confidence       float64  `json:"confidence"`
	Impact           string   `json:"impact"`
	Gaps             []string `json:"gaps"`
	Misunderstanding bool     `json:"possibleMisunderstanding"`
	NeedsAnalysis    bool     `json:"needsAnalysis"`
	Rationale        string   `json:"rationale"`
	Origin           string   `json:"origin"`
}

type assessment struct {
	Class     string            `json:"classification"`
	Summary   string            `json:"summary"`
	Evidence  []string          `json:"evidenceRefs"`
	Action    string            `json:"nextAction"`
	Questions []string          `json:"questions"`
	Reply     string            `json:"replyDraft,omitempty"`
	Delivery  map[string]string `json:"delivery,omitempty"`
}

type result struct {
	Classification *classification `json:"classification,omitempty"`
	PM             assessment      `json:"pm"`
	Risk           string          `json:"risk,omitempty"`
	Missing        []string        `json:"missingTools"`
	Reassessment   bool            `json:"reassessment"`
	Decision       string          `json:"-"`
	Body           string          `json:"-"`
}

var categories = map[string]string{
	"operation": "explanation", "misunderstanding": "explanation", "defect": "bug", "test": "bug",
	"environment": "environment", "data": "data", "feature": "change_request", "insufficient": "needs_information",
}

func validText(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

func validList(list []string) bool {
	if list == nil {
		return false
	}
	seen := make(map[string]bool)
	for _, s := range list {
		key := strings.TrimSpace(s)
		if !validText(s) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

func (i input) valid() bool {
	return categories[i.Kind] != "" && len(i.Severity) == 2 && i.Severity[0] == 'S' && i.Severity[1] >= '1' && i.Severity[1] <= '4' &&
		len(i.Priority) == 2 && i.Priority[0] == 'P' && i.Priority[1] >= '0' && i.Priority[1] <= '3' &&
		len(i.Risk) == 2 && i.Risk[0] == 'R' && i.Risk[1] >= '0' && i.Risk[1] <= '4' &&
		i.Confidence != nil && *i.Confidence >= 0 && *i.Confidence <= 1 &&
		validText(i.Summary) && validText(i.Impact) && validText(i.Rationale) &&
		validList(i.Gaps) && validList(i.Missing) && validList(i.Questions) && validList(i.Evidence) &&
		(i.Reply == "" || validText(i.Reply))
}

// Never copy internal fields or evidence into a public comment. Keep links,
// contact details and likely credentials in review even in collaborative mode.
var restricted = regexp.MustCompile("(?i)https?://|www[.]|@|report:|authorization|bearer |api[_ -]?key|passwd|password|secret|token|密碼|金鑰|憑證|[a-z0-9_+/=-]{24,}|[0-9][0-9 -]{7,}[0-9]|[[:cntrl:]]")

func handoff(reassess bool) result {
	return result{Decision: "handoff", Reassessment: reassess, Missing: []string{}, PM: assessment{
		Class: "unclassified", Summary: "初判資料不足，請人工查證。", Action: "handoff", Questions: []string{}, Evidence: []string{},
	}}
}

func decide(raw []byte, ref string, p policy, rounds int, reassess, critical bool) result {
	r := handoff(reassess)
	var i input
	if len(raw) > 65536 || json.Unmarshal(raw, &i, json.RejectUnknownMembers(true)) != nil || !i.valid() {
		return r
	}
	if len(i.Evidence) != 1 || i.Evidence[0] != ref {
		return r
	}
	technical := i.Kind == "defect" || i.Kind == "environment" || i.Kind == "data" || i.Kind == "test"
	r.Classification = &classification{
		Kind: i.Kind, Severity: i.Severity, Priority: i.Priority, Confidence: *i.Confidence,
		Impact: i.Impact, Gaps: i.Gaps, Misunderstanding: i.Kind == "misunderstanding",
		NeedsAnalysis: technical, Rationale: i.Rationale, Origin: "ai_generated",
	}
	r.Risk, r.Missing = i.Risk, i.Missing
	r.PM.Class, r.PM.Summary = categories[i.Kind], i.Summary
	r.PM.Evidence = i.Evidence
	risk := int(i.Risk[1] - '0')
	if critical || i.Severity == "S1" || i.Priority == "P0" || len(i.Missing) > 0 || risk >= 3 || risk > p.MaxRisk || !p.Enabled {
		return r
	}
	switch {
	case i.Kind == "insufficient":
		if len(i.Gaps) == 0 || len(i.Questions) == 0 || len(i.Questions) > min(3, p.QuestionsPerRound) || rounds >= min(2, p.MaxRounds) || i.Reply != "" {
			return r
		}
		for _, q := range i.Questions {
			if strings.ContainsAny(q, "\r\n") || strings.Count(q, "?")+strings.Count(q, "？") > 1 {
				return r
			}
		}
		r.PM.Action, r.PM.Questions = "ask", i.Questions
		r.Body = strings.Join(i.Questions, "\n")
	case len(i.Questions) > 0 || len(i.Gaps) > 0 || *i.Confidence < float64(max(8, p.AutoScore))/10:
		return r
	case technical && i.Reply == "":
		r.Decision, r.PM.Action = "technical_analysis", "technical_analysis"
		return r
	case r.PM.Class == "explanation" && validText(i.Reply):
		r.PM.Action, r.PM.Reply = "reply", i.Reply
		r.Body = i.Reply
	default:
		return r
	}
	r.Decision = "draft"
	// An objection requires a fresh assessment. Do not automatically repeat
	// an explanation the reporter has already disputed.
	switch p.Mode {
	case "collaborative", "controlled_repair", "autonomous_repair":
		if !restricted.MatchString(strings.ReplaceAll(r.Body, "\n", " ")) && !(reassess && r.PM.Action == "reply") {
			r.Decision = r.PM.Action
		}
	}
	return r
}

// Review validates the same structured evidence without permitting actions.
func Review(raw []byte, evidence string) any {
	return decide(raw, evidence, policy{}, 0, false, true)
}

package triage

import (
	"strings"
	"testing"
)

const answer = `{"kind":"operation","severity":"S4","priority":"P3","confidence":0.9,"impact":"個人","rationale":"操作步驟","summary":"摘要","evidenceRefs":["REF"],"gaps":[],"missingTools":[],"risk":"R0","questions":[],"replyDraft":"請查看設定並確認。"}`
const ask = `{"kind":"insufficient","severity":"S3","priority":"P2","confidence":0.4,"impact":"個人","rationale":"缺必要資料","summary":"摘要","evidenceRefs":["REF"],"gaps":["版本"],"missingTools":[],"risk":"R0","questions":["版本？","時間？","環境？"]}`

func TestDecisions(t *testing.T) {
	p := policy{true, "collaborative", 2, 3, 8, 0}
	replace := func(old, new string) string { return strings.Replace(answer, old, new, 1) }
	for _, tc := range []struct{ name, raw, want string }{
		{"answer", answer, "reply"},
		{"ask", ask, "ask"},
		{"bad JSON", answer + "{}", "handoff"},
		{"duplicate key", replace("{", `{"kind":"feature",`), "handoff"},
		{"invented delivery", replace("{", `{"delivery":true,`), "handoff"},
		{"old evidence", strings.Replace(ask, "REF", "OLD", 1), "handoff"},
		{"low confidence", replace("0.9", "0.7"), "handoff"},
		{"no confidence", replace("0.9", "null"), "handoff"},
		{"critical", replace("S4", "S1"), "handoff"},
		{"urgent", replace("P3", "P0"), "handoff"},
		{"change", replace("operation", "feature"), "handoff"},
		{"tool", replace(`"missingTools":[]`, `"missingTools":["read"]`), "handoff"},
		{"risk", replace("R0", "R3"), "handoff"},
		{"link", replace("請查看設定", "https://invalid.example"), "draft"},
		{"phone", replace("請查看設定", "0912345678"), "draft"},
		{"missing gaps", strings.Replace(ask, `"gaps":["版本"]`, `"gaps":[]`, 1), "handoff"},
		{"four", strings.Replace(ask, `"時間？"`, `"時間？","步驟？"`, 1), "handoff"},
		{"compound", strings.Replace(ask, "時間？", "時間？步驟？", 1), "handoff"},
		{"technical", strings.Replace(replace("operation", "defect"), `,"replyDraft":"請查看設定並確認。"`, "", 1), "technical_analysis"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := decide([]byte(tc.raw), "REF", p, 0, false, false)
			if r.Decision != tc.want {
				t.Fatalf("got %+v", r)
			}
			if r.Decision == "handoff" && r.Body != "" {
				t.Fatal("unsafe body")
			}
		})
	}
	if r := decide([]byte(answer), "OLD", p, 0, false, false); r.Classification != nil || r.Decision != "handoff" {
		t.Fatal("unverified severity", r)
	}
	if r := decide([]byte(answer), "REF", p, 0, false, true); r.Decision != "handoff" {
		t.Fatal("manual critical severity", r)
	}
	for _, mode := range []string{"observe", "unknown", "collaborative", "controlled_repair", "autonomous_repair"} {
		p.Mode = mode
		want := "reply"
		if mode == "observe" || mode == "unknown" {
			want = "draft"
		}
		if r := decide([]byte(answer), "REF", p, 0, false, false); r.Decision != want {
			t.Fatal(mode, r)
		}
	}
	if r := decide([]byte(answer), "REF", p, 0, true, false); r.Decision != "draft" || !r.Reassessment {
		t.Fatal(r)
	}
	for _, v := range [][3]int{{2, 3, 2}, {4, 5, 2}, {1, 3, 1}, {2, 2, 0}, {0, 3, 0}} {
		p.MaxRounds, p.QuestionsPerRound = v[0], v[1]
		if r := decide([]byte(ask), "REF", p, v[2], false, false); r.Decision != "handoff" {
			t.Fatal(v, r)
		}
	}
}

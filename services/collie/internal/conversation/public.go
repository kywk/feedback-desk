package conversation

import (
	"slices"
	"strings"

	"collie/internal/analysis"
)

// Only locally authored text can cross the public boundary. The executor
// selects a topic, never the wording, links, identifiers or substitutions.
var topics = []struct {
	cues, known []string
	question    string
}{
	{[]string{"附件", "上傳"}, []string{"附件", "上傳"}, "當時是否有上傳檔案？"},
	{[]string{"篩選", "過濾"}, []string{"篩選條件", "過濾條件"}, "當時使用哪一類篩選條件？"},
	{[]string{"瀏覽器", "版本", "環境", "裝置", "系統"}, []string{"Chrome", "Safari", "Firefox", "版本", "環境", "裝置"}, "使用哪種裝置或瀏覽器？"},
	{[]string{"步驟", "操作", "重現", "流程"}, []string{"步驟", "操作順序", "無法重現"}, "發生問題前做了哪些操作？"},
	{[]string{"時間", "何時", "多久"}, []string{"時間", "昨天", "今天", "上午", "下午"}, "大約何時發生？"},
	{[]string{"預期", "期望"}, []string{"預期", "期望", "希望"}, "原本預期看到什麼結果？"},
	{[]string{"錯誤", "現象", "畫面", "實際"}, []string{"錯誤訊息", "實際結果"}, "畫面出現什麼現象？"},
	{[]string{"頻率", "每次", "偶爾"}, []string{"每次", "偶爾", "無法重現"}, "每次操作都會發生嗎？"},
	{[]string{"影響", "範圍"}, []string{"影響", "所有人"}, "影響哪些操作？"},
}

func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func (x review) decide(p *analysis.PM) *analysis.PublicMessage {
	handoff := func() *analysis.PublicMessage {
		p.NextAction = "handoff"
		p.Questions = []string{}
		p.ReplyDraft = ""
		return nil
	}
	if containsAny(x.visible, "真人", "轉人工", "找人工", "人工協助", "人工處理", "人工接手") || slices.Contains([]string{"change_request", "duplicate", "unclassified"}, p.Classification) {
		return handoff()
	}
	if p.NextAction == "technical_analysis" || p.NextAction == "handoff" {
		return nil
	}
	if x.pending || !x.comment && x.mode != "observe" {
		return handoff()
	}
	var body string
	switch p.NextAction {
	case "ask":
		if x.rounds >= x.limit || int64(len(p.Questions)) > x.perRound {
			return handoff()
		}
		var questions []string
		for _, q := range p.Questions {
			for _, topic := range topics {
				if !containsAny(q, topic.cues...) {
					continue
				}
				if !containsAny(x.visible, topic.known...) && !slices.Contains(x.previous, topic.question) && !slices.Contains(questions, topic.question) {
					questions = append(questions, topic.question)
				}
				break
			}
		}
		if len(questions) == 0 {
			return handoff()
		}
		p.Questions = questions
		body = strings.Join(questions, "\n") + "\n不知道或無法重現也可以直接說明。請勿提供個資或密碼，需要真人協助也可以告訴我們。"
	case "reply":
		switch {
		case p.Classification == "environment" && containsAny(p.ReplyDraft, "瀏覽器", "網路"):
			body = "問題可能與使用環境有關。請先確認瀏覽器版本與網路連線是否正常。"
		case p.Classification == "data" && containsAny(p.ReplyDraft, "資料範圍", "篩選"):
			body = "請先確認選取的資料範圍與篩選條件，並避免在留言中提供個人資料。"
		case p.Classification == "explanation" && containsAny(p.ReplyDraft, "補件", "補充", "留言", "人工協助"):
			body = "您可以直接在這張工單留言補充資訊，或要求由專人協助。"
		default:
			return handoff()
		}
	default:
		return handoff()
	}
	if x.mode == "observe" {
		return nil
	}
	p.Delivery = &analysis.Delivery{OperationID: id(), State: "pending"}
	return &analysis.PublicMessage{Body: body}
}

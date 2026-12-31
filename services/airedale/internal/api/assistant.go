package api

import (
	"fmt"
	"strings"

	"airedale/internal/automation"
	"airedale/internal/knowledge"
)

func registerAssist(add routes) {
	add("POST /api/v1/workspaces/{workspaceId}/tickets/{ticketId}/assist", "assistTicket", assistTicket)
}

func assistTicket(q *request) {
	q.authorize("tickets:write")
	require(q.kind == "session" && q.editor(), 403)
	fields(q.input, "kind", "")
	kind := q.input["kind"].(string)
	choices([]string{kind}, "analysis draft")
	tid := q.r.PathValue("ticketId")
	current := q.readTicket(tid)
	requireOpenReport(current)
	require(current["control"] == "manual_takeover", 409)
	// A suggestion never advances the ticket. Even replay must match its
	// current version and a consistent source and automation fence.
	q.precondition()
	var fenced bool
	check(q.row(`SELECT r.takeover AND t.write_blocked AND r.revision::text=t.source_revision
 FROM reports r JOIN tickets t ON t.id=r.id WHERE r.id=$1`, tid).Scan(&fenced))
	require(fenced, 409)
	report, err := automation.CurrentReport(q.ctx, q.tx, tid)
	check(err)
	if !q.replay(tid) {
		q.output = object{"kind": kind, "method": "local_rules", "inputRevision": current["inputRevision"],
			"body": assistantBody(kind, report)}
		q.finish(false)
	}
	// Keep references out of receipts and drafts. Even replay is a new
	// disclosure, so retrieve only the versions this engineer can still read.
	if kind == "analysis" && strings.TrimSpace(report.Title) != "" {
		matches, err := knowledge.Search(q.ctx, q.tx, q.ws, "", report.Title, 3, q.canReadTicket, q.knowledgeLineage)
		check(err)
		body := q.output["body"].(string)
		for _, v := range matches {
			body += fmt.Sprintf("\n內部知識引用 %s（版本 %d）", v.ID, v.Revision)
		}
		q.output["body"] = body
	}
}

// Only fixed observations and questions may enter the receipt. No quoted
// evidence, provider call, draft publication or automatic workflow transition.
func assistantBody(kind string, report automation.ReportInput) string {
	text := report.Title + "\n" + report.Description + report.Additions
	var observation, question string
	switch automation.GuidanceFocus(text) {
	case "access":
		observation, question = "需核對登入或存取權限", "請問是在登入時失敗，還是登入後無法操作特定功能？請提供功能名稱，勿提供帳密。"
		if strings.Contains(text, "403") {
			observation, question = "有 403 拒絕存取的線索，需核對角色授權", "請問哪個功能顯示拒絕存取？同一角色先前可以操作嗎？請勿提供帳密。"
		} else if strings.Contains(text, "401") {
			observation, question = "有 401 驗證失敗的線索，需核對工作階段是否過期", "請問重新登入後還會出現相同錯誤嗎？請勿提供帳密。"
		}
	case "data":
		observation, question = "需核對資料一致性或交易結果", "請說明預期與實際結果的差異，先勿重複送出交易或提供個資。"
	case "performance":
		observation, question = "需查證延遲或逾時", "請問通常要等多久、哪些功能會受影響？"
	case "environment":
		observation, question = "需比對環境或版本差異", "請問使用哪個版本，換到其他環境也會發生嗎？"
	case "reproduce":
		observation, question = "需核對操作流程", "請問從哪一步開始與預期不符，是否每次都會發生？"
	case "impact":
		observation, question = "需釐清影響範圍", "請問有哪些功能受影響，目前有其他方式能完成工作嗎？"
	default:
		observation, question = "問題類型尚未明確", "請說明操作步驟、預期結果與實際現象。"
	}
	if kind == "draft" {
		return "您好，案件已由工程師接手。" + question
	}
	evidence := "目前報案內容"
	if report.Additions != "" {
		evidence = "報案與後續補充"
	}
	return "依" + evidence + "判斷，" + observation + "。原因仍待確認，建議核對後再詢問：" + question
}

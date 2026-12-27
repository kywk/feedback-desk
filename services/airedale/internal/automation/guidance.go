package automation

import "strings"

// GuidanceFocus is the only projection of a private note available to PM.
// Never use arbitrary text from the note or event as an instruction.
func GuidanceFocus(body string) string {
	body = strings.ToLower(body)
	for _, rule := range []struct{ code, keywords string }{
		{"access", "權限 登入 授權 permission login 403 401"},
		{"data", "資料 交易 金額 遺失 data transaction"},
		{"performance", "逾時 延遲 效能 緩慢 timeout latency slow"},
		{"environment", "環境 版本 設定 瀏覽器 部署 environment version config"},
		{"reproduce", "重現 步驟 操作 reproduce steps"},
		{"impact", "影響 範圍 嚴重 優先 impact severity"},
	} {
		for keyword := range strings.FieldsSeq(rule.keywords) {
			if strings.Contains(body, keyword) {
				return rule.code
			}
		}
	}
	return "reassess"
}

func guidanceText(code string) string {
	switch code {
	case "access":
		return "\n工程師指導：區分登入失敗和操作權限不足，核對角色與失敗步驟。"
	case "data":
		return "\n工程師指導：先核對資料一致性與交易結果，列出尚缺證據。"
	case "performance":
		return "\n工程師指導：比對延遲、逾時與發生時段，確認影響範圍。"
	case "environment":
		return "\n工程師指導：比對環境、版本與設定差異。"
	case "reproduce":
		return "\n工程師指導：逐步核對重現條件與預期及實際結果。"
	case "impact":
		return "\n工程師指導：依影響範圍重新評估嚴重度與優先順序。"
	case "reassess":
		return "\n工程師指導：重新檢視最新證據，列出與先前假設不符之處及待人工確認項目。"
	}
	return ""
}

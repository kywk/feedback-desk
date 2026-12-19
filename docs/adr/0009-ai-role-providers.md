# 工作區按角色選擇 AI 服務

為支援可連外、僅跳板機可連入及已有企業 Gateway 的環境，新版取代 [ADR 0001](0001-ticket-automation-and-corgi.md) 的 Corgi 單一供應限制。工作區可為 PM、RD、Reviewer、QA 分別選用 OpenAI 相容的 LLM Gateway、經 MCP 配對並主動領件的外部 Agent，或透過工作區對應的 Corgi 子案以 A2A 派工。

Collie 統一管理任務、授權、取消、結果驗證與稽核。更換服務不改變修復權限，預設自動交付止於建立合併請求，保留[方案與程式碼分開審查](../../services/collie/docs/adr/0003-repair-approval-and-code-review.md)的原則。

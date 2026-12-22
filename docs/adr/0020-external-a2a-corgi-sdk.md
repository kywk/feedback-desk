# 外部 Agent 可直接受派，Corgi 由官方 Go SDK 接入

部分外部 Agent 已提供 A2A 端點，要求它們另設領件程序會增加部署成本。擴充 [ADR 0009](0009-ai-role-providers.md) 與 [ADR 0016](0016-agent-execution.md) 的外部來源，允許 Collie 主動呼叫核准的 A2A 端點，保留 MCP 與 Bridge 領件，沿用三種來源及共用授權、取消和對帳規則。Collie 不開放反向 A2A 接單。

Corgi 的子專案授權、目標探索與執行收據有專屬契約。採用 Corgi Go SDK，避免自行維護的用戶端與 Gateway 版本分歧。由 Corgi 管理員建立消費端身分及核發金鑰，Collie 後端完成工作區子專案綁定和目標核對，執行時另驗各操作權限。

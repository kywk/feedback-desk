# Airedale 與 Collie 開發規則

使用繁體中文與台灣用語。先讀 `~/.agents/rules/personal.md`（若有）、[目前交接](docs/tracking/handoff/current.md)、[產品規格](docs/requirements/product.md)與[路線圖](docs/tracking/roadmap.md)中對應的任務卡。若 `HERDR_ENV=1` 或有 `HC_TERMINAL_ID`，先載入 `herdr-workflow`。根目錄有 `.codegraph/` 時先用 CodeGraph 查程式。

## 開發與驗證

前端開工前讀取 [DESIGN.md](DESIGN.md)，確認設計版本、導覽版型、產品例外及聯動回歸範圍。

- 固定基準、契約與修改範圍。依[技術](.agent-rules/tech-stack.md)、[結構](.agent-rules/project-structure.md)及[驗證規則](.agent-rules/verification.md)執行，分列模擬、本機整合與實機缺口。預覽只用合成資料。
- 本機專用說明與腳本放未版控的 `local/`。測試環境、產物與 Docker 暫存掛載放執行主機的 `~/workspace/`，維持同步設定原狀。
- 每次獲授權提交前載入 `smart-commit`，完成候選與暫存雙掃描，只暫存本卡檔案。未另行授權不推送、部署、發布 Issue 或對外送件。

## 不可跨越的邊界

- 原單由來源管理，派工由 Collie 管理。重驗來源與工作區權限，接手、失權、結案或輸入過期後封鎖舊寫入。依 [AI 契約](docs/requirements/ai-integration.md)限制工具與外送，保留人工流程。
- 每庫一份 Flyway V1，僅全新安裝或同版復工。歷史、指紋、結構或權限不符即停止。保留資料、工作樹、卷及憑證，不建舊版相容層。

## Agent skills

[領域詞彙與 ADR](docs/agents/domain.md) · [GitHub Issues](docs/agents/issue-tracker.md) · [分類標籤](docs/agents/triage-labels.md) · [派工與交接](.agent-rules/tracking.md)

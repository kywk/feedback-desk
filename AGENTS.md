# Airedale 與 Collie 開發規則

使用繁體中文與台灣用語。先讀[交接](docs/tracking/handoff/current.md)、[產品規格](docs/requirements/product.md)、[路線圖](docs/tracking/roadmap.md)及當批任務卡。專案狀態與目標技術不同，詳見[文件入口](docs/README.md)。若存在個人全域規則請先載入。偵測到 HERDR_ENV=1 或 HC_TERMINAL_ID 時先讀 herdr-workflow。若根目錄已有 .codegraph，查程式先用 CodeGraph。

## 工作方式

- 依[技術](.agent-rules/tech-stack.md)、[結構](.agent-rules/project-structure.md)、[派工](.agent-rules/tracking.md)、[驗證](.agent-rules/verification.md)執行。任務前固定基準及契約，未完成的整合如實標記。
- 只改任務範圍。授權提交時，每次 commit 前載入 smart-commit，完成雙掃描，只暫存本卡明確檔案。沒有另行授權不推送、不部署、不向外部送件。
- 本地實驗環境的測試與部署資訊及腳本放在專案根目錄的 `local/`，不納入 Git 版控。
- [歷史封存](docs/history/README.md)只供追溯。W、G、C 批次不再派工。C3-05 僅保留 Corgi 實機驗收責任。

## 建置入口

乾淨工作樹先依 [README](README.md) 安裝固定工具版本。R1 預覽只讀契約範例，禁止把範例當作已接通的服務。跨工作樹共用檔案及測試去重依[派工手冊](docs/tracking/handoff/dispatch.md)。

## 服務邊界

- Airedale 管報案與原單。Collie 獨立管理工作區、內建來源、接單、授權、AI 調度及收據。來源與工作區雙重驗權。接手、失權、結案或輸入過期後阻止舊工作寫入。
- AI 限新版契約核准的代管 LLM、外部 MCP／Bridge 與 Corgi A2A。禁止復啟退役輪詢或由報案網站自行派工。不得繞過授權、工具限制及資料外送政策。未設定 AI 仍保留人工處理。
- 全新安裝，每庫一份 Flyway V1。驗歷史、指紋、結構與權限，失敗停止且保留現場。不得自動清除舊資料、工作樹、卷或憑證，不建立相容層。
- [介面回歸](docs/requirements/acceptance.md)適用所有新畫面。維護舊畫面時另遵循[原有細則](docs/history/pre-r0/ui-rules.md)，尤其是正式列與參考列一致、草稿隔離及共用附件互動。

## Agent skills

### Issue tracker

使用 GitHub Issues（`kywk/feedback-desk`）管理需求與任務。詳見 [docs/agents/issue-tracker.md](docs/agents/issue-tracker.md)。

### Triage labels

採用 Matt Pocock Skills 預設五種分類標籤。詳見 [docs/agents/triage-labels.md](docs/agents/triage-labels.md)。

### Domain docs

採用 single-context，共用領域詞彙及架構決策。詳見 [docs/agents/domain.md](docs/agents/domain.md)。

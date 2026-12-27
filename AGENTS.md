# Airedale V1.0 開發規則

使用台灣繁體中文。先讀 `~/.agents/rules/personal.md`（若有）及[目前交接](docs/tracking/handoff/current.md)。有 `HERDR_ENV=1` 或 `HC_TERMINAL_ID` 時先載入 `herdr-workflow`。根目錄有 `.codegraph/` 才優先用 CodeGraph。

- 依[整併決策](docs/requirements/unified-airedale.md)與 ADR 0021～0023 開工。舊 R 文件僅作未變更行為與回歸依據，不恢復雙站。依[產品規格](docs/requirements/product.md)、[任務卡](docs/tracking/roadmap.md)與[重建規格](SPECS.md)核對行為。前端先讀 [DESIGN.md](DESIGN.md)，確認設計版本、導覽、例外與聯動範圍。
- 依[技術](.agent-rules/tech-stack.md)、[結構](.agent-rules/project-structure.md)及[驗證](.agent-rules/verification.md)執行。預覽只用合成資料。分列模擬、本機及實站證據。測試環境、產物與 Docker 掛載放執行主機的 `~/workspace/`，本機腳本放未版控的 `local/`。維持同步設定原狀。
- 來源管理原單，Airedale 處理核心管理派工。重驗來源與工作區權限，接手、失權、結案或輸入過期後封鎖舊寫入。依 [AI 契約](docs/requirements/ai-integration.md)限制工具與外送，保留人工流程。
- 每庫單一 Flyway V1，只允許新裝或同版復工。歷史、指紋、結構或權限不符即停，保留資料、工作樹、卷及憑證。禁止舊版相容層。
- 每次獲授權提交前載入 `smart-commit`，完成候選與暫存雙掃描，只暫存本卡檔案。未另獲授權不推送、部署、發布 Issue 或對外送件。

[領域與 ADR](docs/agents/domain.md) · [Issues 與分類](docs/agents/issue-tracker.md) · [派工交接](.agent-rules/tracking.md)

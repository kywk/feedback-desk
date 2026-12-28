# Airedale 開發規則

使用台灣繁體中文。開工先讀 `~/.agents/rules/personal.md`（若有）與[目前交接](docs/tracking/handoff/current.md)。

## 依工作讀取

| 工作 | 先讀 |
| --- | --- |
| 任何行為變更 | [重建規格](SPECS.md)，再查[整併決策](docs/requirements/unified-airedale.md)的對應題號 |
| 前端 | [DESIGN.md](DESIGN.md)、[Web 入口](apps/airedale-web/SHELL.md) |
| API 與用戶端 | [整併契約](contracts/unified/README.md) |
| 建置與測試 | [驗證](.agent-rules/verification.md)、[技術](.agent-rules/tech-stack.md)、[結構](.agent-rules/project-structure.md) |
| 用詞與決策 | [領域與 ADR](docs/agents/domain.md) |
| 任務、派工、Issue | [派工交接](.agent-rules/tracking.md)、[Issues](docs/agents/issue-tracker.md) |

R 系列與 Collie 文件僅供回歸查考，與 U 系列衝突時以 U 為準。不恢復雙站。

## 不可違反

- **權限**：預設拒絕。每次操作重驗身分、工作區與來源授權。接手、失權、結案或輸入過期後拒絕舊寫入，前端清除內容並丟棄晚到回應。
- **寫入**：帶冪等鍵，修改既有資源另帶強 ETag。結果不明先對帳，禁止盲目重送。
- **AI**：依 [AI 契約](docs/requirements/ai-integration.md)限制工具與外送。停用 AI 時人工流程須完整可用。
- **資料庫**：每庫只有一份 Flyway V1，只允許空庫新裝或同版復工。歷史、指紋、結構或權限不符即停，保留現場。禁止舊版相容層。
- **契約**：先改 `contracts/unified/openapi.yaml`，再以 `make generate` 更新用戶端。禁止手改產生碼。
- **環境**：工作樹、產物、暫存及 Docker 掛載放 `~/workspace/`，本機腳本放未版控的 `local/`。只用合成資料，不變更檔案同步設定。
- **證據**：模擬、本機、實站結果分列。未執行就寫待驗。
- **授權**：未獲授權不提交、推送、部署、發布 Issue 或對外送件。提交前載入 `smart-commit`，只暫存本次檔案。

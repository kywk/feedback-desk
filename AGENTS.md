# Airedale 開發規則

使用台灣繁體中文。開工先讀 `~/.agents/rules/personal.md`（若有）與[目前交接](docs/tracking/handoff/current.md)。

> **共用設計以 [DogStack](https://github.com/kywk/DogStack) 為準。** 任何介面、版型或樣式工作開始前，必須先讀 DogStack 的 [DESIGN.md](https://github.com/kywk/DogStack/blob/main/DESIGN.md)（本機位於 `~/workspace/DogStack`）。嚴格共用層與本檔衝突時，以 DogStack 為準。本專案的 `packages/ui/src/dogstack.css` 由 DogStack 同步，禁止直接修改；共用元件的異動先改 DogStack，再同步回來。主色由本專案的 `--color-brand-*` 覆寫。

## 依工作讀取

| 工作 | 先讀 |
| --- | --- |
| 任何行為變更 | [重建規格](SPECS.md)，查 [S 系列](docs/requirements/ai-sdlc.md)與 [U 系列](docs/requirements/unified-airedale.md)對應題號 |
| 前端 | DogStack 的 DESIGN.md、本專案 [DESIGN.md](DESIGN.md)、[Web 入口](apps/airedale-web/SHELL.md) |
| API 與用戶端 | [整併契約](contracts/unified/README.md) |
| 建置與測試 | [驗證](.agent-rules/verification.md)、[技術](.agent-rules/tech-stack.md)、[結構](.agent-rules/project-structure.md) |
| 用詞與決策 | [領域與 ADR](docs/agents/domain.md) |
| 任務、派工、Issue | [派工交接](.agent-rules/tracking.md)、[Issues](docs/agents/issue-tracker.md) |

S 系列明確變更處優先，其餘沿用 U 系列。引用 Q、V 編號須註明系列。R 系列、Collie 與 `docs/history` 只供追溯。

## 不可違反

- **權限**：預設拒絕。每次操作重驗身分、工作區與來源授權。接手、失權、結案或輸入過期後拒絕舊寫入，前端清除內容並丟棄晚到回應。
- **寫入**：帶冪等鍵，修改既有資源另帶強 ETag。結果不明先對帳，禁止盲目重送。
- **AI**：依 [AI 契約](docs/requirements/ai-integration.md)限制工具與外送。停用 AI 時人工流程須完整可用。
- **資料庫**：每庫只有一份 Flyway V1，只允許空庫新裝或同版復工。歷史、指紋、結構或權限不符即停，保留現場。禁止舊版相容層。
- **契約**：先改 `contracts/unified/openapi.yaml`，再以 `make generate` 更新用戶端。禁止手改產生碼。
- **環境**：工作樹、產物、暫存及 Docker 掛載放 `~/workspace/`，來源路徑若解析至工作區外，改用隔離副本驗證。本機腳本放未版控的 `local/`。只用合成資料。
- **證據**：模擬、本機、實站結果分列。未執行就寫待驗。
- **授權**：未獲授權不提交、推送、部署、發布 Issue 或對外送件。提交前載入 `smart-commit`，只暫存本次檔案。

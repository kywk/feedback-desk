# 文件與實作位置

[主規範](../AGENTS.md)

- Web、API、巡檢與 MCP 由 `src/worker/index.tsx` 掛載。CLI 指令由 `src/cli/index.ts` 註冊。共用規則在 `src/shared/`，瀏覽器行為在 `client/`。
- D1 初始檔為 `migrations/0001_init.sql`。`scripts/build.mjs` 建立 `dist/d1.json`，`src/cli/d1.ts` 供遠端和 `scripts/d1-local.ts` 共用。不要手改建置副本。
- Collie 在 `services/collie/`。修改 `db/migrations/V1__init.sql` 時一併核對 `db/init/`、`internal/platform/schema.go` 與 `test/schema/run.sh`。

文件索引

```text
./
├── .agent-rules/
│   ├── project-structure.md  # 文件與實作位置
│   ├── tech-stack.md  # 技術與執行環境
│   ├── tracking.md  # 任務派工與交接
│   └── verification.md  # 單項與 Wave 驗證
├── docs/
│   ├── architecture/  # 系統與事件契約
│   ├── guides/  # 操作指引與提示詞
│   ├── requirements/  # 功能與驗收規格
│   ├── research/  # 現況證據
│   └── tracking/  # 計畫與進度
│       ├── devlog/  # 各 Wave 驗證證據
│       ├── tasks/  # 任務卡
│       └── handoff/  # PM 接續點
└── AGENTS.md  # 主規範與開發文件索引
```

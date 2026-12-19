# Monorepo 目錄與建置

第三輪確認下列目標。R1 已建立兩個 Vue 站與兩個 CLI 的契約預覽、共用 UI、兩套型別產生與建置入口。其餘服務、資料庫與部署按波次實作。現行建置仍依[既有結構](../../.agent-rules/project-structure.md)。設計依據見 [ADR 0012](../adr/0012-monorepo.md) 和 [ADR 0013](../adr/0013-go-postgres.md)。

## 目標目錄

```text
apps/
  airedale-web/          報案、對話、附件與驗收
  collie-web/            工作區設定、工程師工作台與審查
  airedale-cli/          報案 API 用戶端與 MCP 設定
  collie-cli/            工作區、來源、Agent、任務及工單 API 用戶端
services/
  airedale/              Go 來源 API、身分、附件、巡檢與報案 MCP 工具
  collie/                接單、內建來源、政策、AI 調度與領件 MCP
  webhook-receiver/      可選的 DMZ 收件與暫存服務
runtimes/
  agent-runtime/         代管模型的上下文、工具呼叫及執行迴圈
  agent-bridge/          跳板機常駐領件、心跳及本機 Agent 調用
  repair-runner/         隔離的程式碼修改及測試環境
packages/
  ui/                    共用介面元件與樣式
  airedale-client/       來源 API 用戶端
  collie-client/         工作台與接單 API 用戶端
contracts/               airedale、collie、events、agents、integrations
deploy/                  compose、環境範本與發行包組裝
tests/e2e/               跨專案端對端測試
scripts/                 全庫建置與驗證入口
docs/                    跨服務架構、需求與決策
```

## 建置與執行

- 根目錄用 pnpm Workspace 管理 TypeScript 專案，Go Workspace 整合各 Go module，Docker Compose 提供本機環境。各專案擁有建置設定、測試、說明及適用的 Dockerfile。
- 兩個 Vue 3 前端分別建置與部署，可共用反向代理。採 TypeScript、Vite、Pinia、Vue Router、Tailwind CSS、Vitest 及 Playwright。共用 UI 元件及由 OpenAPI 產生的型別與用戶端，路由與產品流程由各前端維護。
- Collie 採模組化單體。`cmd/server`、`cmd/worker`、`cmd/scheduler` 共用領域邏輯與 Collie 資料庫，可分開擴充。程式執行留給隔離的 repair-runner。
- Collie 的 `internal/` 依責任分為 identity、workspace、source、intake、ticket、conversation、repository、analysis、workflow、policy、agent、repair、review、verification、audit、integration 及 platform。外部服務轉接器置於 integration。
- Airedale 與 Collie 各自維護 `db/migrations/V1__init.sql`、驗庫與權限。附件使用 S3 相容儲存。服務間走契約，不能直接讀寫對方的資料表。

R1 使用 make bootstrap、build、lint、test、verify、test-collie、build-collie-web 等目標。單一套件可用 build- 加目錄名建置，會先建置相依套件。make generate 更新兩份用戶端，make check-generated 比對契約與產物，make check-boundaries 檢查私有模組匯入。整庫建置保留既有回歸入口。以下目標待後續服務接通。

```text
make dev          make db-init       make e2e
make dev-collie   make dev-airedale
```

## 現有程式如何拆分

| 現有位置 | 目標與責任 |
| --- | --- |
| `client/`、`src/worker/views/`、`src/worker/routes/web.tsx` | 畫面與互動歸 airedale-web。查詢、授權和寫入歸 airedale 服務。將詳情、相簿等 HTML 片段改為資料契約，保留草稿隔離及三個檢視共用行為。 |
| `src/worker/lib/`、其餘路由、`migrations/` | 將來源行為重寫為 Go API，以 PostgreSQL 與 Flyway 取代 D1，移除 Workers、Wrangler 及 D1 專用驗庫與打包流程。 |
| `src/shared/` | 逐項判斷擁有者。顯示規則留前端、權限由服務判定、共用資料型別由契約產生。 |
| `src/cli/`、`scripts/build.mjs` | 兩個 CLI 獨立建置，只連公開 API。部署、首帳號及救援由受控維運工具執行，各專案不得清空其他專案輸出。 |
| `services/collie/` | 保留 Go 模組、領域邏輯、Flyway 初始化及驗庫。API 與背景工作可分程序執行，外部契約移至根目錄，修復環境獨立。 |
| `test/`、服務測試、Docker 與 Wrangler 設定 | 單元及整合測試隨專案移動。各服務擁有建置設定，跨服務情境及組合部署集中管理。 |

## 文件歸屬

根目錄 `docs/` 統一管理 adr、architecture、requirements、workflows、deployment、integrations、testing 及 tracking。過往規格和完成的計畫移至 history，修正引用並保留追溯關係。各專案保留專屬技術及操作指南。重寫 AGENTS.md 與 .agent-rules，讓新里程碑、任務卡及驗收依據一致。

## 驗證拆分是否完成

1. 從乾淨工作樹分別建置兩個前端、CLI 和各服務。前端只依賴公開契約及共用套件，不匯入後端內部模組。
2. 單獨安裝 Collie 可管理工作區及直接報案。單獨安裝 Airedale 可完成人工報案、留言與驗收。
3. 以同版發行包驗證 CLI 安裝、空庫初始化、同版重啟及異常拒絕。既有資料卷不參與測試。
4. 驗證原生 Webhook、DMZ 取件、重複通知及失權拒絕。確認報案人無法從 API 或畫面取得團隊草稿與私人附件。
5. 同步更新根目錄指令、容器建置、測試設定、操作手冊及專案規則。只保留新路徑，不提供舊路徑轉接。

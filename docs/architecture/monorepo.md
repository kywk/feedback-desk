# Monorepo 目錄與建置

> R 系列回歸參考。整併版先讀[U 系列基準](unified.md)，雙站、服務命名、獨立交付與預設觸發方式以新決策為準。

目錄依[專案結構](../../.agent-rules/project-structure.md)分工。R10 T24 的發行範圍以 [layout.json](../../deploy/v1/layout.json) 為準。設計依據見 [ADR 0012](../adr/0012-monorepo.md) 和 [ADR 0013](../adr/0013-go-postgres.md)。

## 目錄分工

```text
apps/
  airedale-web/          報案、對話、附件與驗收
  collie-web/            工作區設定、工程師工作台與審查
  airedale-cli/          報案 API 用戶端與 MCP 設定
  collie-cli/            工作區、來源、Agent、任務及工單 API 用戶端
services/
  airedale/              Go 來源 API、身分、附件、巡檢與報案 MCP 工具
  collie/                接單、內建來源、政策、AI 調度與領件 MCP
  dbcheck/               共用驗庫工具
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
deploy/                  隔離驗證設定與 V1 部署契約
tests/e2e/               跨專案端對端測試
scripts/                 全庫建置與驗證入口
docs/                    跨服務架構、需求與決策
```

## 建置與執行

- 根目錄用 pnpm Workspace 管理 TypeScript 專案，Go Workspace 整合各 Go module。各服務的 Go 入口位於自身的 `cmd/`。
- 兩個 Vue 3 前端分別建置與部署，可共用反向代理。使用 TypeScript、Vue 渲染函式、響應式狀態、CSS 與 Vite。單元測試使用 Node 內建測試器，瀏覽器驗證使用 Playwright。共用 UI 元件及由 OpenAPI 產生的型別與用戶端，路由與產品流程由各前端維護。
- Collie 採模組化單體。管理 API 由 `collie-management` 提供，背景工作與排程由 `collie-worker`、`collie-native` 承接。修復程式碼的執行環境由 repair-runner 隔離。
- Airedale、Collie 與 Webhook Receiver 各自維護 `db/migrations/V1__init.sql`、`db/manifest.json` 與權限。服務間依契約交換資料，禁止直接讀寫他庫。

根目錄先執行 `unset GOROOT`，離線依賴齊備時用 `make bootstrap OFFLINE=1`。依 [Makefile](../../Makefile) 選擇入口。

| 用途 | 指令 |
| --- | --- |
| 開發建置 | `make build` 或指定目標，如 `make build-collie-web`、`make build-collie-management` |
| 用戶端與邊界 | `make generate` 更新兩份用戶端，`make check-generated` 比對產物，`make check-boundaries` 檢查匯入 |
| 驗證 | `make verify` 執行 lint、產物比對與測試，`make e2e` 目前只接 R3 |
| 隔離驗庫 | [R2 三庫入口](../../deploy/r2/README.md)已退役，整併版見 [V1 部署契約](../../deploy/v1/README.md) |
| V1 離線組裝 | 依[建置說明](../../scripts/release/BUILD.md)執行 `scripts/release/build.sh <完整提交 SHA>`，以該版白名單及發行 manifest 核對產物 |

## 退役邊界

根目錄舊版 src、client、migrations、Workers／D1、Wrangler、`build-legacy`、Collie 舊 Dockerfile 及 `cmd/collie` 輪詢鏈已退役。舊版路徑僅供 Git 追溯。開發建置仍含 `collie-bridge-api`，不得納入發行包或啟動設定。兩套一般 CLI 僅走公開 API，特權操作依[受控維運契約](../../deploy/v1/README.md)辦理。

## 文件歸屬

根目錄 `docs/` 統一管理 adr、architecture、requirements、workflows、deployment、integrations、testing 及 tracking。過往規格和完成的計畫移至 history，修正引用並保留追溯關係。各專案保留專屬技術及操作指南。開發規則由 [AGENTS.md](../../AGENTS.md) 導讀。

## 拆分驗收條件（待整合驗證）

1. 從乾淨工作樹分別建置兩個前端、CLI 和各服務。前端只依賴公開契約及共用套件，不匯入後端內部模組。
2. 單獨安裝 Collie 可管理工作區及直接報案。單獨安裝 Airedale 可完成人工報案、留言與驗收。
3. 以同版發行包驗證 CLI 安裝、空庫初始化、同版重啟及異常拒絕。既有資料卷不參與測試。
4. 驗證原生 Webhook、DMZ 取件、重複通知及失權拒絕。確認報案人無法從 API 或畫面取得團隊草稿與私人附件。
5. 同步更新根目錄指令、容器建置、測試設定、操作手冊及專案規則。只保留新路徑，不提供舊路徑轉接。

# Collie 現代工作區系統機制與架構流程

[部署與收件總覽](overview.md) · [Monorepo 結構](monorepo.md) · [工單生命週期](../workflows/ticket-lifecycle.md) · [設計規格](../requirements/collie-ui-design.md) · [功能規格](../requirements/collie-workbench-spec.md) · [R12 任務卡](../tracking/tasks/R12.md)

本文件說明 Collie 現代工作區的前後端分層架構、看板跨欄強版本控制時序、Human-in-the-Loop（HITL）狀態流轉機制，以及已升級之安全工具鏈基線。

---

## 1. 前後端分層架構圖

```mermaid
flowchart TD
    subgraph Browser["瀏覽器端｜apps/collie-web（Vue 3.5.48 + Vite 8.4.5 + TS 6.0.3）"]
        Shell["App Shell（index.ts）\n左側攤平工作區 · 右上工作區設定 · 左下帳號選單"]
        WB["Workbench（workbench.ts）\n列表 / 看板雙模式 · 跨欄移動 Dialog · 雙欄詳情"]
        AI["AI 分析管線（analysis.ts）\nPM 分診 · RD 五維度評分 · 方案目標 · 審查歷史"]
        CTRL["HITL 控制與追蹤（control.ts / tracking.ts / resolution.ts）\n原生 Dialog · 強版本快照 · 收據與任務取消"]
        CFG["工作區管理（sources.ts / agent-settings.ts / RetentionPanel.ts）"]
        ACC["身分與權限層（access.ts / api.ts / forms.ts）\n同源 Bearer · 強 ETag If-Match · Idempotency-Key"]
        DEMO["合成範例預覽（demo-client.ts）\n記憶體模擬，嚴格隔離真實網路"]

        Shell --> WB
        Shell --> CFG
        WB --> AI
        WB --> CTRL
        WB --> CFG
        Shell --> ACC
        WB --> ACC
        CFG --> ACC
        Shell -. 僅預覽模式 .-> DEMO
    end

    subgraph Edge["同源 HTTPS Gateway（nginx）"]
        GW["/ → web/collie/ 靜態產物\n/api/v1/* → collie-management"]
    end

    subgraph Backend["後端服務群｜Go 1.27.5 Workspace"]
        MGMT["collie-management\n工單、控制、來源、AI 政策、授權 API"]
        WORK["collie-worker\nAI 調度、PM/RD 分析、方案驗證、Outbox 傳送"]
        NAT["collie-native + webhook-receiver\nJira / GitLab / Airedale 雙向同步與驗簽"]
        VAULT["collie-vault\n獨立 collie_vault 帳號密鑰操作"]
        RUN["collie-repair / repair-runner\n隔離沙箱修復與 MR 交付"]
    end

    subgraph Data["三庫隔離與儲存"]
        DB[("PostgreSQL 16\ncollie_app / collie_vault")]
        S3[("MinIO / S3\ncollie-evidence / collie-artifacts")]
    end

    ACC -->|HTTPS same-origin /api/v1| GW
    GW --> MGMT
    MGMT --> DB
    MGMT --> VAULT
    WORK --> DB
    WORK --> S3
    NAT --> DB
    RUN --> S3
```

---

## 2. 看板跨欄移動與強版本控制時序

跨欄移動卡片時，前端**不會**直接使用列表快取版本送出寫入，而是於使用者在原生 `<dialog>` 填入必要資訊並確認後，即時向後端讀取該單最新強版本 `ETag`，再攜帶 `If-Match` 與 `Idempotency-Key` 送出控制指令，徹底杜絕過期寫入與重複送單。

```mermaid
sequenceDiagram
    actor User as 維運／審查人員
    participant Board as Workbench 看板
    participant Dlg as 原生確認 Dialog
    participant API as collie-management (/api/v1)
    participant Worker as collie-worker

    User->>Board: 拖曳卡片或選取「移動至…」跨欄
    Board->>Dlg: 開啟 showModal() 並依目標欄位與來源渲染必填表單
    User->>Dlg: 選擇動作（如 takeover / close / reconcile）並填寫原因
    Dlg->>API: GET /workspaces/{id}/tickets/{tid}（取得最新強 ETag）
    API-->>Dlg: 200 OK + ETag: "vN"
    Dlg->>API: POST /tickets/{tid}/actions\nIf-Match: "vN"\nIdempotency-Key: <uuid>
    alt 版本吻合且具權限
        API-->>Dlg: 202 Accepted（OperationReceipt）
        API->>Worker: 封鎖舊工作寫入／排程新狀態任務
        Dlg->>Board: 顯示操作收據 ID 並重新載入工單清單
    else 版本過期（412）或失權（403）
        API-->>Dlg: 412 Precondition Failed / 403 Forbidden
        Dlg->>Board: 停止重送，顯示錯誤提示並保留現場供重新讀取
    end
```

---

## 3. Human-in-the-Loop（HITL）控制與審查狀態機

```mermaid
stateDiagram-v2
    [*] --> Triage: 多來源收件（Airedale / Jira / GitLab / 內建）
    Triage --> AI_Active: 自動觸發或人工啟動分析（analyze）
    AI_Active --> Waiting_Review: RD 產出方案（需獨立審查或中高風險）
    AI_Active --> Waiting_Reporter: PM 代理發出公開追問（達輪次上限則交人工）
    Waiting_Reporter --> AI_Active: 報案人公開補件（新 inputRevision）

    Waiting_Review --> Repair_Running: Reviewer 核准方案（approve，鎖定 planRevision + policyRevision）
    Waiting_Review --> AI_Active: Reviewer 退回方案（reject，附原因重分析）
    Waiting_Review --> Manual_Takeover: 工程師人工接手（takeover，封鎖舊 AI 寫入）

    AI_Active --> Manual_Takeover: 人工接手（takeover）
    AI_Active --> Paused: 暫停自動化（pause）
    Manual_Takeover --> AI_Active: 交回 AI（return_ai，重驗來源與政策）
    Paused --> AI_Active: 恢復／啟動分析（analyze）

    Repair_Running --> Verification: 隔離修復建立 MR 並人工部署
    Verification --> Waiting_Accept: Whippet 或人工實測通過並發送公開邀驗
    Waiting_Accept --> Closed: 報案人驗收通過／原單結案
    Waiting_Accept --> Triage: 報案人回報未解決（沿用原單展開新一輪）
    Closed --> Triage: 內建單重開（reopen，必填原因）
```

### 關鍵防護不變量（Invariants）
1. **接手即封鎖**：執行 `takeover`、`pause`、`close`、`cancel` 後，後端拒絕任何舊 `inputRevision` 或舊任務寫回，前端同步停用受影響之補件／寫入入口。
2. **過期核准自動失效**：若來源修訂（`sourceRevision`）、輸入修訂（`inputRevision`）或分析政策（`policyRevision`）變更，既有方案核准自動標記為失效，必須重新分析與審查。
3. **外部來源關單權界**：外部來源（Airedale / Jira / GitLab）之結案權歸屬原單系統；Collie 看板與詳情僅允許執行 `reconcile` 對帳，不得越權關單。
4. **公開與內部資料隔離**：AI 內部分析、五維度評分、程式碼路徑、內部團隊留言與操作收據絕不外洩至報案人可見回應。

---

## 4. 前後端安全工具鏈基線（CVE 清零）

| 層級 | 元件 | 升級後鎖定版本 | 安全查核狀態 |
| --- | --- | --- | --- |
| 前端執行期 | Node.js | **`26.15.1`**（`26.15.x`） | 修復 CVE-2026-143945（`JSON.parse()` UAF） |
| 套件管理 | pnpm | **`12.30.1`** | `pnpm audit --prod=false`：`No known vulnerabilities found` |
| 前端建置 | Vite / Vue / TypeScript | **`8.4.5`** / **`3.5.48`** / **`6.0.3`** | 修復 CVE-2026-140097（Vite 8 Dev Server） |
| 型別與契約 | `@types/node` / `openapi-typescript` / `yaml` / `ajv` | **`26.6.12`** / **`7.13.0`** / **`2.9.1`** / **`8.20.0`** | 契約與邊界檢查全數通過 |
| 後端語言 | Go Workspace Toolchain | **`1.27.5`** | 修復 CVE-2026-97053、CVE-2026-97044 等 6 項漏洞 |
| 後端核心模組 | `aws-sdk-go-v2` `v1.51.1`、`go-oidc/v3` `v3.22.0`、`go-jose/v4` `v4.1.9`、`otel` `v1.48.0`、`x/crypto` `v0.62.0` 等 | 全部最新穩定版 | 7 個 Go Modules `govulncheck ./...` 全數 `No vulnerabilities found.` |

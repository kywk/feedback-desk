# Collie 工作區 UI 設計規格（Design Spec）

[產品規格](product.md) · [功能規格](collie-workbench-spec.md) · [系統架構與流程](../architecture/collie-workspace-ui.md) · [介面回歸基準](acceptance.md) · [R12 任務卡](../tracking/tasks/R12.md)

本文件定義 **Collie 工作區（`apps/collie-web`）** 的視覺系統、元件幾何規格、資訊架構與無障礙基準，共用版型及版本依 [DESIGN.md](../../DESIGN.md)。

---

## 1. 設計原則（Operate Mode）

Collie 屬於高頻率、高正確性要求的營運操作後台（Operate surface），視覺設計必須服從任務效率與決策清晰度：

1. **精密克制（Operational Precision）**：版面重心留給工單資訊、AI 風險證據與人工決策操作；禁止裝飾性漸層、假圖表、無意義 Hero 大數字卡、眉標（eyebrow/kicker）與單側色條。
2. **零漂移元件規格**：同層級元件強制共用單一圓角與高度 Token，避免同列出現不同幾何形狀。
3. **高頻直達**：一般使用者 80% 以上的操作為切換工作區與檢視／處理工單，因此組織與工作區直接攤平於左側欄，一鍵直達工單佇列。
4. **狀態語義明確**：清楚區隔 AI 自動化狀態、Human-in-the-Loop（HITL）人工介入狀態、外部來源健康度與公開／內部資訊邊界。

---

### R13 AI 服務管理

沿用既有側欄、表單、間距、色彩與狀態元件。整合重複入口和說明，保留工單直達、人工接手與權限提示。以使用者要完成的事分層，避免把六項管理功能全展開在同一頁。

| 操作 | 預設畫面 | 需要時才展開 |
| --- | --- | --- |
| 連接 AI 服務 | 組織管理員選服務類型、填必要資訊、測試連線。建立遠端子專案前說明影響 | 協定、端點細節、診斷及識別碼，永不回顯金鑰 |
| 選擇 AI 助手 | 工作區管理員從已授權的服務名稱選取，查看用途與可用狀態，再分配角色 | 能力明細、進階條件、順序及備援 |
| 追蹤工作 | 顯示目前進度、需要誰處理及下一步。用「已送出停止要求」區別「已確認停止」 | 執行紀錄、可取得的用量、收據及去敏錯誤 |

一般操作不要求抄寫授權 ID、辨認協定代碼或理解版本號。錯誤須指出哪一步未完成、是否影響既有任務、誰能處理。例如「找得到助手，但還沒有派工權限。請聯絡組織管理員。」僅在已有拒權證據時顯示此訊息。未驗證派工權限須明示「尚未驗證」。

以首次設定、無可用助手、權限不足、同步失敗、停止待確認及人工接手驗收。維持鍵盤操作、可見焦點、文字狀態和窄螢幕可讀性，依既有雙引擎三寬度回歸。

首次引導依序選服務、工作內容、助手，再測試並完成設定。可略過並沿用人工處理，熟悉流程者可直接編輯。連線檢查不建立付費任務。範例工單試跑必須先顯示目的地、資料範圍及可能費用，由使用者另行觸發。呈現實際或明確標為估算的用量。

工單歷程以時間、可驗證事件、等待原因和下一步呈現。諮詢回覆標為「草稿，待人工確認」。停止要求送出後立即禁止舊任務寫入，證據不足時顯示「等待確認」，提供管理員查核入口。

## 2. 色彩與語義 Token

| Token | 色碼 | 用途 |
| --- | --- | --- |
| `--bg` | `#f5f7fa` | 主畫布背景 |
| `--surface` | `#ffffff` | 面板、表格、卡片、浮出選單與對話框表面 |
| `--surface-subtle` | `#eef5f0` | 分段切換底座、次級標籤背景 |
| `--surface-muted` | `#f7f9fb` | 看板欄位底色、表頭、規格明細底色 |
| `--ink` | `#1c293b` | 主要標題與高對比本文（對比度 ≥ 12:1） |
| `--ink-secondary` | `#3a4c61` | 次要說明、內文與表單標籤（對比度 ≥ 7:1） |
| `--muted` | `#58677a` | 時間戳、修訂號、輔助提示（對比度 ≥ 4.8:1） |
| `--line` / `--line-strong` | `#dfe5ec` / `#7f8b9b` | 結構邊框與表單控制項邊框 |
| `--accent` / `--accent-soft` | `#38734a` / `#eef5f0` | 主動作、選中態、AI 協作中狀態 |
| `--ok` / `--ok-soft` | `#157347` / `#e6f5ec` | 來源正常、驗證通過、已解決／已結案 |
| `--warn` / `--warn-soft` | `#9a4d09` / `#fef3e2` | 待人工審查（HITL）、人工接手、部分異常 |
| `--danger` / `--danger-soft` | `#b42318` / `#fdecea` | 退回方案、移除綁定、封鎖、高風險警示 |

### 來源品牌識別色（低飽和邊框＋淡底）

- **Airedale**：底 `#edf8f5`、框 `#b7dfd7`、字 `#0b5d54`
- **Jira**：底 `#eef4fd`、框 `#c5d7f5`、字 `#1d4e89`
- **GitLab**：底 `#fdf3eb`、框 `#f3d0b5`、字 `#9b4212`
- **內建來源**：底 `--surface-muted`、框 `--line`、字 `--ink-secondary`

---

## 3. 嚴格幾何規格（圓角與高度）

禁止在元件內硬編碼 `border-radius`（如 `999px`、`12px`、`14px`）或隨意微調控制項高度，全部強制對應下表：

### 3.1 三階圓角系統

| 層級 Token | 數值 | 適用元件 |
| --- | --- | --- |
| `--radius-xs` | `4px` | 所有微型標籤與角標：`.badge`、`.source-tag`、`.chip`、`.role-tag`、`.tab-count`、`.score-pill`、`.external-id`、`.switch-btn` |
| `--radius-sm` | `8px` | 所有互動控制項與條狀元件：`button`、`input`、`select`、`textarea`、`.tab-btn`、`.view-switch`、`.nav-item`、`.source-pill`、`.readiness-bar`、`.progress-banner`、`.move-note` |
| `--radius-md` | `12px` | 所有容器與卡片：`.panel`、`.table-wrapper`、`.kanban-col`、`.kanban-card`、`.agent-card`、`.msg-card`、`.target-card`、`.history-card`、`.account-popover`、`.ws-popover`、`dialog` |

### 3.2 控制項高度

| 層級 Token | 數值 | 適用元件 |
| --- | --- | --- |
| `--h-tag` | `1.375rem`（`22px`） | 所有標籤、來源標籤、狀態徽章、角色標籤、計數角標 |
| `--h-compact` | `2rem`（`32px`） | 卡片內移動下拉選單、分頁按鈕、來源健康條、圖示按鈕、橫幅操作鍵 |
| `--h-button` | `36px` | 一般按鈕 |
| `--h-control` | `40px` | 輸入框、篩選下拉選單、列表／看板切換器、就緒狀態條 |

---

## 4. 排版與圖示規範

- **字體家族**：無襯線主字體 `"Inter", "Noto Sans TC", "PingFang TC", "Microsoft JhengHei", system-ui, sans-serif`；編號、修訂版、Digest 與 Slug 採用等寬字體 `"JetBrains Mono", "SFMono-Regular", ui-monospace, Menlo, monospace`。
- **字階**：`body` `14px`、`h1` `24px`、`h2` `18px`、`h3` `0.98rem`、`h4` `0.9rem`、`small/time` `0.82rem`；數字、時間、分數與計數強制開啟 `font-variant-numeric: tabular-nums`。
- **閱讀行寬**：長篇說明與留言（`.prose`）限制 `max-width: 72ch`、`line-height: 1.62`。
- **統一圖示**：所有圖示皆由 `apps/collie-web/src/icons.ts` 提供內聯 SVG（`stroke-width: 1.75`、`stroke-linecap: round`、`aria-hidden: true`），嚴禁以 Emoji 取代介面圖示。

---

## 5. 資訊架構與版面佈局

```mermaid
flowchart LR
    subgraph Sidebar["左側導覽欄（248px / 收合 68px）"]
        Brand["Collie 品牌首頁"]
        Orgs["攤平組織 → 工作區清單\n（點選直達該區工單佇列）"]
        OrgAdmin["組織管理（限管理員）\n組織與授權"]
        Account["左下角更多功能\n身分角色 · 登出"]
    end

    subgraph Main["主工作區（Workspace Frame）"]
        Topbar["頂部工具列\n收合按鈕 ＋ 工作區名稱 / slug ＋ 右上「工作區設定」選單"]
        Content["主內容區\n工單佇列（列表／看板） · 工單雙欄詳情 · 來源／AI／保存／授權頁"]
    end

    Sidebar --> Main
```

### 5.1 導覽歸屬原則

- **左側欄主區域**：直接攤平「組織分組標題 → 底下所有工作區」，點擊任意工作區立即切換並顯示該區工單佇列；支援桌面一鍵收合為 `68px` 圖示欄（工作區合為單一入口，游標停留或鍵盤聚焦顯示名稱）。
- **工作區右上方「工作區設定」選單**：收納所有跟著單一 Workspace 走的管理功能（**來源連線設定**、**AI 代理與政策**、**AI 執行監控**、**保存與合規**）。不放置低頻率的「重新整理權限」按鈕於頂部工具列。
- **左側欄下半部「組織管理」分區**：僅放置跨工作區的組織層級功能（**組織與授權**）。
- **左下角更多功能**：展開時向上、收合時向右上，依權限提供工單與管理捷徑，顯示使用者身分、目前工作區角色、備用的「重新整理權限」與「登出」。

### 5.2 響應式斷點（對齊 375 / 768 / 1280px 回歸）

| 斷點 | 行為 |
| --- | --- |
| `≥ 1280px`（寬桌機） | 預設展開左側欄、4 欄看板（人工模式 3 欄）、工單表格無橫向捲動、工單詳情採左主欄＋右側 `352px` Sticky Inspector 雙欄 |
| `961px ～ 1279px`（中平板） | 側欄預設收合，1152px 以下看板自動收斂為 2 欄；工單詳情於 `≤ 68rem` 轉為單欄垂直流 |
| `≤ 960px`（小平板／手機 375px） | 左側欄收為頂部漢堡按鈕滑出抽屜；工單表透過 `@container (width < 680px)` 自動轉為帶欄位標籤的堆疊卡片；看板轉為單欄 |

---

## 6. 現代 Web 平台與無障礙規範

- **響應式資料表**：採標準 `<table>`、`<thead>`、`<tbody>`、`<th scope>` 語義與外層 `.table-wrapper`（`tabindex="0"`、`role="region"`、`container-type: inline-size`）。
- **原生對話框**：所有確認動作（看板跨欄移動、核准／退回方案、人工接手、取消任務等）一律使用原生 `<dialog>` 搭配 `showModal()`，並強制套用 `dialog:modal { overscroll-behavior: contain }` 與 `dialog::backdrop { overflow: hidden; overscroll-behavior: contain }` 防止背景捲動穿透。
- **焦點與鍵盤**：全站統一 `:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px }`；「更多功能」與「工作區設定」浮出選單不使用全頁遮罩。點選單外的欄位一次即可關閉選單並聚焦欄位，按 `Esc` 或點空白處則回焦開啟按鈕。行動版抽屜開啟時保留遮罩並停用背景操作。看板除滑鼠拖放外，僅有移動權限的角色在卡片上看到原生 `<select>`「移動至…」以確保鍵盤與行動裝置完全可操作。

# Collie 工作區 UI 設計規格（Design Spec）

[產品規格](product.md) · [功能規格](collie-workbench-spec.md) · [系統架構與流程](../architecture/collie-workspace-ui.md) · [介面回歸基準](acceptance.md) · [R12 任務卡](../tracking/tasks/R12.md)

本文件定義 **Collie 工作區（`apps/collie-web`）** 的視覺系統、元件幾何規格、資訊架構與無障礙基準，作為 R12 與後續前端開發的唯一設計依據。

---

## 1. 設計原則（Operate Mode）

Collie 屬於高頻率、高正確性要求的營運操作後台（Operate surface），視覺設計必須服從任務效率與決策清晰度：

1. **精密克制（Operational Precision）**：版面重心留給工單資訊、AI 風險證據與人工決策操作；禁止裝飾性漸層、假圖表、無意義 Hero 大數字卡、眉標（eyebrow/kicker）與單側色條。
2. **零漂移元件規格**：同層級元件強制共用單一圓角與高度 Token，避免同列出現不同幾何形狀。
3. **高頻直達**：一般使用者 80% 以上的操作為切換工作區與檢視／處理工單，因此組織與工作區直接攤平於左側欄，一鍵直達工單佇列。
4. **狀態語義明確**：清楚區隔 AI 自動化狀態、Human-in-the-Loop（HITL）人工介入狀態、外部來源健康度與公開／內部資訊邊界。

---

## 2. 色彩與語義 Token

| Token | 色碼 | 用途 |
| --- | --- | --- |
| `--bg` | `#f4f6f6` | 主畫布背景 |
| `--surface` | `#ffffff` | 面板、表格、卡片、浮出選單與對話框表面 |
| `--surface-subtle` | `#edf2f1` | 左側欄、分段切換底座、次級標籤背景 |
| `--surface-muted` | `#f7f9f9` | 看板欄位底色、表頭、規格明細底色 |
| `--ink` | `#12282a` | 主要標題與高對比本文（對比度 ≥ 12:1） |
| `--ink-secondary` | `#3b5356` | 次要說明、內文與表單標籤（對比度 ≥ 7:1） |
| `--muted` | `#5b7174` | 時間戳、修訂號、輔助提示（對比度 ≥ 4.8:1） |
| `--line` / `--line-strong` | `#d6e0df` / `#b4c5c4` | 結構邊框與表單控制項邊框 |
| `--accent` / `--accent-soft` | `#0b635b` / `#e3f2ef` | 主動作、選中態、AI 協作中狀態 |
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
| `--radius-xs` | `4px` | 所有微型標籤與角標：`.badge`、`.source-tag`、`.chip`、`.role-tag`、`.tab-count`、`.score-pill`、`.external-id`、`.avatar-badge`、`.ws-mini-badge`、`.switch-btn` |
| `--radius-sm` | `6px` | 所有互動控制項與條狀元件：`button`、`input`、`select`、`textarea`、`.tab-btn`、`.view-switch`、`.nav-item`、`.source-pill`、`.readiness-bar`、`.progress-banner`、`.move-note` |
| `--radius-md` | `8px` | 所有容器與卡片：`.panel`、`.table-wrapper`、`.kanban-col`、`.kanban-card`、`.agent-card`、`.msg-card`、`.target-card`、`.history-card`、`.account-popover`、`.ws-popover`、`dialog` |

### 3.2 三階高度系統

| 層級 Token | 數值 | 適用元件 |
| --- | --- | --- |
| `--h-tag` | `1.375rem`（`22px`） | 所有標籤、來源標籤、狀態徽章、角色標籤、計數角標 |
| `--h-compact` | `2rem`（`32px`） | 卡片內移動下拉選單、分頁按鈕、來源健康條、圖示按鈕、橫幅操作鍵 |
| `--h-control` | `2.375rem`（`38px`） | 主要按鈕、輸入框、篩選下拉選單、列表／看板切換器、就緒狀態條 |

---

## 4. 排版與圖示規範

- **字體家族**：無襯線主字體 `"Inter", "Noto Sans TC", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`；編號、修訂版、Digest 與 Slug 採用等寬字體 `"JetBrains Mono", "SFMono-Regular", ui-monospace, Menlo, monospace`。
- **固定 `rem` 字階**：`body` `15px`、`h1` `1.25rem`、`h2` `1.12rem`、`h3` `0.98rem`、`h4` `0.9rem`、`small/time` `0.82rem`；數字、時間、分數與計數強制開啟 `font-variant-numeric: tabular-nums`。
- **閱讀行寬**：長篇說明與留言（`.prose`）限制 `max-width: 72ch`、`line-height: 1.62`。
- **統一圖示**：所有圖示皆由 `apps/collie-web/src/icons.ts` 提供內聯 SVG（`stroke-width: 1.75`、`stroke-linecap: round`、`aria-hidden: true`），嚴禁以 Emoji 取代介面圖示。

---

## 5. 資訊架構與版面佈局

```mermaid
flowchart LR
    subgraph Sidebar["左側導覽欄（248px / 收合 68px）"]
        Brand["Collie 品牌 ＋ 收合按鈕"]
        Orgs["攤平組織 → 工作區清單\n（點選直達該區工單佇列）"]
        OrgAdmin["組織管理（限管理員）\n組織與授權"]
        Account["左下角帳號選單\n身分角色 · 登出"]
    end

    subgraph Main["主工作區（Workspace Frame）"]
        Topbar["頂部工具列\n工作區名稱 / slug ＋ 右上「工作區設定」選單"]
        Content["主內容區\n工單佇列（列表／看板） · 工單雙欄詳情 · 來源／AI／保存／授權頁"]
    end

    Sidebar --> Main
```

### 5.1 導覽歸屬原則

- **左側欄主區域**：直接攤平「組織分組標題 → 底下所有工作區」，點擊任意工作區立即切換並顯示該區工單佇列；支援桌面一鍵收合為 `68px` 圖示欄（工作區以單字首縮寫徽章呈現，hover 顯示完整名稱）。
- **工作區右上方「工作區設定」選單**：收納所有跟著單一 Workspace 走的管理功能（**來源連線設定**、**AI 代理與政策**、**保存與合規**）。不放置低頻率的「重新整理權限」按鈕於頂部工具列。
- **左側欄下半部「組織管理」分區**：僅放置跨工作區的組織層級功能（**組織與授權**）。
- **左下角帳號選單**：向上彈出使用者身分、目前工作區角色、備用的「重新整理權限」與「登出」。

### 5.2 響應式斷點（對齊 375 / 768 / 1280px 回歸）

| 斷點 | 行為 |
| --- | --- |
| `≥ 1280px`（寬桌機） | 展開左側欄、4 欄看板、工單表格無橫向捲動、工單詳情採左主欄＋右側 `352px` Sticky Inspector 雙欄 |
| `832px ～ 1152px`（中平板） | 看板自動收斂為 2 欄；工單詳情於 `≤ 68rem` 轉為單欄垂直流 |
| `≤ 832px`（小平板／手機 375px） | 左側欄收為頂部漢堡按鈕滑出抽屜；工單表透過 `@container (width < 680px)` 自動轉為帶欄位標籤的堆疊卡片；看板轉為單欄 |

---

## 6. 現代 Web 平台與無障礙規範

- **響應式資料表**：採標準 `<table>`、`<thead>`、`<tbody>`、`<th scope>` 語義與外層 `.table-wrapper`（`tabindex="0"`、`role="region"`、`container-type: inline-size`）。
- **原生對話框**：所有確認動作（看板跨欄移動、核准／退回方案、人工接手、取消任務等）一律使用原生 `<dialog>` 搭配 `showModal()`，並強制套用 `dialog:modal { overscroll-behavior: contain }` 與 `dialog::backdrop { overflow: hidden; overscroll-behavior: contain }` 防止背景捲動穿透。
- **焦點與鍵盤**：全站統一 `:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px }`；浮出選單支援 `Esc` 與點擊外部關閉；看板除滑鼠拖放外，每張卡片皆提供原生 `<select>`「移動至…」以確保鍵盤與行動裝置完全可操作。

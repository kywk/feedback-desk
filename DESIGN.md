---
design-version: 2.2.0
navigation-pattern: sidebar
---

# Airedale 介面規範

本頁描述已實作的介面，足以重建同一套畫面。操作依據為 [Q21～Q28](docs/requirements/unified-airedale.md#第四輪已定案)，程式接點見 [SHELL](apps/airedale-web/SHELL.md)。2.2.0 新增官網設計規範（中英雙語）並對齊七產品線（Airedale 含 Collie、Bloodhound、Charlotte、Corgi、Husky、Pointer、Whippet）官網導覽、區塊順序與視覺語言；產品內頁設計仍延續 2.1.0。字體、間距、登入框架、共用元件、導覽版型與官網共用規範屬產品線共用，重大設計變更須同步更新所有七個關聯專案。

## 原則

1. 任何時候都看得到「現在等誰、我能做什麼」。
2. 原文、AI 內容、團隊草稿與正式回覆一眼可分。
3. 失權時先清空，再說明原因。過期時封鎖寫入，要求重讀。
4. 狀態一律用圖示加文字，不靠顏色、動畫或虛構百分比。

## 視覺變數

共用值在 [packages/ui](packages/ui/src/style.css)，品牌值在 [style.css](apps/airedale-web/src/unified/style.css)。

| 項目 | 值 |
| --- | --- |
| 品牌主色／懸停／淺色 | `#147566`／`#105E52`／`#ECF4F3` |
| 背景／表面／框線 | `#F5F7FA`／`#FFFFFF`／`#DFE5EC` |
| 主要文字／次要文字 | `#1C293B`／`#58677A` |
| 欄位框線／焦點環 | `#8998A8`／`#2169CE` 3px，外距 3px。深色側欄用 `#FFD166` |
| 提示底色／文字 | `#FFF1CD`／`#674503` |
| 未讀點 | `#175BB8`，附「未讀」名稱 |
| 側欄底色 | `color-mix(in srgb, 主色 34%, #091629)` |
| 字體 | Inter、Noto Sans TC、PingFang TC、Microsoft JhengHei、system-ui |
| 字級 | 內文 14／1.55，標題 24，段落標題 18，導覽 15，分組 12，輔助 13，登入標題 28 |
| 間距與圓角 | 4px 單位，區塊間距 16，面板內距 20，內容外距 24。圓角控制項 8、面板 12 |
| 控制項高度 | 按鈕 36、密集 32、欄位 40、登入 48。800px 以下附件按鈕 44 |

時間以本機時區顯示為 `2026/12/29 02:26`。無效時間顯示「時間不明」。稽核與執行紀錄另含秒數。

## 版型與斷點

| 寬度 | 行為 |
| --- | --- |
| 1280px 以上 | 側欄 248px，預設展開 |
| 961～1279px | 側欄 68px，預設收合，保留圖示名稱與選區入口 |
| 960px 以下 | 側欄改為模態抽屜，Esc 關閉並還原焦點。清單與看板兩欄 |
| 窄於 68rem | 詳情改單欄，進度區置前且預設收合 |
| 800px 以下 | 登入改上下排列，面板內距 16 |
| 620px 以下 | 清單與看板單欄 |

- 外殼為深色側欄、64px 白色頂列與內容區。內容最寬 1180px，表單 690px。頂列依序為側欄切換、工作區、目前頁名、登出。
- 登入頁左側插畫 55%、右側表單 45%。高度低於 600px 隱藏插畫。
- 側欄偏好只存分頁的 sessionStorage，預設首頁依使用者與工作區存 localStorage。

## 導覽與權限

| 分組 | 頁面（網址） | 可見身分 |
| --- | --- | --- |
| 無標題 | 首頁 `home` | 所有成員 |
| 報案中心 | 我要報案 `new`、我的報案 `reports` | reporter、developer |
| 處理工作台 | 全部工單 `tickets` | developer、reviewer、viewer |
| 處理工作台 | 我的待辦 `todo`、待人工介入 `handoffs`、問題案例 `cases` | developer |
| AI 協作 | AI 任務 `tasks`／待審查 `reviews`／執行紀錄 `runs` | developer／reviewer／workspace_admin |
| 知識庫 | 問題知識 `knowledge`、文件與規格 `documents` | developer、reviewer、viewer |
| 報表與統計 | 工作區營運與 AI 成效 `metrics` | developer、reviewer、viewer |
| 設定 | 工作區設定 `settings`、整合與來源 `sources` | workspace_admin |
| 設定 | 系統管理 `system` | 平台管理員、組織管理員 |
| 設定 | 個人設定 `profile` | 所有成員 |

網址為 `#/{workspaceId}/{page}[/{ticketId}][?filter=]`。登入、選區及公開入口為 `#/login`、`#/choose`、`#/public`、`#/lookup`。側欄、首頁捷徑、網址與預設首頁共用 [routes.ts](apps/airedale-web/src/unified/routes.ts) 的同一組規則，無權網址改回首頁。

## 狀態用語

| 類型 | 顯示 |
| --- | --- |
| 進度 | ◷ 已受理、▷ 分析中、✎ 待補件、◇ 待審查、● 人工處理中、⚙ 修復中、◇ 驗證中、◎ 待驗收、✓ 已結案 |
| 人工控制（優先顯示） | ■ 已封鎖、◎ 等待人工接手、● 人工處理中、Ⅱ 等待人工接單 |
| AI 任務 | ◷ AI 排隊中、▷ AI 分析中、◫ AI 停止中、◇ 待對帳、⚠ AI 分析未完成、✓ AI 分析完成、■ 已停止 |
| 內容出處 | AI 產生、AI 草擬・人工確認、AI 輔助編輯、人工回覆 |

沒有派工、執行確認或收據時顯示待確認或待對帳，不推定完成。等待接手與 AI 停止中可同時出現。看板四欄為待處理、處理中、等待回覆、已完成，各欄只計本頁。

## 互動與回饋

| 情境 | 行為 |
| --- | --- |
| 同工作區換頁 | 側欄與頂列不動，新頁標題立即出現，舊內容立即清空。超過 250ms 才顯示「載入中…」 |
| 切換組織或工作區、登出 | 整個外殼移除，重新驗權後才顯示 |
| 登入送出 | 表單留在原處，按鈕顯示「登入中…」。失敗保留帳號，清除密碼 |
| 403／404 | 清空案件，關閉對話框，聚焦含「權限已變更」的提示。角色變更或無權進入時回選區 |
| 401 | 清除全部狀態並回登入 |
| 412 | 停用舊操作，提示案件已更新並要求重讀 |
| 503 或離線 | 保留目前頁資料與位置，提供重試 |
| 結果不明 | 沿用同一操作鍵重試，或先核對收據 |
| 空清單 | 說明目前沒有符合條件的案件，篩選列保留 |

- 清單每頁 50 筆，欄位為案件、狀態、來源、最後更新。整列可點。清單與看板用分段按鈕切換，不重新查詢。
- 詳情有對話框、右下面板及單頁三種檢視。順序為標題與狀態、固定的等待對象與下一步、可用操作、原文與對話，右側為進度與責任。返回時還原頁次、篩選、捲動與焦點。
- 看板可拖放，也可用選單移動，兩者都須確認。高風險操作先展開證據並填寫理由。
- 附件支援貼圖、拖放與選檔，單檔 32 MiB。縮圖接近畫面才載入，左右鍵切換，Esc 先關預覽再關詳情。

## 無障礙與效能

- 目標 WCAG 2.2 AA。換頁後焦點移至 `h1`，標題不畫焦點環。互動元件一律顯示焦點環，狀態變化使用 `status` 或 `alert`。遵循減少動態與強制色彩模式。
- 登入前只下載外殼與登入元件。預算為 JS gzip 60 KB、CSS gzip 5 KB、圖片 100 KB。2026-12-29 實測為 47、2.6、68 KB。
- 同工作區換頁只等待一輪並行驗權，再讀頁面資料。
- 靜態檔壓縮並以內容雜湊長期快取，HTML 每次重驗。API 不壓縮，以保留強 ETag。

## 畫面清單

正式 Vue 元件同時供[合成預覽](apps/airedale-web/PREVIEW.md)使用。下列各列須能操作並觀察結果。預覽不送外部請求，正式包不含模擬入口。

| 畫面 | 操作與觀察 |
| --- | --- |
| 01 登入與公開入口 | 切換登入、限單查詢、公開報案。公開頁無內部導覽。 |
| 02 首頁與我的報案 | 切角色、工作區、預設首頁，從待補件進入正確單號，退回保留清單位置。 |
| 03 新增報案 | 只填標題及描述，貼圖、拖放、移除附件，重送取得同一單號。 |
| 04 詳情與對話 | 排隊轉分析、追問、回覆、要求真人與異議。看見內容出處，不能讀團隊草稿。 |
| 05 處理工作台 | 清單與看板間保留篩選，檢查未讀、分頁、附件、來源與無權空狀態。 |
| 06 AI 分析 | 展開信心、風險、引用與缺證，覆寫優先度，拒絕過期結果。 |
| 07 人工審查 | 接手、檢視停止中、退回方案、交回 AI。高風險不提供快速核准。 |
| 08 任務監控 | 檢視平行任務、失敗、成本未知、待對帳禁止重試。 |
| 09 工作區與 AI | 顯示能力、連線、預算與缺權。停用 AI 仍可人工處理。 |
| 10 知識與報表 | 確認候選、撤權後隱藏引用，分開呈現逾期與確認解決。 |

## 驗收

依[瀏覽器回歸](tests/e2e/README.md)以 Chromium、WebKit 驗 375、768、1280px。版型變更另驗 960、961、1279px、低高度、200% 放大、鍵盤與橫向溢位。合成畫面、實際 API 與實站結果分列。

## 官網設計規範 / Website Design Specification

### 定位與建置入口 / Scope & Build Entrypoint

- **原始碼與建置 / Source & Build**：官網原始碼位於 `site/`（`index.html`、`styles.css`、`app.js`），由 `scripts/site/build.mjs` 組裝輸出至 `_site/`，同步複製 `apps/airedale-web/src/brand/` 單一來源品牌資產（`mark.svg`、`favicon.svg`、`login-art.webp`）並將 Vue 3 合成預覽建置至 `_site/preview/preview.html`。
- **零外部連線 / Zero External CDN**：所有字型、圖示與互動腳本皆由同源靜態檔案或系統字型堆疊（`"Inter", "Noto Sans TC", "PingFang TC", "Microsoft JhengHei", system-ui, sans-serif`）提供，禁止載入外部字型或第三方 CDN 腳本。
- **語系範圍 / Localization Scope**：官網預設以英文（`<html lang="en">`）載入，可透過頂列語言切換器（`EN` / `繁中`）即時在頁面內切換完整繁體中文（`zh-TW`）內容。雙語對齊範圍僅限專案官網與本 `DESIGN.md` 文件；核心產品介面維持原定繁體中文規範。

### 頂部導覽列規範 / Top Navigation Bar (Bloodhound Model + Pointer Locale Switcher)

- **主色底與對比 / Primary Header & Contrast**：固定於頂部（`position: sticky`，高度 `64px` / `--header-height`），底色採用產品主色 `--color-brand-primary`（`#147566`）、前景文字 `#ffffff`，具細微陰影 `0 2px 12px rgb(0 0 0 / 0.14)`，焦點環為 `#ffffff`（對比度符合 WCAG 2.2 AA）。
- **品牌識別框 / Brand Mark Separation**：因 `mark.svg` 內含同色主底，於主色導覽列左側加上白底圓角邊框（`background: #ffffff; padding: 2px; border-radius: var(--radius-md);`）確保識別清晰，後方接產品名稱與版本徽章。
- **導覽圖示 / Leading Nav Icons**：每個主要章節連結文字前皆放置 18–20px inline SVG 線條圖示（`stroke="currentColor"`），桌面版保持單行不換行（`white-space: nowrap`）。
- **右側控制項 / Right-Aligned Controls**：依序配置分段式語言切換器（`role="group"`、`EN` `data-locale="en"` 與 `繁中` `data-locale="zh-TW"`，含 `aria-pressed` 狀態）、`Live Demo`（導向 `./preview/preview.html`，標記 `data-nav-demo="true"`）與 `GitHub`（導向 `https://github.com/kywk/feedback-desk`）。
- **響應式抽屜 / Responsive Drawer (`<= 960px`)**：窄螢幕顯示漢堡鈕（`#nav-toggle`，`aria-expanded` / `aria-controls`），展開高對比深色抽屜（`--color-navigation`）收納全部導覽連結、語言切換、`Live Demo` 與 `GitHub`。支援點擊連結、外部點擊與 `Escape` 關閉並將焦點還原至 `#nav-toggle`，在 `1440×900` 與 `390×844` 皆無水平溢位。

### 五段式區塊順序與敘事口吻 / Five-Section Order & User-Oriented Copy

`<main>` 內嚴格依下列五段順序編排，並以使用者情境與故事口吻撰寫，減少過深技術細節（進階設定導引至儲存庫文件）：

1. **Hero (`#top`)**：雙欄呈現產品核心價值、使用者導向行動按鈕（`Live Demo`、`Explore UI Prototype`、`Quick Start`）、三項重點摘要（`<dl>`），以及右側品牌插畫（`login-art.webp`）與狀態生命週期條。
2. **Core Value (`#core-value`)**：**先說明目前實務痛點，再提出 Airedale 解方**——對比分散管道與黑箱 AI 造成的等待不透明，說明單一工作區、清楚內容出處與人工可控閘門如何幫助報案人與工程師。
3. **UI / UX Preview (`#workbench`)**：採用 Airedale 正式設計系統（深色 `--color-navigation` 側欄、64px 頂列、角色切換 `Reporter` / `Engineer` / `Admin`、清單／看板切換與五個核心分頁）提供可互動介面原型，並附直接開啟完整 `Live Demo` 的按鈕。
4. **Project-Specific Sections (`#principles`, `#status-system`, `#architecture`)**：依序說明四大設計原則、統一狀態用語與前端效能預算，以及四層單站信任邊界架構。
5. **Simple Quick Start (`#quickstart`)**：精簡入門指引，分為「免後端瀏覽器線上展示（`./preview/preview.html`）」與「本機建置與文件導覽」，不堆疊繁瑣維運指令。

### 合成資料展示與多角色登入 / Synthetic Live Demo & Role-Selector Login

- **直接開啟合成展示**：所有 `Live Demo` 連結皆指向本機／Pages 建置的 `./preview/preview.html`（純前端 Vue 3 合成預覽，設定 `connect-src 'none'` 不連線外部後端）。
- **登入頁直選角色**：預覽預設進入登入畫面（`#/login` 語意對應之預覽狀態），使用者可直接在登入卡片的「合成身分」下拉選單切換 `報案人`、`工程師`、`管理者` 並登入體驗對應權限與 11 種模擬情境，無須修改正式核心產品頁面（`apps/airedale-web/src/unified/*`）。

### 跨專案同步規範 / Cross-Project Synchronization Governance

- 本規範屬於七個關聯產品線（**Airedale（含 Collie）、Bloodhound、Charlotte、Corgi、Husky、Pointer、Whippet**）共用網站設計契約的一部分。
- 凡涉及字體、間距、共用色彩語意、頂部導覽列結構、語言切換器、五段式區塊順序、登入框體或共用元件的重大設計變更，**必須在同一任務或對應計畫內同步檢視並更新上述七個專案的實作、各自 `DESIGN.md` 與跨解析度回歸驗證**。

---
design-version: 1.0.0
navigation-pattern:
  airedale: topbar
  collie: sidebar
---

# Airedale 與 Collie 介面規範

Airedale 供報案人與團隊提交、追蹤、補件及驗收原單。Collie 供成員跨來源處理工單、派工與審查。兩者共用 [UI 樣式](packages/ui/src/style.css) 與登入插畫版型，各自保有身份驗證、資料可見性與操作授權。業務細節依[產品規格](docs/requirements/product.md)、[介面回歸](docs/requirements/acceptance.md)與 [Collie 工作區規格](docs/requirements/collie-ui-design.md)。

## 品牌與色彩

兩款犬種圖像均為暫定版。[Airedale 資產](apps/airedale-web/src/brand)與 [Collie 資產](apps/collie-web/src/brand)各含完整識別 logo.png、導覽 mark.svg、分頁 favicon.svg 與登入插畫 login-art.png。公開表單與高密度工單頁使用小圖示和產品名，保留完整識別供品牌展示。

| CSS 變數 | Airedale | Collie |
| --- | --- | --- |
| `--color-brand-primary` | #147566 | #38734A |
| `--color-brand-hover` | #105E52 | #295A39 |
| `--color-brand-subtle` | #ECF4F3 | #EEF5F0 |
| `--color-navigation` | 主色 34% 混合 #091629 | 同左 |

共用 `--color-surface` #fff、`--color-background` #f5f7fa、`--color-text-primary` #1c293b、`--color-text-secondary` #58677a、`--color-border` #dfe5ec。狀態保留成功、警告、失敗及來源語意色，另附文字。內部草稿與公開留言須清楚區隔。

## 字體、密度與共用元件

- 本機 Inter、Noto Sans TC、蘋方、微軟正黑體與系統無襯線字體依序備援。本文 `--font-size-body` 14px，頁標 24px、區塊 18px、導覽 15px、分組 12px。線性圖示 20 或 22px，純圖示按鈕提供名稱與可見焦點。
- `--spacing-unit` 4px，桌面內容外距 24px，`--radius-sm`、`--radius-md`、`--radius-lg` 分別 8、12、16px。一般按鈕 36px，欄位與導覽列項目 40px。Collie 密集控制項保留 32px，標籤保留 4px 圓角。多行案件、附件與動作列依內容撐高。
- 表格標頭、清單、看板、對話框採白色表面和淺框線。使用原生下拉與確認視窗，Esc 關閉後焦點回原操作。單純成功通知靠右上顯示約三秒，重複操作成功時重新計時。錯誤、進度、待確認事項、收據和限單憑證保留於操作位置。
- 桌機登入頁左 55% 淡品牌色與等比例完整插畫，附產品名及定位。右 45% 白底，表單最寬 400px，欄位和登入按鈕 48px。寬度不超過 800px 改上下排列，高度不超過 600px 隱藏插畫。Collie 保留本機登入、OIDC 與獨立合成預覽。

## 導覽與特有操作

- Airedale 深色頂欄高 `--header-height` 64px。預設公開報案，可直達限單查詢或登入，登入頁仍可回公開入口。登入後按專案顯示案件及新增報案，次列提供清單、看板與重新整理，右上更多功能提供登出。800px 以下含邊界改用開合選單。保留單頁、詳情、面板、附件相簿、草稿隔離與單次憑證。
- Collie 深色側欄 `--sidebar-width` 248px、`--sidebar-collapsed-width` 68px。1280px 起預設展開，961 至 1279px 預設收合，960px 以下含邊界用抽屜。內容頂列左側按鈕切換，桌面偏好存於 collie.sidebar.collapsed，抽屜獨立。展開直接列組織與工作區，收合以單一入口展開清單。左下更多功能往上或往右上開啟，依權限顯示工作區、管理、個人及登出。右上工作區設定與組織授權快捷保留相同權限。沒有 AI 仍可人工處理。
- 品牌回目前首頁。按 Esc 或點空白處關閉選單時，焦點回到開啟按鈕。點選單外的可聚焦欄位時，關閉選單並保留欄位焦點。抽屜開啟時背景不可操作。動態轉場 180ms，尊重減少動態效果偏好。

## 驗收與聯動

目標 WCAG 2.2 AA。以鍵盤、可見焦點、200% 放大、低高度、無整頁橫向溢位與權限分流驗收。Chromium 和 WebKit 至少測 375、768、1280px。建置兩個 web 套件後，以可載入 Playwright 的 Node 執行 `node tests/e2e/ui-alignment.cjs`，可設定 UI_SCREENS 保存合成畫面。另跑兩個套件測試、焦點及 Collie 業務瀏覽器回歸。

字體、間距、色彩語意、登入框架與共用元件變更須聯動 Airedale、Collie、Bloodhound、Charlotte、Corgi、Husky、Pointer、Whippet。導覽只聯動同版型，側欄參照 Whippet、Husky，頂欄參照 Pointer。產品圖像、主色與業務操作由各產品維護。共用架構或視覺語言重大變更升主版，新增規範升次版，一致性修正升修訂版。同步實作、規格和回歸，逐一記錄驗收與保留差異的理由。

## 依畫面重建

### Airedale

- 主內容置中，最大寬度 1180px，左右各留 24px。≤800px 左右各 14px、上下 16px。表單白底單欄，最大寬度 690px。公開報案依序放專案 ID、標題、問題說明、附件、選填報案人與分類、送出。已登入改顯示專案名稱。受理頁用名稱與值逐列顯示，限單憑證允許換行。
- 我的案件依序放專案選擇與新增報案、清單／看板切換、重新整理及結果。切換鈕用 aria-pressed 宣告選中狀態。清單依序為案件、狀態、分類、建立時間，寬度 1fr、180px、16%、156px。≤960px 隱藏表頭、每列兩欄，≤620px 單欄。
- 看板依序為待處理（含重開）、處理中、等待回覆、已完成（已解決與已結案），每欄標數量。桌面四欄，≤960px 兩欄，≤620px 一欄。案件編號旁藍點附「未讀」名稱，人工接手和待回覆另列文字。
- 清單與看板只為有附件的案件預留 40px 縮圖列。距可視範圍上下 200px 內才查詢相簿，最多先顯示三張縮圖，其餘用數量按鈕開啟。捲回同一列不重查，開啟預覽仍重新驗權。不支援 IntersectionObserver 時直接載入。
- 詳情對話框寬 94%、最大 690px、高度上限 90dvh。單頁取代清單，右下方面板最大寬度取 430px 與 92vw 較小值。由上到下放返回與檢視切換、標題、狀態、欄位、動作、原文及對話。面板內相簿獨立切換，返回保留捲動位置。Esc 先關閉最上層，附件預覽可用左右鍵切換。

### Collie

- 頂列下方依序為設定缺項與 AI 狀態、操作回饋、佇列標題與檢視切換、來源健康、分類、篩選及結果。首次載入顯示列表。無權報案時不提示新增，唯讀空欄不提示移動。
- 分類為全部工單、待人工介入、AI 協作中、人工接手／暫停、已解決／結案。只有選中項進入 Tab 順序，左右鍵循環切換，Home、End 跳首尾。看板沿用伺服器篩選，隱藏分類。未設定 AI 時移除 AI 分類與欄位。
- 看板從左至右為新進／待分診、AI 協作／分析中、人工接手／暫停、已解決／已結案。人工模式首欄改為待處理／處理中。≤72rem 兩欄，≤960px 單欄。表格依容器寬度小於 680px 改堆疊卡片。詳情 ≤68rem 改為單欄。各狀態定義依[工作台功能](docs/requirements/collie-workbench-spec.md)。
- 以[合成瀏覽器場景](tests/e2e/ui-alignment.cjs)重建各尺寸的入口、登入、首頁及操作畫面。比對時使用相同資料、字體與視窗大小，另依[瀏覽器驗證步驟](tests/e2e/README.md)核對鍵盤、失權及衝突。共用設計版本維持 1.0.0，本節補記產品行為。

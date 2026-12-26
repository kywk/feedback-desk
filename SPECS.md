# Airedale 與 Collie 重建規格

本頁定義可觀察行為與重建順序。搭配 [DESIGN.md](DESIGN.md) 還原畫面。以[產品規格](docs/requirements/product.md)的 47 則使用者故事與[決策表](docs/requirements/workspace-refactor.md)核對範圍，欄位、列舉、路徑、錯誤及事件以[公開契約與範例](contracts/README.md)為準。實作和實站驗收進度另見[交接](docs/tracking/handoff/current.md)。

## 系統分工與安裝

1. 依[架構](docs/architecture/monorepo.md)建立兩個獨立網站、兩個 CLI、公開用戶端、Go 服務與隔離執行環境。Airedale 可獨立報案。Collie 可單獨使用內建來源。選配 Webhook Receiver 僅負責收件及轉送。
2. 依[三庫規格](docs/architecture/database.md)分離資料、角色和交易。每庫單一 Flyway V1。空庫初始化，同版復工先查歷史、指紋、結構及授權，任一不符保留現場。物件與資料庫依[復原程序](docs/deployment/recovery.md)一起驗證。
3. 先做[身分、組織、工作區與授權](docs/requirements/workspace.md)。以伺服器端驗權決定結果。切換工作區、登出或撤權後清除舊內容，晚到回應不得覆蓋新身分的畫面。網頁、CLI 與 [MCP](docs/integrations/mcp.md) 使用相同操作規則。

## Airedale 原單

| 入口 | 成功路徑 | 必須驗證的例外 |
| --- | --- | --- |
| 公開報案 | 專案 UUID、標題、問題說明必填，可附檔、報案人與分類。受理頁一次顯示專案 ID、案件 ID、編號、限單憑證及期限。可查看或繼續報案 | 重試同一份輸入沿用操作鍵與已完成上傳。下一單換鍵，憑證不可進入網址或日誌 |
| 限單查詢 | 用專案 ID、案件 ID、憑證讀取單案，補件及驗收 | 跨單、過期、收回的附件拒絕。不可見內部討論、草稿及交接紀錄 |
| 登入與專案 | 帳密登入後僅列有效專案。清單及看板共用案件、未讀與動作。開啟後完整載入對話才標讀，再讀回新版供寫入 | 離頁或載入失敗不標讀，標讀期間的新活動仍未讀。檔案逐次授權，草稿與附件一起捨棄或發布 |
| 處理與驗收 | 未完成案件由開發者或工作區管理員認領、指派、交接、接手或交回並請求驗收。本人或限單持有人可通過，等待回覆時亦可退回或請求協助 | 兼任角色仍須核對原報案人。只有專案管理員可確認刪單，失敗留在確認視窗 |

我的案件依伺服器排序，每次只查一頁（預設 50 筆）。清單與看板切換保留頁碼與資料，數量只計本頁。上一頁依游標重查，切換專案或重新整理回第一頁。暫時性翻頁失敗保留原頁供重試，撤權或登出清除案件與游標。以[分頁測試](apps/airedale-web/pagination.test.cjs)驗證。

以[網站契約測試](apps/airedale-web/contract.test.mjs)及[焦點測試](apps/airedale-web/focus.test.cjs)核對三種詳情檢視、附件及拒權結果。

## Collie 工作區

1. 載入工作區能力、可見來源、工單。內建報案要求角色允許且具 report 能力。外部單依[接單規格](docs/requirements/ticket-intake.md)核對綁定、來源身分及修訂，隱藏失權資料。通知、修訂與派工分別去重。
2. 來源、狀態、關鍵字由伺服器篩選。續頁保留條件及不透明游標，操作者、路徑或條件不符即拒絕。分類只計目前頁，可重疊。看板顯示本頁所有符合伺服器條件的工單，每張只進一欄。
3. 依[角色矩陣與移動契約](docs/requirements/collie-workbench-spec.md)實作詳情、人工操作、設定、監控及保存。外部原單由原系統結案。移動要確認、重讀、重驗來源與權限，依新結果更新畫面。收據表示受理，待對帳時保留原狀態。
4. 未設定 AI 時仍可人工處理。啟用後依[AI 契約](docs/requirements/ai-integration.md)及[派工流程](docs/workflows/agent-dispatch.md)分開管理角色、服務與實例。代管模型、外部 A2A、Corgi 使用各自入口。工具、程式庫及資料外送都要在授權範圍內。
5. 依[修復流程](docs/workflows/repair.md)從分析、方案審查、隔離修復、獨立審查到部署後驗證及原單驗收。接手、失權、結案或輸入過期立即封鎖舊寫入。停止待確認時不可重派。合併與部署由人員決定。

## 失敗與驗收

- 依操作契約帶強版本及冪等鍵。403 停止並重驗權限，404 不洩漏其他範圍資料，409 查核是否已受理，412 重新讀取，禁止自動覆寫。外部結果不明時先對帳，禁止換鍵重送。
- [驗收矩陣](docs/tracking/acceptance-matrix.md)與 [AI01～AI12](docs/tracking/acceptance-r13.md)逐項列證。用合成資料跑公開報案至驗收、純人工工作區、外部撤權及重送、AI 接手及取消、備份及復原。分開記錄替身、本機整合與受控實站。
- 開發指令見 [README](README.md)。發行依[交付邊界](docs/adr/0019-release-boundaries.md)與[發行清單](deploy/v1/layout.json)。[獨立報案站](deploy/standalone/README.md)另有離線預檢。保留未驗項目，禁止以預覽或單元測試替代發行簽核。

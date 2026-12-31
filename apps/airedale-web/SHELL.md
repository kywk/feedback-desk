# Airedale 正式 Web 入口

正式建置從 `index.html` 載入 `src/index.ts`，同源呼叫 `/api/v1`。合成入口見 [PREVIEW.md](PREVIEW.md)。兩者共用 DESIGN 2.5.0 的側欄、工作台元件、表單、品牌與樣式。共用元件 `dogstack.css` 由 DogStack 同步，隨工作區頁面載入，不進登入頁關鍵路徑。沿用 Whippet 1.0.0、Husky 1.0.1 的側欄斷點與鍵盤行為，功能分組依 Airedale Q22。

## 登入與切區

- `#/login` 支援本機帳密及提供者 ID。OIDC 導回正式頁，讀取 query 的 code、state 後立即移除，透過同源 Cookie 完成回呼。提供者與安全 Cookie 須由伺服器配置。
- `#/choose` 讓使用者選組織、工作區。先讀工作階段 ETag，切換後換發憑證，再核對登入者、組織、工作區與角色。平台管理、工作區管理、審查及報案分開授權。
- 工作階段、單案憑證、送件重試與案件內容只留在記憶體。重新載入須登入並選區。瀏覽器僅保存主題選擇、該分頁的側欄偏好及依使用者、工作區區分的預設頁，進入時重驗頁面權限。
- 直接開啟 `#/public/{workspaceId}/{productId}` 可指定工作區和產品，產品可省略。限單查詢用 `#/lookup/{workspaceId}`，另輸入案件 UUID 與限單憑證。公開頁無內部導覽。

## 載入與換頁

- `index.html` 在樣式前載入 `public/theme.js`，畫面出現前就套用主題。主題選擇存 localStorage，由 `window.dogstackTheme` 讀寫，產品不另存。
- 登入頁只載入 `index.ts`。[views.ts](src/unified/views.ts) 與各頁面在登入期間預先下載，公開入口另載 `intake.ts`。下載失敗會顯示重新整理按鈕。
- 頁面在建立或繪製時發生例外，外殼的 `Guard` 會移除該頁並顯示提示，導覽仍可使用。事件處理的錯誤不清頁，以免遺失輸入。
- 進入工作區、換頁及定期重驗都由 `verify()` 並行查詢工作階段、工作區與本人組織角色，全部通過才顯示內容。
- 同一工作區換頁時，`frame` 保留側欄與頂列，內容區立即清空並取消舊請求。切換組織或工作區、登出、失權時連同側欄一併移除。連續點選以最後一次為準。
- 帳密錯誤時保留帳號與原本要開啟的網址，密碼一律清除。
- 完整讀取清單使用 `readAll()`。游標重複或中途離開即拋錯，不交付部分資料。逐頁瀏覽使用 `useTicketPages()`。

## U3-03 報案與驗收

- 公開與登入報案只需標題及問題描述，可在表單貼圖、拖放、選檔及移除。公開先向 `/public/sessions` 取短效授權，附件完成後以同一授權送至 `/public/tickets`。登入使用目前工作區的 `/tickets`。同一表單原內容及原附件重試沿用金鑰。「再報一單」清空欄位及附件，即使內容相同也使用新金鑰，公開另取授權。
- 受理後顯示編號與案件 ID。公開限單憑證只在首次收據顯示，請在追蹤或離開前保存。原鍵重送只取回原收據。登入後「追蹤案件」前往「我的報案」單頁，公開追蹤與限單查詢共用原文、進度、時間軸、相簿與公開對話。結束查詢會中止請求並清掉限單資料。
- 依原單 `allowedActions` 顯示確認解決、尚未解決或需要協助。選擇後可加說明，再送出驗收。寫入 `/tickets/{ticketId}/acceptance` 帶原單 ETag，受理或版本衝突皆重讀。逾期結案與確認解決分開呈現，逾期異議依來源授權處理。
- 在本目錄執行 `node --test --test-name-pattern='E01|E04' shell.test.mjs` 驗證合成 HTTP 回應。

## 工作台接點

[views.ts](src/unified/views.ts) 的 `PageContent` 依 `ctx: AdminContext` 掛載正式頁面。AdminContext 延伸工作台的 PageContext，合成預覽沿用原有介面。正式版使用 `@airedale/airedale-client/unified` 型別。

- `#/{workspaceId}/{page}` 的頁名與角色映射見 [routes.ts](src/unified/routes.ts)。reports、todo、tickets、handoffs、reviews 可再接 `/{ticketId}`。首頁捷徑以 `?filter=` 傳入 waiting_input、waiting_confirmation、urgent、attention、usage。這些是畫面篩選意圖，須依操作契約轉成查詢。
- 用 `ctx.go(page, filter?, ticketId?)` 導覽。新頁由外殼提供標題與焦點。清單若要在返回時恢復位置，可把捲動位置與非敏感的畫面選項保留在同一筆 history state。避免保存案件或草稿。
- `ctx.request<T>('/tickets', options)` 自動限定目前工作區與 Bearer，回傳 data、etag。寫入依操作傳 method、body、expected、key、match。仍須由來源與服務端逐單驗權。401 清除工作階段。403、404 由子頁清除受影響內容或呈現合法空狀態，外殼重驗身分與權限，不重送原操作。角色變更或工作區已無權進入時返回選區。412 由功能頁封鎖舊寫入並要求重讀。
- 換頁、切區、登出及失權會中止 `ctx.signal`，丟棄晚到結果。功能頁須一起取消自訂計時器與訂閱。視窗回焦、分頁恢復與前景每 60 秒重驗角色。

### 工作台驗收

清單每次讀 50 筆，只保留本頁資料與前頁游標。我的報案使用 `reportedByMe`，我的待辦與待人工介入可從決策佇列切到工單篩選，分別查本人受派及 `awaitingHuman`。重大及逾期入口使用 `criticalOrOverdue=true`，包含嚴重度 S1 或有效逾期案件。另可單獨查逾期或優先度 P0、P1。

- 開啟詳情先讀原單，再讀全部可見對話，順序不可對調，否則會把未顯示的留言標為已讀。內建單的工作區能力與對話同時讀取。接著用原單 ETag 和 updatedAt 推進已讀。412 須重新讀取。報案檢視排除內部對話及內部附件，所有檢視排除草稿附件。回覆與補件依原單授權顯示。
- 清單與看板共用搜尋、來源、進度和未讀篩選。單頁返回重查原頁，歷史紀錄只存隨機識別，位置和查詢留在工作階段記憶體。附件可用左右鍵切換，Esc 先關預覽再關詳情或面板。
- 在隔離副本建置後，從此目錄執行 `pnpm test`，自動執行本目錄所有 `*.test.mjs`。
- 清單整列可點，鍵盤與輔助技術使用列內按鈕。撤權時清空清單、關閉詳情並聚焦說明。
- 瀏覽器測試見[瀏覽器回歸](../../tests/e2e/README.md)。

### U5-02 人工決策

「我的待辦」「待人工介入」「待審查」分別查詢 `/decisions?kind=todo|handover|review`。本人追蹤的案件保留原決策類型。開啟詳情後依角色、`/workbench` 能力和原單允許動作顯示操作。

- 工程師可指導 AI 無法判定的案件。報案人要求真人時，指派只改負責人。接手後可用本機規則草擬回覆，編修後存為團隊草稿。交回 AI 前須確認停止、釋放與對帳結果。
- 審查人員須展開證據和決策影響、填寫理由。送出前重讀方案並核對輸入、政策和儲存庫基準。核准只記錄決策，不啟動修復。
- 在隔離副本的 Web 目錄執行 `pnpm build:preview`，再執行 `node --test decisions.test.cjs`。沿用 `desk-browser.cjs` 的雙引擎、三種寬度和離線環境，僅提供預覽靜態檔。情境 11 使用記憶體合成資料，切換角色會清除草稿與指導內容。切到單頁可模擬收到停止與釋放收據，或在審查期間模擬方案改版。重整即重建情境。


## U8-02 管理與營運

- 選區時可依身分建立組織與首個工作區。組織管理權以目前組織的 `/members/{userId}` 查詢本人，須為啟用中的人員且具有 organization_admin。平台管理員可管理組織與主金鑰，無法由平台或工作區角色推定組織管理權。
- `metrics` 限 developer、reviewer、viewer。AI 任務 `tasks` 限 developer。執行紀錄 `runs` 的來源健康、稽核與用量限 workspace_admin。個人設定保留來源帳號、個人權杖和預設首頁。首頁捷徑、側欄、網址與登入後的預設頁依同一組權限篩選，偏好失效時回首頁。
- 工作區管理員可進入 `settings?filter=agents|workspace|members|integration|providers|policy|identity|retention`。原有來源管理保留在 `sources`。組織管理員可進入 `system?filter=workspace|members|integration|vault|retention`。只有平台管理權時系統管理僅開放 workspace 與 vault 分區，分區內依實際身分限制操作。未指定分區時，工作區設定顯示資源總覽，系統管理顯示概況與範本。
- `ctx.orgRequest` 固定目前組織，`ctx.request` 固定目前工作區，空字串指向該資源本身。`ctx.platformRequest` 限組織集合與主金鑰操作。權限或目錄異動可用 `ctx.refreshDirectory()` 返回選區重讀，`ctx.reload()` 重驗本頁，`ctx.invalidate()` 清除登入狀態。
- 在 Web 目錄以 Node 26 執行 `node --test shell.test.mjs`，涵蓋 31 種非空工作區角色組合、分區直連、組管辨識、失權通知與路徑限制。

## S3-03 工作流程

- 工作區管理員由 `#/{workspaceId}/workflow` 進入。列表、流程圖、看板預覽及六個屬性分頁共用草稿。節點 ID 影響跨版對應，改名只需修改階段名稱。全螢幕按 Esc 返回。
- 八種範本及歷史版本只複製定義。可在 YAML 檢視匯入、貼上或匯出單一文件。匯入只驗結構與版本 ID 格式，儲存後須由伺服器驗證流程、技能與規範資格。診斷可定位 YAML。版本比較由基準指向草稿或另一發布版，修改後要重新儲存與驗證。
- 新單用生效版，舊欄依看板回應保留。兼具工程師權限的管理員可由原單「工作項目與整單交付」預覽移轉，伺服器另驗原單操作權。改對應或預覽逾期須重新預覽。停止待查時先對帳。
- 單元測試執行 `node --test workflow.test.mjs`。建置後的合成瀏覽器回歸執行 `node --test workflow.test.cjs shell.test.cjs`，沿用 desk-browser.cjs 的隔離環境。

## S4-03 人工決策中心

在我的待辦、待人工介入、待審查切換並排或清單，可篩選決策類別及本區全部授權決策，依工作區、急迫度、等待時間或受阻項目數排序。沿用單一工作區工作階段。切區重驗並清空內容、游標與草稿。未附 decision 的摘要仍開啟原單。

- 展開單筆後核對問題、影響、阻擋範圍及證據。草稿只留在本頁記憶體。從執行視窗返回時重讀決策與單卡，版本相同才還原草稿。執行證據取自單卡的 runs 與停止收據。
- 送出前重讀並比對決策與單卡。投票攜帶完整 binding，回答、指派、接手與交回使用單卡版本及決策參照。指定整單接手須在原單確認。停止不明只能查核，查核不重派。
- 看板可依單卡授權求助。人工節點的「Agent 與 Skills」分頁與 YAML 共用 decisionPolicy。工作分鐘、票數及通知以伺服器為準。

## S5-03 代理、技能與合成領件

- 工作區管理員從資源總覽的缺口、工作流程的 AI 節點或診斷進入單一階段。直連格式為 `settings?filter=agents:work`，其中 work 是節點代號。階段配置以目前儲存的草稿修訂為準，套用後須回工作流程重新驗證與發布。試跑只檢查已儲存的綁定。
- 資源管理可切換代理目錄、角色與綁定、技能目錄及派工政策。組織額度唯讀。編輯技能會建立待審新版。技能審查、啟用與撤銷分次預覽。SKILL.md 以安全文字預覽，參考文件與腳本只顯示受控參照。工程師從個人設定登記本人代理，待工作區核准。
- 工程師在 AI 單卡查核合成領件。人工指定只送 manual，須有可見綁定及合格候選。領件後重讀，預留、受理不明、已受理分開顯示。受理確認限受信轉接器。結果不明先查核，沒有自動重送。
- 單元測試執行 `node --test agents.test.mjs`。建置後的合成回歸執行 `node --test agents.test.cjs`，沿用 desk-browser.cjs 的離線雙引擎與三種寬度。

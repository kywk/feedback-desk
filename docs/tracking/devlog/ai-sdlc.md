# AI SDLC 設計交接

2026-12-31，分支 `feature/ai-sdlc`，基準 `5c21903389ab2ff617ee398ca4af7821ca1a2f18`。工作樹位於 ~/workspace/worktrees/airedale/ai-sdlc。S0 授權提交文件與文件檢查。未推送、外送、發布或操作資料庫。

- 已確認[需求](../../requirements/ai-sdlc.md)與[視覺方案](../../requirements/ai-sdlc-visual.md)。新決策見 [0024](../../adr/0024-workflow-work-items.md)、[0025](../../adr/0025-workflow-versions.md)、[0026](../../adr/0026-agent-dispatch.md)、[0027](../../adr/0027-project-memory.md)、[0028](../../adr/0028-programmatic-control.md)。
- [技術設計](../../architecture/ai-sdlc.md)與[開發順序](../tasks/ai-sdlc.md)已確認，允許不相容變更。見[流程與競態](../../workflows/ai-sdlc.md)。下一步 S1-01，先盤點既有 170 操作，再改唯一 OpenAPI。不得手改產生碼或改寫既有資料庫。
- 模擬：六輪互動樣稿以合成資料演示，瀏覽器操作不會建立 Git、代理或部署任務。預覽使用當地 DogStack 資源，未改共用元件。
- 本機：分輪以 Chromium 進行不同寬度、語系、主題與樣稿操作檢查。既有 U0 文件檢查只涵蓋整併版，S0 以 `python3 -B scripts/verify-s0.py` 核對決策、波次、任務依賴及文件連結。樣稿保留於 ~/workspace/tests/airedale/ 的 sdlc-visual-01 至 06，各有 KEEP.md。
- 待驗：新 API、資料庫、Worker、正式 Web、跨產品回歸與外部服務均待驗。既有 U 系列交付限制仍依[目前交接](../handoff/current.md)。

## S1 契約與隔離

2026-12-31，S1-01 依賴 S0，起點 `d7feba96fd2d3f4650ca362ec9cc5404a14ffd41`。工作樹均在 ~/workspace/worktrees/airedale/。主代理在 ai-sdlc 的 `wave/s1` 維護交接、契約說明與整合，通過後快轉 `feature/sdlc-waves`。

| Herdr 任務 | 分支 | 責任 |
| --- | --- | --- |
| s1-01-map | sdlc/s1-map | 既有與新增操作對照、對照檢查器 |
| s1-01-api | sdlc/s1-contract | OpenAPI、正反例、契約驗證與產生碼 |
| s1-preflight | wave/s1 | 隔離工具鏈準備，無版控寫入 |

模擬、本機契約與實站驗收均待驗。未發布 Issue。

### S1-01 完成，S1-02、S1-04 並行

- 契約整合 `de468b0539f39f9a7604ad73e7ea432bdcaae8ca`，含對照 `ceda657` 與 API `3e39f47`。既有 operationId 無移除或取代。新增流程、移轉、造訪、工作項目、看板與事件型別。內部 TicketDetail 可帶 workflowVersionId。Web、API 使用產生碼，未開放新路由。
- 模擬以合成資料驗證正反例、版本、收據和錯誤格式。共用錯誤格式各保留一例，由逐路由參照檢查覆蓋其餘重複案例。強 ETag 共用既有檢查並補無引號案例。跨請求重播與撤權仍待實庫。
- 本機 `make bootstrap OFFLINE=1`、`make generate`、`make test-contracts check-generated` 通過。180 項 HTTP 中 170 項已掛載，10 項 planned。外送 1 項另計。U0、S0 文件檢查通過。實站未執行。
- 盤點與契約兩個子終端、工作樹和分支已回收。以本次整合 SHA 分派 s1-02-db（`sdlc/s1-db`，主庫 V1、manifest、dbcheck）與 s1-04-web（`sdlc/s1-web`，Web 與測試）。兩者只依賴 S1-01。`main`、`ui/bilingual` 開工時均為 `5c21903`。

### S1-02 與 S1-04 完成

- 整合 `587b046ab043a8d56573472c293a49ba2aca37e3`，主庫 `f60bb17`、Web `af54422`。分支、工作樹、子終端均已回收。主庫仍為單一 V1，新增流程、版本、卡片、相依、造訪及逐卡程式庫，更新派工唯一鍵、RLS、指紋與驗庫防護。預檢與 corepg 版本檢查由 16.11 同步至鎖定的 16.16。
- 本機 `make test-dbcheck`、PostgreSQL 16.16 及 Flyway 13.15.0 空庫新裝、同版重跑、重啟復工、`services/dbcheck/testdata/airedale.sql`、跨庫與權限漂移拒絕均通過。另一空庫載入前版後遭拒，前後 pg_dump 相同。5 座專用容器已移除。
- Web 型別、建置、10 項必要測試通過。模擬回應的 Chromium 與 WebKit 三寬度回歸通過，涵蓋角色導覽、切區及過期拒收。未掛載的看板與流程只顯示未開放。保留專案 DogStack 1.6，共用 CSS 未改。正式 API 及實站待驗。
- S1-03 依賴 S1-02，自整合 SHA 分派 `sdlc/s1-core`（API 新路由與交易、實庫案例）、`sdlc/s1-intake`（既有工作區、工單、任務寫入）、`sdlc/s1-fixtures`（既有測資）。主代理負責契約掛載對照。

### S1-03、S1-QA 本機通過

- `02b06ad` 整合 API、受理、Worker 和實庫測資。工作區預設發布人工流程。新單固定流程版及首卡造訪，派工和回寫重驗兩層控制版本。新增 readWorkItem、createWorkItem、transitionWorkItem 掛載。更新契約指紋至 `7c12f65`。`make generate`、`make test-contracts check-generated check-boundaries test-airedale` 通過。173 local、7 planned，外送另計。
- 初驗 D01 的第二工作區以 SQL 建立，缺流程，建單回 404。改走正式建立 API。另修工作項目 readOperation 對帳，逐次驗權後只回收據。獨立 QA 固定 `71154cb1c8afc7db0af0fbdfd01be5fd17eb7c44`，在 services/airedale 跑 `sh internal/api/test.sh TestSDLCD01Postgres TestSDLCD02Postgres TestUnifiedPostgres TestConversationPostgres` 全通過。含跨區、撤權、受派人、冪等與 ETag、兩卡獨立移轉及建立與移轉中斷回滾。共用 CSS 與 S0 一致。
- TestPM、TestRecovery、TestApply 通過。外部重播原測資人工入口無法派 PM，`9a86214` 共用合成 PM 發布測資，TestSourceSyncStorage、TestPairingPostgres、TestRoutingPostgres 通過。`dfd6a3c` 在 TestConversationPostgres 補驗同鍵建單只留一單一任務，通過。兩次補測只改測試及其 helper。
- 模擬瀏覽器 `9a86214` 的 focus.test.cjs 與 E01 另驗提單編號、重讀排隊和執行、原文及摘要，Chromium、WebKit 三寬度通過。真實 Worker、外部來源及實站待驗。D02 完整人工流程交 S2。
- PostgreSQL 每組用不同空庫，測試容器與失敗副本已回收。s1-preflight 的共用離線工具繼續供後續工作樹使用。

## S2 人工看板

- S2-01 自 `7bf0d49` 接續，`80daabee951fdf4f2d0742a1b5446fed73a81559` 完成 [人工看板契約](../../../contracts/unified/README.md)。新增 actOnWorkItem，公開和內部投影分開，Web 及 API 依產生碼更新。合成正反例與本機 `make generate test-contracts check-generated` 通過。181 項 HTTP 中 173 項 local、8 項 planned。
- 同一契約分派 S2-02 的 `sdlc/s2-items`（主庫、工作項目和看板）、`sdlc/s2-ticket`（原單、交付及來源驗收）與 S2-03 `sdlc/s2-web`（Web）。主代理整合路由清單及產生碼。實庫與瀏覽器待驗，實站未執行。

### S2-02、S2-03 與 S2-QA 本機通過

- `f323607` 主庫新增人工成果、交付快照及指紋。只接受空庫新裝或同版復工。readBoard、actOnWorkItem 及產生碼同步於 `4baa718`。`3ea9093` 串接原單、人工成果及公開驗收，歷史資料不自動開卡。`d2bbcea` 串接 Web，公開投影不可帶內部卡片。共用渲染測試工具，沿用既有權限回歸。
- 獨立驗收 `950742c8e5d6992bf923c9dad3af60eaf9ce729a`。本機 `make test-contracts check-generated check-boundaries test-airedale build-airedale-cli` 與 CLI 5 項通過。Web 型別、建置與 213 項單元通過。共用 CSS 未改。隔離主庫以 `sh internal/api/test.sh` 驗 TestSDLCManualPostgres、TestSDLCHelpPostgres、TestSourceSyncStorage。無 AI 同單多卡人工交付、局部退回、來源驗收、求助封鎖與外部重送通過。
- TestConversationPostgres 歷程筆數不足，補重開後補件使舊結案失效及歷程順序斷言。`969fdac` 重驗該案、TestSDLCD01Postgres、TestSDLCD02Postgres、TestUnifiedPostgres 均通過。模擬瀏覽器 shell.test.cjs 18 組通過。work-board.test.cjs 原單測資缺 deliveries 與 checks，`d8f3afd` 補全後 Chromium、WebKit 三寬度 6 組通過。整合 `40ed2f8`，兩次退修只改測試。
- 本次容器、工作樹、臨時分支與子終端均已回收。未驗實站或外送。

## S3 流程引擎與編輯器

- S3-01 從 `248c515` 開始。`5fea6cd` 更新六項流程契約、圖形、驗證診斷、比較與移轉。合成範例及本機 `make generate test-contracts check-generated` 通過，六項仍待掛載。
- S3-02 同基準分派 `sdlc/s3-versions`（編輯、發布及移轉）、`sdlc/s3-engine`（分合及成果失效）、`sdlc/s3-db`（V1 與規範及技能版本資格），S3-03 由 `sdlc/s3-web` 負責編輯器。主代理同步掛載及產生碼。D03、D04 分合待驗，正式自主執行關閉。

### S3-02、S3-03 與 S3-QA 本機通過

- `9493848` 主庫 V1 與守衛只允許同區鎖讀資格，須空庫安裝或同版復工。S5、S7 待接版本寫入。`2487108` 六路由與八範本，移轉預覽採 15 分鐘。`bb7a4d2` 分合引擎與成果依賴，替換舊線性案例。`3699b4d` 六分頁與圖形及 YAML 往返。合併 `5598538`。
- `1c4a379` 本機 make generate test-contracts check-generated 通過，181 項 HTTP 均已掛載。Web 正式建置與 workflow.test.mjs 9 項通過。合成 API 搭配 Chromium、WebKit 三寬度，workflow.test.cjs、shell.test.cjs 各 18 組通過。
- 整合編譯發現移轉呼叫已移除的失效函式。`980019b042bf07185e2e6bca2fd06739e68453f7` 改用共用邏輯。make test-airedale、test-dbcheck、check-boundaries 通過。獨立 QA 以 sh internal/api/test.sh 在隔離 PostgreSQL 驗 TestSDLCWorkflowPostgres、TestSDLCJoinPostgres、TestSDLCManualPostgres。撤銷技能後發布 409、舊寫入 412。三卡並行同輪只匯合一次，模擬 DBA 阻擋及局部失效通過。
- 工作樹、子終端及測試容器已回收。S4 接續實作求助與票決。未外送、未驗實站。

## S4 人工決策

- S4-01 自 `1c4029e` 接續，`c33f2fe` 定義決策明細、票決、接手及停止查核。合成範例、make generate test-contracts check-generated 與型別檢查通過。新增兩項尚未掛載。S4-02 分工為 API 與主庫、發布時政策檢驗。S4-03 負責 Web。
- 同一基準分派 `sdlc/s4-api`、`sdlc/s4-policy`、`sdlc/s4-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S4-02、S4-03 與 S4-QA 本機通過

- `26c7be6` 檢驗發布政策及固定指派，`084b814` 重驗票決、成員版本及停止證據。主庫 V1 指紋更新，限新空庫或同版復工。未配置工作日曆時採台北週一至週五 09:00–18:00。提醒及升級為站內投影。`9f7dd23` 並排與清單、查核及政策編輯。沿用工作階段逐區切換，不同區決策不在同一畫面混列。合併 `16a2261`。
- 本機驗收 `fb1234a24dcb3bbca38dc0ebe323cad286725269`。make generate test-contracts check-generated、test-airedale test-dbcheck check-boundaries 及 Web 建置通過。隔離 PostgreSQL 以 sh internal/api/test.sh 驗 TestSDLCD04Postgres、TestSDLCD05Postgres、TestSDLCStopPostgres、TestSDLCWorkflowPostgres、TestSDLCJoinPostgres。合成發布快照涵蓋部分阻擋、重票、自批、逾時、失權及缺停止收據。Web 分樹 229 項單元通過，整合合成 API 在 Chromium、WebKit 三寬度跑 decision-center.test.cjs 與 workflow.test.cjs 各 18 組通過。
- 首次 QA 因日誌遮蔽規則中斷，校正後通過。Web QA 已清除暫時 dist 連結，工作樹乾淨。容器與子終端已回收。外送與實站未驗。

## S5 代理及技能

- S5-01 自 `5a25422` 接續，`fa8bd71` 定義目錄、技能、試跑、領件及受理。九項新增路由待掛載。合成正反例、make generate test-contracts check-generated 及用戶端型別通過。S5-02 分工為 API 與主庫、背景探索及量測。S5-03 負責 Web。
- 同一基準分派 `sdlc/s5-api`、`sdlc/s5-discovery`、`sdlc/s5-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S5-02、S5-03 與 S5-QA 本機通過

- `645d574` 按綁定範圍合併刷新，預設效期 60 秒、逾時 2 秒。`8869320` 代理目錄、技能審查、預留及受理。限新主庫 V1 或同版復工。`5cebd0d` Web 資源總覽、個人代理與領件查核。合併 `ec2d762`。
- 獨立驗收 `f0a7b1ba166a727b574f7c56e4a2bdf7fafc216d`。make generate test-contracts check-generated、test-airedale test-dbcheck check-boundaries 及 Web 建置通過。隔離 PostgreSQL 以 sh internal/api/test.sh 驗 TestSDLCD06Postgres、TestSDLCWorkflowPostgres、TestSDLCStopPostgres。缺指定技能不得領件，三方競爭只預留一次，超深度轉人工，受理不明禁止重派。合成瀏覽器 agents.test.cjs、workflow.test.cjs 各 18 組通過。
- 本機 go test -count=1 -v -run TestD07 ./internal/discovery 單次合成量測，查詢為 Resolve 呼叫，不含 SQL。冷、熱、單端逾時各 256 次，探測 1、0、2 次，吞吐量每秒 207757、527925、9424 筆。總延遲 p95／p99 分別 1.176／1.220、0.335／0.422、27.106／27.131 ms。拒絕 0、0、64 次，模型呼叫均為零。逾時場景健康端 192 筆全數受理。
- 子終端、工作樹與容器已回收。首次驗庫漏設權限遭拒，另建空庫通過。審查證據、執行端、授權來源使用合成資料。未驗正式執行與實站。

## S6 執行監控

- S6-01 `d1caff8` 完成契約、合成正反例與產生碼。make generate test-contracts check-generated 通過。02 負責 API、主庫及執行邏輯，03 負責 Web。
- 同一基準分派 `sdlc/s6-api`、`sdlc/s6-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S6-02、S6-03 與 S6-QA 本機通過

- `9c7b275` API、Worker、Bridge 與主庫 V1，限新空庫或同版復工。預設租期 120 秒，90 秒失聯查證。修正重啟解除封鎖的控制版本，PM 不可用同一識別代替三份收據。背景掃描限設定工作區。分樹合成實庫 33 組通過。`a462686` Web 監控與決策往返，248 項單元通過。合併 `160fbea`。
- `b4bd57b49aabff21364248c225b76870cc573881` 路由驗證器沿正式入口追到新增時鐘注入層。make generate test-contracts check-generated、test-airedale test-dbcheck check-boundaries、Web 建置通過。獨立 QA 以 sh internal/api/test.sh 驗 TestSDLCD08Postgres、TestSDLCD09Postgres、TestRunPolicyPostgres、TestRunTakeoverPostgres，含合成時鐘、重啟、逾期與證據核銷。TestD07 六情境通過，控制模型呼叫零次。
- 合成 API 搭配 Chromium、WebKit 三寬度，run.test.cjs 12 組與 decision-center.test.cjs 18 組通過。建置更新工作樹內 apps/airedale-web/node_modules/.vite/lock 時間，檢查時為空。專屬容器與子終端已回收。未驗正式執行端或實站。

## S7 記憶與交接

- S7-01 `b5f6694` 完成契約、合成正反例與產生碼。make generate test-contracts check-generated 通過。02 負責 API、主庫及執行邏輯，03 負責 Web。
- 同一基準分派 `sdlc/s7-api`、`sdlc/s7-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S7-02、S7-03 與 S7-QA 本機通過

- `113edbf` 主庫 V1 更新，限空庫或同版復工。依來源重驗五層規範、提案、歷史輸入與交接匯出。Token 採合成估算，衝突依明確指令比對。首次測資漏升原單修訂遭拒，修正測資後通過。`b2053ba` 編輯、比較、提案與預算介面，260 項單元通過。合併 `220b427`。
- `3eb0d8f9e7c7b5134e22f5da595b474f0c623496` make generate test-contracts check-generated、test-airedale test-dbcheck check-boundaries、Web 建置通過。獨立 QA 以 sh internal/api/test.sh 驗 TestSDLCD10Postgres、TestSDLCD09Postgres、TestSDLCD08Postgres、TestSDLCD06Postgres，涵蓋跨區撤權、必要內容超量、衝突及重建。TestD07 六情境通過。合成 API 在 Chromium、WebKit 三寬度跑 context.test.cjs 6 組與 run.test.cjs 12 組通過。
- 容器、子終端與分樹已回收。未驗實站。另查 main 與 ui/bilingual 均已前進到 `bceefe2`，依架構提前分派 S9 語系整合，未改來源分支。

## S8 工程交付及 S9 雙語整合

- S8-01 `9715a9d` 新增五項逐庫操作，合成契約與 make generate test-contracts check-generated 通過。S8-02 負責 API、主庫及合成轉接器，S8-03 負責 Web，接續 `3fb8bd5`。
- S9 先行整合。`sdlc/s9-locale` 由 `b2053ba` 合入雙語 `bceefe2`，`2be0bb8` 解決十處衝突，沿用 DogStack 1.7.0 同步檔。原檢查指出 27 個新檔待譯。`sdlc/s9-en-{work,ctx,ops}` 三分樹 `95e12b4`、`08e61fb`、`f097c44` 完成，未放寬語系掃描。獨立 QA `0a5435d` 通過 Web 270 項、型別、正式與預覽建置、雙引擎三寬度合成 language.test.cjs 24 組及 shell.test.cjs 18 組。預覽有共用 CSS 靜態與動態匯入提示。D13 角色、觸控及多庫待驗。
- 同一基準分派 `sdlc/s8-api`、`sdlc/s8-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S8-02、S8-03 與 S8-QA 本機通過

- `1957e05` 加入逐庫政策、證據與人工驗收。主庫 V1 新裝、同版復工與權限漂移拒絕通過，補齊舊測資的獨立停止收據。`1bd5651` Web 逐庫設定與交付修訂。合併 `6ada006`。
- `3492c26` make generate test-contracts check-generated、test-airedale test-dbcheck check-boundaries 及 Web 建置通過。獨立 QA 以 sh internal/api/test.sh 驗 TestSDLCD11Postgres、TestSDLCD11RunPostgres、TestSDLCManualPostgres，各用獨立空庫。三庫缺 SIT 結構指紋拒絕邀驗，補證後驗 UAT 與來源驗收。Git 結果不明只准查核，未提交副本保留。隔離目錄執行修改，Git、CI/CD、部署採合成，實站未驗。合成雙引擎三寬度 delivery.test.cjs 與 work-board.test.cjs 共 12 組通過。Vite 提示 views 分塊 530.56 kB。
- 子終端、專屬容器與 S8 分樹已回收。S9 初次預檢時，131 個本機封存未見鎖定 MinIO，quay.io 401，後續改採社群維護版。

## S9 營運與放行

- S9-01 `a22d3d2` 新增三項操作及報表擴充，合成契約與 make generate test-contracts check-generated 通過。`db96065` 整合 `4cd2d6d` D13 及 `998fb4b` 測試整理。用代理設定的實際輸入元件驗證切語不重建，移除重造元件的重複測試。用連續兩次失敗的停損檢查取代手動植入次數。語系檢查門檻保留。
- D13 分樹以 `1bd5651` Web 跑角色、明暗、繁中英文、鍵盤觸控，雙引擎各 96 組合成案例通過。比對 Husky、DogStack、Airedale 的共用 CSS 及 theme.js 一致，無需共用擴充。未驗 Husky 瀏覽器。S9-02 負責後端與主庫，S9-03 負責雙語 Web。
- 同一基準分派 `sdlc/s9-api`、`sdlc/s9-web`。主代理同步掛載及產生碼。整合與實站待驗。

### S9-02、S9-03 與 S9-QA

2026-12-31（台北），Herdr 下由 GPT-6.3 Astra 實作與修正，GPT-6.2 Sol 獨立驗收。以下只用合成資料，按版本與環境分列。

- `cc97495` 通知偏好、事件去重、升級與報表。升級在授權讀取收件匣時評估。正式自主執行與外送維持關閉。`a433ca8` 雙語通知與營運頁，`d2666f3` 合併，`cc8045e` 同步產生碼。216 項 HTTP 本機掛載（API 204、中繼 7、維運 5），另計 1 項外送 Webhook。
- `cdca66a` 更新[測試環境清理](../../../.agent-rules/verification.md)。`8932f7e` 改用 [Silo 社群版](https://github.com/pgsty/silo/releases/tag/RELEASE.2026-12-26T00-00-00Z)，發行和日常驗收共用 layout。30 項自動化、TLS 啟停、私桶、匿名 403、應用讀寫與復原中繼資料通過。
- `94d948b237ef9cef354d322368db0fc0304832fd` 離線快照依序 make bootstrap、build、verify（OFFLINE=1）通過。11 項產物，Go 38 套件、206 頂層與 220 子測試通過，47 頂層跳過。Node 293 項（Web 285、CLI 5、建置 3）。復原 14 項、部署 13 項合成測試通過。
- 本機 PostgreSQL 16.16、Flyway 13.15.0。因驗叢集角色、撤銷其他庫公開連線與跨庫隔離，不動既有共用實例。services/airedale 下 sh internal/api/test.sh 分段通過 37 組。TestSDLCJoinPostgres 舊斷言直接索引已隱藏的失效成果，`805fad0` 單獨重驗通過，合計 38 組。驗 API 隱藏、歷史失效、舊核准不能沿用與無關 ETag 不變。Receiver 的 test-relay.sh 副本改用任務專屬 bind，6 項含 TestFreshRelay 通過。
- D01～D06 覆蓋區隔、人工看板、版本、匯合、投票及領件。D07 的 go test -count=1 -v -run TestD07 ./internal/discovery 六情境通過，控制模型呼叫均為零，單端逾時仍受理其餘 192 筆。D08～D12 覆蓋租約、停領對帳、交接撤權、三庫證據、通知與費用缺值。時鐘、供應端與交付副作用採合成，實際服務待驗。
- 首次完整出包因 theme.js 缺白名單而停。`1c0350f` 納入必要來源、核對摘要，拒額外腳本，7 項通過。`937bfd168de6b53e7b9806080ce4aca46c6fab3e` 執行 scripts/release/build.sh 加完整 SHA，Linux arm64 離線包通過，manifest.json SHA-256 為 `b9b59e5ca8a83607ebeccbd8159171abc85fd4b715dc14e70a442b040539ef17`。
- 94d948b Web 正式與預覽建置通過。依 tests/e2e/README.md 執行 19 個 *.test.cjs，初跑 499 節點中 495 通過，兩個失敗案例另連帶兩個父節點。D13 Chromium 與 WebKit 各 96 組通過，含 375、768、1280px，繁中與英文、淺深色、鍵盤與觸控。layout.test.cjs 在 375px 以報案人讀內部工單測資遭拒。`339412b` 改用 PublicTicket，受影響高風險提示、公開摘要及權限隔離兩引擎三寬度 6 組通過。未放寬權限。`307edd9` 僅整合測資與 `db50bf5` 復原手冊，無發行內容異動。
- 同一份 937bfd1 離線包的獨立副本。scripts/release/scoped.py 直連 13 項、dmz.py 雙庫 29 項通過。新裝、同版復工、Worker 工作區、重送回原收據、異內容 409、通知去重、租約與跨重啟保存。三個 PostgreSQL system ID 不同，各自復工識別不變。7 次 V1、結構與權限檢查通過。
- 直連 scripts/ops/v1.sh backup 與 restore 至全新 run 通過。104 張 public 表筆數、合成列及未結收據一致，兩個私桶物件（含一筆庫內引用）均以桶帳號讀回，比對位元組、SHA-256、大小與 Content-Type。兩側 system ID 不同，停領期間 local up 均被拒絕。
- DMZ 首次複製因執行權限從 0755 改成 0700 而在 dbcheck 停止。保留原權限後以新 run 實測雙庫 backup、restore 及 --review 通過。兩庫 system ID 分別換新，收據、表筆數、私桶內容相符，兩側停領拒絕啟動。未執行 --resume。

### 既有流程與放行界線

| 案例 | 本機及合成證據 | 仍待驗 |
| --- | --- | --- |
| E01～E03 | S1 報案與重讀、API 補件、人工流程、報表與確認情境 | 實站 Worker 進度、原單端完整追蹤及提醒時序 |
| E04～E06 | 上傳、Receiver 去重、接手及停止收據、晚到拒寫 | 受控外送、實際取消與回收 |
| E07～E08 | 合成三庫交付、人工核准與高風險隔離 | 真實 Git、獨立審查、CI/CD 與部署證據 |
| E09～E10 | 撤權隔離、合成 Jira 重送、DMZ 收據與租約 | 雙來源各自驗收、Jira 與 GitLab 原生讀寫、重讀及 ACK |
| E11～E12 | 無 AI 人工流程、Worker 對帳、同版復工、備份與隔離還原 | 外部停服與缺工具故障演練、在途副作用逐筆對帳及還原後解鎖 |

外部 OIDC、Vault、代理供應端、外送、Husky 實站及受控端到端均未驗。不提供正式放行證明。發行前須以實際候選重新凍結並補齊適用證據。測試環境、一般日誌與本機包驗後回收，重現請依[驗證規則](../../../.agent-rules/verification.md)與[離線包建置](../../../scripts/release/BUILD.md)重新準備。

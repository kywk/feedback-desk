# R7 接線與 V14 邊界

R6 T16 以 `101f03dc94900cd5bb9d92fa1144e1caeaa71a01`、[調度契約 1.0](../../../../../contracts/agents/README.md) 和 [Corgi 消費端](../../../../../docs/integrations/corgi.md) 為準。這個套件尚未接到正式服務。預設保持 Corgi 停用。

## 工作程序

1. 先驗管理權、組織、工作區與來源。從後端設定組出 Config，Origin 限核准的 HTTPS 來源，HTTP 僅供 IPv4 回環測試。Key 每次依固定 Provider、Version 解參照，PublicKey 取可信 Gateway 公鑰。Dir 使用受信工作程序專用的持久目錄，權限 0700，支援跨程序硬連結與目錄同步。原件含業務內容，使用加密儲存，依組織政策隔離與保留，禁止回傳或寫日誌。
2. 在交易外呼叫 Open，先存建案鍵，再依組織與工作區穩定外部 ID 建立或取回子案。比對母案、權限及已存子案 ID。用 Discover(ctx, alias, role, required) 篩選目標。換金鑰須提升版本並重新 Open、探索及授權。
3. R7 先持有工作租約。Store.Dispatch 選 corgi、a2a_1.0，Route.Target 為 alias。成功提交後用 Gateway.Bind(task, check)，只交付一次 Send(ctx, task.Assignment())。Check 須核對執行身分、工作區與來源、授權摘要、目標、版本、租約、操作與外送。只讓恢復身分依原授權範圍查回或停止，失權後禁止再送件。送件前會重做探索。
4. 將事件交 Store.Apply。authority.New 的 Authenticate 按租戶與固定提供者版本轉給 Gateway.Authenticate，在交易內只讀原件並重驗。接入端比對成果原始位元組與角色、任務、版本，Store.Apply 再驗完整角色欄位及可用參照。只有成功提交的 completed 可採用。running 查詢回 usage，R7 另依契約每 30 秒續租。
5. 失聯或送件結果不明先 Apply unknown。Store.Recover 後用 Restore(config) 讀原綁定，再 Bind 最新快照及 Lookup(ctx, task.Handle())。reconciling 回 found、found_completed 或 found_failed。即使尚未 Apply started，也可由已落盤的 Handle 查回。若在遠端接收後、本機保存 Handle 前中斷，可由受信工作程序注入唯讀 Config.LookupMessage，按組織、工作區、提供者版本、子案、alias 與原 messageId（Attempt）查回簽署的 Task 原件。僅在 reconciling 或 cancelling 且送件紀錄吻合、Handle 檔不存在時使用。驗章及核對操作鍵後才保存 Handle。預設未設定，未假定實機有此介面。缺證維持對帳並交人工，禁止重送或切換來源。
6. 先 Apply cancel 或確認已是 cancelling，再 Cancel。重啟先 Lookup，仍執行中會回 ErrUnknown，可用同一取消鍵重試 Cancel。缺停止或回收證明、簽章不符、收據過期及晚到成果均不得結案。任務逾期仍能收有效取消證明。無效原件留在私有目錄。

## 替身假設與未驗項目

文件未固定下列 Gateway 格式。實機啟用前須以獲准版本比對並調整。

- 建案採 POST /v1/projects/{parent}/children，externalId 與 operationKey 放 JSON，後者同時放 Idempotency-Key。回傳 id、parentId、externalId 與 permissions。
- 探索要求 available、projectId、alias、同源 a2aHttpUrl 與 agentCard。支援介面採 HTTP+JSON 1.0，roles、capabilitiesList 及 inputSchema、resultSchema 指向本版業務契約。要求 receipt/v1，拒絕未知必要擴充。
- 送件採單一 data，metadata 附操作鍵、工具、指引、期限及剩餘額度。回應可包 task 或直接回 Task。metadata.receipt.payload 和 signature 為標準 Base64，以 Ed25519 驗 payload 原始 JSON。簽署欄位見 receipt.go 的 claims，用量跨嘗試累計，resultSHA256 涵蓋單一 artifact part 的 data 原始 JSON。停止與回收採兩個不同的簽署參照。
- 回環證據見 executor_test.go。TestRestart 由兩個新程序讀取同一隔離目錄，child／job／ctx 從 reconciling 查回 found，從 cancelling 查回 cancelled 並取得 stop、release。總計一次送件、一次取消、三次查詢。TestUnknown 模擬無遠端 ID，TestRecoveryIsolation 驗跨工作區與版本拒絕及取消重試。
- 尚待 V14 受控實機驗證真實身分與越權拒讀、建案去重、Card 與回條互通、節點停止回收、跨程序送件與取消對帳。未驗資料庫交易、正式金鑰輪替或實際節點。缺證前不得簽核 V14。

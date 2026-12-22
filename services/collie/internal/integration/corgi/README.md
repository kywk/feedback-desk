# R13-02｜Collie 的 Corgi 接入

使用 [01 固定的 Go SDK](../../../../../contracts/agents/R13.md)。基準為 Airedale `ca331f5070ad8ca2fb88ecaa425b80422e28493e` 與 Corgi `5fd9834fd63ffe2bcfe45e7a7b9da382954687a1`。套件提供串接介面，正式服務裝配和獨立實機驗收另追。

## 05 管理與派工裝配

1. 先在權限邊界確認組織、工作區、連線及核准網段。Config.Origin 取受信 Gateway HTTPS 基址，可含部署前綴與尾端 /v1。HTTP 只允許 127.0.0.1 合成測試。Parent 必須是正式母案 ID。PublicKey 是該版本預先信任的 Ed25519 公鑰。Key 只解析指定 Provider 和 Version。換憑證須升版，保留既有任務所需的舊版本。Dir 由服務提供私有、加密、可跨程序使用 flock、硬連結與目錄同步的持久目錄，權限 0700。原件與指紋禁止回傳或寫日誌。
2. 在交易外用 `Probe(ctx, cfg) (Snapshot, error)` 唯讀探索母案。已有正式綁定時填 Config.Project，先 GetSubproject 核對再探索該子案。探索成功只證明當次可見範圍。建立、invoke、read、cancel 分別由 Gateway 依 Access Client 與 Key 交集驗權。禁止用送件試探權限。
3. 啟用時呼叫 `Open(ctx, cfg) (*Gateway, error)`。持久化 `g.ExternalProjectID()`、`g.ProjectID()` 與提供者版本。重啟或輪替帶回 Config.Project。無紀錄才按外部 ID 列舉，明確空清單才使用穩定鍵建立。已知子案核對失敗不重建。停用時由 05 撤銷派工和目錄資格，保留對應與日誌。
4. 啟用、手動及定時同步使用 `g.Catalog(ctx) (Snapshot, error)`。同一身分和版本可重用 Gateway，按頁保留 ETag。每次重驗 GetAgent 與可用目標卡片。Snapshot 含 ProjectID、SyncedAt、Targets。Target 提供 Alias、Name、Description、Version、Status、Capabilities、BusinessContractSchema、Recovery。暫停目標僅保留識別與狀態。05 合併同範圍同步，核對當前授權版本後整批替換，失敗須使舊候選失效。
5. 指定 `Config.Approve func(context.Context, Target, string, []string) bool`。依正式子案、alias、發布版本、業務 Schema、角色及必要能力比對已核准的角色輸入與成果契約。簽章卡片只有技能標籤，無 Collie 角色授權。未注入一律拒送。既有 worker 仍須由 05 接入此核准流程。Discover 成功回傳受信 cardUrl，SDK 自行選路。
6. Dispatch 提交後用 `g.Bind(task, check)`。Check 每次驗身分、租約、來源、工作區、授權、外送、目的與操作。Send 使用 Attempt 作唯一 messageId，先持久化意圖。結果未知進對帳，禁止重送與備援。切換前排空或人工隔離舊工作，保留舊資料，不提供雙送或舊格式讀取。

## 查回與證據

- Restore 只載入已確認的原綁定。Bind 最新快照後 Lookup。已知 ID 用 GetTask，遺失 Handle 時由 SDK GetTaskByMessageID 內建 SupportsRecovery 檢查，Transport 在 SDK 採用能力前驗簽。查到後以 GetTask 重取收據並核對 task.id、contextId。不支援、查無、拒權或不一致均不能判定未送達。
- 單次操作獨立 Transport，限制回應大小、逾時與重新導向。卡片驗證限定固定 Gateway 的 JCS 子集，僅 ASCII 欄名、物件、陣列、布林及字串，拒絕 U+2028、U+2029、替代字元和未知必要擴充。JWKS 必須與固定公鑰吻合。Task 與 data 值保存原始 JSON。Authenticate 在交易內僅讀本機原件和金鑰快照，重驗摘要及 SDK VerifyReceipt。Store.Apply 另驗完整角色 Schema、有效版本及引用。
- receipt/v1 的 attemptId 是上游嘗試，與 Collie attempt_ref 分開核對。收據未簽署用量，保留既有累計值，監控應標示未知。執行中狀態僅供追蹤。取消中所有回應、取消終態與失敗終態均缺完整清理證據，保留 ErrUnknown，禁止寫回、重派及宣稱已回收。

## 請 PM 另派 Corgi 停止與回收契約

R13-10 `work/air-r13-10` 的 `tests/e2e/v1/r13/README.md` 在該分支。以其 smoke.py 的合成 Outbound Worker 讓送件與取消回應遺失，查回同一任務，觀察程序與檔案鎖。已讀 `~/workspace/tests/airedale/r13/10/smoke-56wagiq6.json`，Airedale 測試基準 `7c45d6d9ddb58ba111fc73020e9eff50ac0d9378`，Corgi 同上。僅一筆任務及一次已結束嘗試。取消 HTTP 200 且查回 TASK_STATE_CANCELED 時，2026-12-22 UTC 07:16:52.670878 程序仍能回應並持鎖，.671120 測試端送 SIGTERM 並確認退出時仍持鎖，.671136 才重新取得槽位。此為測試端干預，不能證明 Gateway 已停止上游。

建議 Corgi 唯一寫入人先定義受權查回的持久證據。分開記錄取消受理、Task 終態、上游程序退出及槽位釋放。後兩者各需可信狀態或可驗證參照，綁定正式專案、任務、嘗試、節點與時間，跨重啟可重查。測試應覆蓋僅取消、僅退出、完整回收、錯節點及舊嘗試。由 01 重新固定 SDK，06 驗證完整證據後才允許結束取消。現版無此通用證據，未新增假端點。

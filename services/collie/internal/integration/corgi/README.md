# R13-02｜Collie 的 Corgi 接入

Rudy 目錄與任務候選流程僅供測試。新版證據保留同次 Get 的成果位元組及回條，舊 Task 仍可離線重驗。已從 Get 讀取上下文與時間戳。v0.1.2 拒絕衝突的協定欄位。狀態不明且任務 ID 明確時保存任務紀錄，另驗查件權後直接 Get，不重送。清單與任務最外層不得有重複鍵。成果 RawOutput 由 Collie 重驗。回應上限 4 MiB。正式切換待使用者決定。查回以 taskId 識別，採用 Get 的上下文並比對本機既有紀錄，忽略訊息清單的上下文。

使用 [固定模組](../../../../../contracts/agents/R13.md)。Rudy v0.2.0 負責未綁定時的子案查找與建立，已知子案以官方 SDK 複核。目錄及任務仍走官方 SDK，詳見[切換紀錄](../../../../../docs/tracking/devlog/rudy.md)。回條與停止證據都要求 agentId。建案回應遺失時可以立即查回，確認唯一對應且驗權成功才綁定。結果不明保留原鍵，禁止另建。

## 05 管理與派工裝配

1. 先在權限邊界確認組織、工作區、連線及核准網段。Config.Origin 取受信 Gateway HTTPS 基址，可含部署前綴與尾端 /v1。HTTP 只允許 127.0.0.1 合成測試。Parent 必須是正式母案 ID。PublicKey 是該版本預先信任的 Ed25519 公鑰。Key 只解析指定 Provider 和 Version。換憑證須升版，保留既有任務所需的舊版本。Dir 由服務提供私有、加密、可跨程序使用 flock、硬連結與目錄同步的持久目錄，權限 0700。原件與指紋禁止回傳或寫日誌。
2. 在交易外用 `Probe(ctx, cfg) (Snapshot, error)` 唯讀探索母案。已有正式綁定時填 Config.Project，先 GetSubproject 核對再探索該子案。探索成功只證明當次可見範圍。建立、invoke、read、cancel 分別由 Gateway 依 Access Client 與 Key 交集驗權。禁止用送件試探權限。
3. 啟用時呼叫 `Open(ctx, cfg) (*Gateway, error)`。持久化 `g.ExternalProjectID()`、`g.ProjectID()` 與提供者版本。重啟或輪替帶回 Config.Project。無紀錄才按外部 ID 列舉，明確空清單才使用穩定鍵建立。已知子案核對失敗不重建。停用時由 05 撤銷派工和目錄資格，保留對應與日誌。
4. 啟用、手動及定時同步使用 `g.Catalog(ctx) (Snapshot, error)`。同一身分和版本可重用 Gateway，按頁保留 ETag。每次重驗 GetAgent 與可用目標卡片。Snapshot 含 ProjectID、SyncedAt、Targets。Target 提供 Alias、Name、Description、Version、Status、Capabilities、BusinessContractSchema、Recovery。暫停目標僅保留識別與狀態。05 合併同範圍同步，核對當前授權版本後整批替換，失敗須使舊候選失效。
5. 指定 `Config.Approve func(context.Context, Target, string, []string) bool`。依正式子案、alias、發布版本、業務 Schema、角色及必要能力比對已核准的角色輸入與成果契約。簽章卡片只有技能標籤，無 Collie 角色授權。未注入一律拒送。既有 worker 仍須由 05 接入此核准流程。Discover 成功回傳受信 cardUrl，SDK 自行選路。
6. Dispatch 提交後用 `g.Bind(task, check)`。Check 每次驗身分、租約、來源、工作區、授權、外送、目的與操作。Send 使用 Attempt 作唯一 messageId，先持久化意圖。結果未知進對帳，禁止重送與備援。切換前排空或人工隔離舊工作，保留舊資料，禁止雙送，保留舊證據重驗。

## 查回與證據

- Restore 只載入已確認的原綁定。Bind 最新快照後 Lookup。已知 ID 用 GetTask，遺失 Handle 時由 SDK GetTaskByMessageID 內建 SupportsRecovery 檢查，Transport 在 SDK 採用能力前驗簽。查到後以 GetTask 重取收據並核對 task.id、contextId。不支援、查無、拒權或不一致均不能判定未送達。
- 單次操作獨立 Transport，限制回應大小、逾時與重新導向。卡片驗證限定固定 Gateway 的 JCS 子集，僅 ASCII 欄名、物件、陣列、布林及字串，拒絕 U+2028、U+2029、替代字元和未知必要擴充。JWKS 必須與固定公鑰吻合。Task 與 data 值保存原始 JSON。Authenticate 在交易內僅讀本機原件和金鑰快照，重驗摘要及 SDK VerifyReceipt。Store.Apply 另驗完整角色 Schema、有效版本及引用。
- receipt/v1 的 attemptId 是上游嘗試，與 Collie attempt_ref 分開核對。收據未簽署用量，保留既有累計值，監控應標示未知。執行中狀態僅供追蹤。失敗終態或取消缺證時保留 ErrUnknown，禁止寫回、重派及宣稱已回收。

## 02c 停止與回收裝配

- 維持 05 既有呼叫介面。取消前先進入 cancelling。Cancel 只要求取消，回應即使附完整觀測也不結案。由恢復身分呼叫 Lookup，遺失 ID 時先按訊息鍵定位，再由原憑證對正式子案及 alias 執行 GetTask。只有該 GET 的原始 Task 可進入停止驗證。
- 05 須在查回與交易驗證兩處配置 `Config.ResolveStop`，型別為 `func(context.Context, pgx.Tx, StopScope) (StopExpectation, error)`。Lookup 傳 nil 交易，Store.Apply 傳現有交易。只讀可信本機資料。依組織、工作區、提供者版本、正式子案、alias、本機任務、嘗試、授權、遠端 ID 和 context 核對唯一 Outbound 領件紀錄，提供遠端 AttemptID、NodeID、DispatchedAtMs（UTC Unix 毫秒）。不得從待驗 stop/v1 自填，不得把本機 Attempt 當作遠端嘗試。
- Resolver 必須核實外部副作用與子任務均已對帳，回傳可追溯的 EffectsRef 和 SubtasksRef。確認沒有副作用或子任務也要有查核紀錄。識別及參照使用套件 segment 格式。未配置、查無、仍在執行、多次嘗試或尚未核實均應拒絕。內建 SDK 不提供獨立領件紀錄或副作用對帳，需由整合端另接可信來源。
- SDK ConfirmedStop 核對任務、嘗試、節點與取消終態。另以原始整數毫秒核對派工、取消、程序退出、槽位釋放依序發生且不在未來。若有狀態時間戳，須與取消時間同毫秒。原件先同步落盤，完整通過後以硬連結原子發布 get-stop 清單，綁定原身分、原件摘要與對帳紀錄。程序退出及槽位釋放各有獨立欄位參照。Authenticate 重驗送件意圖、Handle、原件、清單及本機對帳。雜湊供本機關聯，stop/v1 無離線簽章，依賴受信 Gateway、受管監督程序及私有日誌的完整性。

## 舊版反例與驗收邊界

R13-10 `work/air-r13-10` 的 `tests/e2e/v1/r13/README.md` 在該分支。以其 smoke.py 的合成 Outbound Worker 讓送件與取消回應遺失，查回同一任務，觀察程序與檔案鎖。已讀 `~/workspace/tests/airedale/r13/10/smoke-56wagiq6.json`，Airedale 測試基準 `7c45d6d9ddb58ba111fc73020e9eff50ac0d9378`，Corgi `5fd9834fd63ffe2bcfe45e7a7b9da382954687a1`。僅一筆任務及一次已結束嘗試。取消 HTTP 200 且查回 TASK_STATE_CANCELED 時，2026-12-22 UTC 07:16:52.670878 程序仍能回應並持鎖，.671120 測試端送 SIGTERM 並確認退出時仍持鎖，.671136 才重新取得槽位。此為測試端干預，不能證明 Gateway 已停止上游。

新版已提供單次本地 Outbound 停止查證。Direct、遠端、缺監督回報或無獨立證據時仍待確認。上述舊版反例不能作為新版實機驗收。

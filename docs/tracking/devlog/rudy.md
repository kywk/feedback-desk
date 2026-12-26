# Rudy 導入紀錄

## 第七階段 · 移除 legacy 派工

2026-12-26 依使用者決定執行，產品尚在開發測試，沒有正式環境的舊紀錄需要相容。

- 移除 `COLLIE_CORGI_DISPATCH`、原 SDK 的目錄與派工、平面送件意圖及未加前綴的 Task 證據。部署設定不再輸出此鍵。
- 目錄、派工、查回與取消合併為單一 Executor。官方 SDK 仍用於子案與 Agent 詳情核對、回條及停止證據複驗。
- 原 legacy 案例仍適用者改驗現行路徑，包括未知送件查回、拒絕後不重送、跨工作區與版本隔離、啟用競爭。另驗舊格式一律拒收且不發出請求。

以下各階段提到的切換、回退與舊格式供追溯，現行操作以 [SIT 手冊](../../deployment/rudy-sit.md)為準。

## 第六階段 · 正式派工與回退

2026-12-25 從 b1bf90b 開始，0cd0187 切換 Corgi 目錄與派工，b6a56aa 補齊回退後的取消保護。以 [SIT 手冊](../../deployment/rudy-sit.md)為現行操作依據。以下各階段的候選狀態與步驟供追溯。

- S1、S5 已驗試跑查回、失權、試跑對帳與未受理結案。管理程序只在原授權與期限內查核。正式流程由分析、修復、審查及 QA 各自的復原身分接手。明確未受理只認本機原始證據，未知只查回。
- S2 重現 Send 內三次查詢後各撤權仍送件。改在每次 GetConn 驗權後各零次 POST、not_sent 可對帳，正常一次。兩入口 Get 後撤權均拒收。仍有撥號、TLS、寫出空窗。
- S3、S4 兩入口均驗證取消確定未送達可再要求、回覆遺失不再送。新舊意圖跨設定重啟按原紀錄查回。舊證據可重驗。V1 重新產生設定會保留回退選項。
- S6 本機 Go 1.27.5、Rudy v0.2.0、SDK v0.1.0。make verify、check-ai01、check-corgi-sdk、契約、verify-r0、模組核驗、Collie 競態及 vet、Linux arm64 命令建置、發行輸入及部署設定測試通過。隔離 PostgreSQL 通過 TestAdminPG 與 Corgi 試跑復原。
- 兩次匯出程式提交執行 [R13 合成驗收](../../../tests/e2e/v1/r13/README.md)，Gateway df0f16328cf4b87452bf1d6907dce1f186fe3e79。各兩筆派工、一次訊息查回。重啟重驗、舊寫入拒絕、停止與槽位回收分開驗證通過。未涵蓋常駐 Worker 整站重啟或同單全鏈路。
- 沒有推送、發行、部署、實站及付費驗測。實站版號、在途數量、模型別名、其他選配資料庫案例與獨立驗收仍待確認。

## 早期基準

第一階段只切換 Corgi 子案查找與建立。PM 基準 main `5f8d7931c0aef374946ac92f25c833e512868071`，工作樹 `~/workspace/worktrees/airedale/rudy-01-pm`，分支 `work/air-rudy-01-pm`。受測內容為此基準加未提交變更。實站版號、在途數量與代管別名均未知。

## 第五階段 · v0.2.0 升級

2026-12-25 改用 v0.2.0，提交 `0844f25b26c7e4f1ac2b9c07b9cd0d97b14a5fa5`，校驗值 `h1:unPPEhw4sI5KSGrJaW4gW3CQ7rRcGreU7DDFmMISYRU=`。只更新 Collie 模組、發行清單與文件，程式不必修改，正式派工與諮詢入口不變。

- v0.2.0 新增預設回應上限。Collie 已明確設定 Corgi 4 MiB、外部諮詢 2 MiB，不受影響。沒有使用已移除的介面，也沒有使用統一執行入口。
- Collie 53 個套件競態測試、vet、模組與發行清單核對、check-ai01、check-boundaries、verify-r0、發行腳本測試、三個 Linux arm64 建置通過。
- 沿用第三階段的獨立案例，候選 6 項、原入口 4 項（含子案例 8 項）通過。原入口以本機 Gateway `df0f1632` 通過跨庫測試。
- 沒有重跑候選入口的 Gateway 測試、前端 make verify、實站與付費服務。證據在 `~/workspace/tests/airedale/rudy-v020/`。

## 第四階段 · v0.1.2 唯讀複驗交接

公開代理下載的 v0.1.2 對應 `7db7774bd08988233cc2322966cedcf6cafe6b1f`，校驗值 `h1:6LhpXfXWpUbsGElnSpy1yXHcqKiTjBIkHgnyudS18vc=`。更新 Collie 模組與發行清單，無 Rudy 或 Corgi SDK replace。自第三階段起沒有變更正式通訊入口。本輪調整鎖檔、驗收與文件。make verify、make check-ai01、go mod verify、整合套件與管理模組 vet、Collie 53 個套件競態測試、三個 Linux arm64 建置均通過。4 MiB 邊界實測通過，多一位元組拒收且無重送。包含未追蹤的候選程式，僅匯出 HEAD 會漏測。

- 以先前獨立 QA 的原始 overlay 重跑，候選由 3/6 改為 6/6，原入口 7/7。本輪為原案例複驗，Rudy PM 另派的獨立驗收待辦。重複協定欄位、大小寫衝突、非 ROLE_AGENT 的五個候選分案全數通過，已移除測試跳過條件。
- Corgi 保留 4 MiB，外部諮詢維持原有 2 MiB。Rudy 不檢查 data 與 metadata 的業務內容。Collie 檢查 RawOutput 重複欄位、回條、停止證據與原始位元組。查回清單只提供 ID，內層狀態以 Get 為準。送件回覆狀態衝突且 ID 明確時仍保存 TaskRecord，重啟後一次 Get，零訊息查回，總送件一次。
- 證據在 `~/workspace/tests/airedale/rudy-04/`。candidate.log、production.log、gate.log、recovery.log、ambiguous.log 分別記錄兩組獨立案例、協定測試、查回及原最小重現。gateway/smoke-r19q73bi.json 為候選，gateway/smoke-nvpg2lru.json 為原入口。均使用 df0f16328cf4b87452bf1d6907dce1f186fe3e79 與合成 Outbound。各兩次送件、一次訊息查回、重啟驗證、舊寫入拒絕，停止僅於資源釋放後確認。比照第三階段使用隔離匯出，只在候選測試副本用 trace.py 改接入口。
- 原入口維持 SDK 和 Consult。未驗實站與付費服務。待使用者決定正式切換、合回及部署。代管模型仍待 LLM Gateway 驗證。

於工作樹根目錄使用 Go 1.27.5，測試快取與暫存目錄放在 ~/workspace/，可重跑下列案例。

```sh
Q="$HOME/workspace/tests/airedale/rudy-03/qa"
go -C services/collie/internal/integration test -race -count=1 -overlay "$Q/candidate/overlay.json" -run TestIndependent -v ./corgi ./a2a
go -C services/collie/internal/integration test -race -count=1 -overlay "$Q/production/overlay.json" -run TestIndependent -v ./corgi ./a2a
go -C services/collie test -race -count=1 ./internal/integration/corgi ./internal/integration/a2a
```

## 第三階段 · v0.1.1 驗收與決議（歷史）

公開代理回傳提交 `23e47e45b4174f59b076fabe92a8236c8cb12358`、校驗值 `h1:vnP4S5rLsJsOl/EX613rMa+zZzunstMlMSl2ZWMucgE=`。未加入 replace。依使用者決議，Corgi 目錄及正式任務沿用官方 SDK，外部諮詢沿用 Consult，外部執行自訂擴充不變。未改代管限制。候選入口均未接到正式呼叫端。

- Corgi 候選 rudyCatalog、rudyExecutor 使用 Get 的 a2a.contextId、a2a.timestamp、a2a.state。固定公鑰再驗原始成果，拒絕業務 JSON 重複鍵。缺狀態或上下文不得採用。管理介面另驗 projectId、available 和網址。已存舊意圖時按既有 handle 對帳。獨立 QA 發現 GET 中途撤權仍會交出成果，已在正式及候選入口加入回覆後驗權並複驗。
- 外部候選 consultRudy 以 Network.PinnedAddress 連核准 IP，TLS 驗原主機。單次 Discover 及 Send 共用用戶端。驗卡片摘要、服務、認證、輸入輸出模式及單一純文字 RawOutput。任務或結果不明均留紀錄，不重送。候選不附舊 Idempotency-Key、acceptedOutputModes，尚無對方強制要求的證據。
- 本機證據在 `~/workspace/tests/airedale/rudy-03/`。以 go run 執行該目錄的 ambiguous.go 即可透過回環重現，不需要 Collie 服務。qa/README.md 記錄獨立測試。原入口通過 7/7，候選通過 3/6。候選仍會把衝突的 state、STATE 當作工作中，把 parts、PARTS 中最後一份當作草稿，且接受 ROLE_USER。預期均應拒絕。Rudy 投影後消費端無法取得外層原文，未自行繞過。業務與 metadata 內部仍由 Collie 對實際使用的原文核對。
- 切換前等待 v0.1.2 正式發布並核對提交和模組摘要。從工作樹根目錄執行下列測試。v0.1.1 下原入口五案通過，候選五案失敗，涵蓋完全同名及僅大小寫不同的協定欄位與錯誤角色。一般套件測試會跳過這五項候選驗收。

```sh
COLLIE_RUDY_ACCEPTANCE=1 go -C services/collie test -race -count=1 -run 'Test(Corgi|Consult)Envelope' ./internal/integration/corgi ./internal/integration/a2a
```

本輪以真實 Gateway df0f1632、獨立 PostgreSQL、Redis 及合成 Outbound 測試。gateway/smoke-0x2hruxo.json 為原入口，gateway/smoke-af8jba4h.json 為候選。兩者各兩次送件、一次訊息查回、重啟後重驗、失權寫入拒絕，均在釋放槽位後才確認停止。smoke_local.py 匯出基準加未提交的工作樹內容，報告的 Airedale SHA 只代表基準。候選用 TRACE=1 和 trace.py 在拋棄式副本改接 rudyCatalog 及 rudyExecutor，未變更正式裝配。make verify、make check-ai01、go mod verify、vet、53 個 Collie 套件競態測試及 Linux arm64 三個建置通過。詳見 gate.log、modules.log 和 qa/ 子目錄。

新版通過協定案例後再驗真實 Gateway、管理試跑查件權、背景對帳以及獨立 QA。切換時移除舊通訊，保留舊證據重驗。管理試跑若要查件須另走 authorized，重驗執行模式、read/cancel 授權、當前租約及原任務，不能沿用送件權。未驗實站、真實供應商及代管模型。

## 執行順序

1. **Corgi 佈建與建置**。Go 1.27.5，Rudy 固定 v0.1.2，官方 SDK 固定 v0.1.0，提交與校驗值在 [layout](../../../deploy/v1/layout.json)。移除內附 SDK 及其 replace。未綁定才由 Rudy EnsureSubproject 查找並視需要建立。保留原操作鍵、程序鎖、版本化憑證和綁定。回應遺失可立即查回，仍無法確認時停止，禁止改派。GetSubproject 複驗親子、外部 ID、存取權及狀態。核准私有 HTTPS IP 限單一位址，HTTP 限測試回環，回應上限 4 MiB。啟用時尚未選助手，Rudy 必填的 Alias 使用 provision，僅供建案，不做目標解析或送件。
2. **Corgi 目錄與任務**。現由新版官方 SDK 驗名片、回條及停止證據。只採受信公鑰，核對 cardUrl、HTTP 介面、角色、能力、原始 data 及 Task metadata。agentId 必填，本機觀測 NodeID 保持原契約。Rudy 候選流程已寫好，正式入口待新版驗收。
3. **外部 A2A**。保留目前的核准 IP、HTTPS 主機驗證、自訂執行擴充、2 MiB 上限及人工諮詢草稿隔離。MCP、Bridge、原單、授權、租約、備援、路由和證據均留在產品。
4. **代管模型最後切換**。符合下列預算門檻後才改 agent-runtime。之後以獨立 QA 驗正常入口、關閉 AI 零連線、單來源、撤權、過期、取消、重啟、遺失回應、舊紀錄、機密遮罩及正式發行包，交使用者決定是否合回。

## 第二階段候選流程

依 2026-12-24 Rudy PM 回覆調整。第二階段使用公開 v0.1.0，不加入 replace。第一階段 probe.go 與 probe.log 保留供追溯。正式 Catalog、Bind 維持現況。候選 rudyCatalog、rudyExecutor 僅由測試啟用。

- Discover 列出別名。送件以 Resolve 解析，取名片原文再以設定公鑰驗簽，驗角色、能力、輸入契約及目標。先獨占寫入送件意圖與 Target，重驗授權及期限後才 Send。以租約與工單期限較早者限制整段呼叫，含 Rudy 再次探索。上限 4 MiB。只傳 Input.JSON，操作鍵、指令、工具與餘額留在本機。
- 保存回傳狀態及任務紀錄。明確拒絕或未送出不查回。結果不明不重送，查無仍待核。無 ID 時依原訊息 Recover，有 ID 直接 Get，別名暫停也不再 Resolve。Cancel 只發一次，停止須另以 Get 證明。採用前須重新驗權。
- 送件權不能授權查件。verificationagent/remote 及 agentadmin/trial_execution 的送件檢查會拒絕 lookup。TestRudySendOnlyThenSeparateLookup 示範先留 ID 再由另行授權的對帳程序查件。正式切換前仍須驗證管理試跑與背景對帳接點。
- 新檔以 `collie-corgi/get/v1` 加換行區別舊 Task，摘要涵蓋整份證據。一次 Get 提供任務 ID、上下文、狀態、時間、成果、回條與停止資料。JSON 以 base64 保存原始位元組，固定公鑰另存 key- 檔。Rudy 驗回條後仍須 SDK 以固定公鑰複驗，無法取得金鑰留待再查。停止沿用 ConfirmedStop 與整數時間核對。舊檔只讀重驗，不改寫。無須完整 HTTP 原件。
- 第二階段 v0.1.0 缺上下文與時間，曾由測試注入。第三階段已移除注入，直接取自 Get。

### 查回的最小重現與已確認的判定

在本分支根目錄執行 `go run ~/workspace/tests/airedale/rudy-02/recover_context.go`，僅連合成回環端點。以 MessageID 查回，GET /tasks 回傳 job、foreign，GET /tasks/job 回傳同一 job、ctx、TASK_STATE_WORKING。Rudy v0.1.0 輸出 `requests=2 task=job status=accepted error=<nil>`。原 TestUnknownMessageRecovery 拒絕上下文錯配。Rudy PM 已確認此差異符合契約，無須列為切換條件。Corgi 以 taskId 唯一識別，回條亦綁定 taskId。只用訊息查詢取得 ID，以上述 Get 的 ctx 為準。若已有本機上下文，remember 核對工單與不可覆寫的 handle，衝突不採用。沒有舊值才採用 Get 的上下文。查件仍另驗授權。v0.1.1 已發布。

### 外部 A2A 決議

正式執行保留現有用戶端。依訊息查回、冪等標頭、請求 metadata 及簽章屬 urn:collie:external:execution:1，第二個專案需要時再提共用。諮詢候選使用新版固定 IP，保留原 TLS 主機名及名片摘要。同一 agent 用戶端 Discover、核對名稱與認證和輸出格式、重驗授權後 Send。只接受立即單一文字，收到任務保存紀錄且不重送。現有諮詢測試未證明對方強制冪等標頭，切換前仍須核對。

### 本輪驗證

證據位於 `~/workspace/tests/airedale/rudy-02/`。涵蓋單次送件、明確拒絕、遺失後查回、換簽章金鑰、查詢中租約到期、撤權、回條與停止竄改、缺金鑰及舊檔重驗。Collie 全套競態測試 53 個套件、go mod verify、Corgi 套件 vet 通過。Linux arm64 三個程式建置完成，modules.log 確認 Rudy、SDK 均為 v0.1.0。make verify、make check-ai01、verify-r0、gofmt 與 git diff --check 通過。此輪未重跑跨庫實機測試。

## 代管模型切換條件

本機未設定 COLLIE_ANALYSIS_CONFIG、COLLIE_AGENT_SERVICES，專案 local 未找到生效模型配置。測試別名不代表使用中模型。待取得去敏清單後按別名逐列記錄協定、核准輸入上界、輸出上限、推理強度、價格、幣別、額度及驗證結果。不要傳遞含 Key 的設定檔。

| 來源 | 別名與上限依據 |
| --- | --- |
| PM、RD 及各自 Alternatives | 逐一取代管設定 Target、MaxOutput、FramingTokens、InputPrice、OutputPrice。共用別名若限額不同，須拆分或核准共同較低上限 |
| 管理試跑 | 代管 Site.Resource，現行輸出上限 min(Trial.Tokens, 2048)，輸入上界為完整請求位元組數加 256 |

單次輸出、推理強度、整體額度由 LLM Gateway 依別名設定。Collie 控制每張工單的剩餘 token、費用、輪數、工具次數和總時間。切換後不傳逐輪上限。令 I 為包含工具、歷史與格式的輸入上界，O 為別名輸出上限。每輪送出前驗 I + O 不超過剩餘 token 且 I × 輸入單價 + O × 輸出單價不超過同幣別餘額。缺上界、溢位、過期或不足就不送。依實際用量扣帳，缺用量停下對帳。切換前須驗證 Rudy 實際編碼的輸入上界和雙協定資料保存政策。

逐別名以合成長輸出驗截斷及用量，隔離額度耗盡時確認拒絕且不重送，正常回應驗輸入、輸出與總用量。另驗剛好足夠與差一單位時的請求數。需付費時先獲同意。以上未驗，保持現有限制。

## 切換與回復

停止新收件、試跑與備援，保留查回與對帳程序。在已授權的組織及工作區範圍，以唯讀權限執行以下統計，另核對佇列、操作收據及私有日誌中無未結意圖。

```sql
SELECT state, count(*) FROM agent_tasks
 WHERE organization_id = $1 AND workspace_id = $2
 AND state NOT IN ('completed','failed','cancelled') GROUP BY state;
SELECT state, trial, count(*), count(external_ref) AS with_remote_id
 FROM agent_attempts WHERE organization_id = $1 AND workspace_id = $2
 AND ended_at IS NULL GROUP BY state, trial;
```

未結或證據不全先用原版對帳，保留原始紀錄。排空後保存舊版套件、設定與綁定，確認 SDK 和 Gateway 成對、正式專案 ID、端點、受信金鑰、授權與預算。先唯讀探索，核准後才執行合成試跑，再逐來源開放。回復前再次停收、排空與對帳，還原成對版本和原設定。禁止新舊雙送、清庫、刪卷或改寫舊證據。

## 驗證紀錄

本機證據在 `~/workspace/tests/airedale/rudy-01/`。Go 1.27.5、Node 26.15.1、pnpm 12.30.1、Python 3.13.15。公開代理全新快取校驗相符。GOWORK=off 的 go mod tidy 成功，該模式下 go mod verify 對三個既有本地模組報 missing ziphash，使用專案 workspace 驗證通過。正式命令依賴未連結 rudytest。

- 跨庫固定 Corgi `df0f16328cf4b87452bf1d6907dce1f186fe3e79`。測試端改用新版管理介面、201 送審及明確建案者。修正舊 agentCardUrl 假設後，SDK 與 Collie 均通過。使用隔離匯出與合成 Outbound，Collie 以工作樹內容取代腳本預設的 HEAD 匯出。報告中的 airedale SHA 只是基準。
- gateway/smoke-nutk_bc1.json 記錄兩筆任務、兩次送件、一次訊息查回、舊寫入拒絕、重啟驗證與釋放後採用。gateway/smoke-1aiwcy7p.json 驗證 SDK 取消回應遺失，程序退出而未釋放時仍不可採用。
- Go overlay 分別移除名片、回條、停止查驗，TestAuthorization、TestReceipts、TestStopLookup 各自抓到缺陷。未修改模組快取或上游。
- 未驗完整離線包、獨立 QA、實站、真實帳號與既有在途工作。此輪未跑需額外啟用的 PostgreSQL 工單整合、瀏覽器驗收或付費服務。真 Gateway 測試使用獨立 PostgreSQL 與 Redis。
- 最終 make verify、make check-ai01、check-generated、check-boundaries、python3 -B scripts/verify-r0.py、git diff --check 通過。go -C services/collie test -race -count=1 ./... 有 53 個套件通過。Python 發行及部署清單測試共 8 項通過，Linux arm64 管理、分析、修復三個 Make 目標建置成功。

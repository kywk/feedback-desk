# Collie 分析工作程序

沿用 DATABASE_URL、DB_MANIFEST（預設 db/manifest.json）、COLLIE_ORG_ID、
COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER、COLLIE_AIREDALE_ORIGIN、
COLLIE_AIREDALE_TOKEN_DIR。僅內建來源時可同時省略兩項 Airedale 設定。指定 COLLIE_BINDING_ID 同步時須提供兩項。
未設定 COLLIE_ANALYSIS_CONFIG 時只處理留言 Outbox 與選用同步，不領分析工作，保留人工操作。

啟用時將 COLLIE_ANALYSIS_CONFIG 指向部署者管理的絕對 JSON 路徑（一般檔案，0600）。
先驗庫，再驗三個小寫 UUIDv7、服務帳號與工作區 developer 身分。設定錯誤停止。
一個工作區部署一組核准路由，單工領件，租期 30 秒，最多五次。啟動與每次領件前
執行 Engine.Reconcile，內含留言投遞。Engine.Process 管理續租與完成。SIGTERM
或中斷取消工作，失聯待對帳。更新設定須重啟，保留原版本設定和私有收據供對帳。

## JSON 欄位

- Binding、Provider、Definition、Instruction 為核准來源、提供者、PM 定義和指引的 UUIDv7。
  Version 為提供者 row_version 正整數。Target、Protocol、Endpoint、Currency
  對應模型或別名、協定、連線 HTTPS 端點及預算幣別。須已啟用政策、PM 路由及 invoke 授權。R6 建立的提供者未指定幣別時採用部署設定 Currency，已有幣別則須相符。
- SummarySHA256 為非空小寫十六進位字串陣列。僅列入已審核可外送的摘要，
  對標題、換行、描述串接後的前 2048 字元取 UTF-8 SHA-256，不額外補換行。
  未核准或路由不符時由分析流程交人工。僅准文字與核准識別碼，無附件、知識或工具。
- responses 或 chat_completions 需 Guide（與指引本文相同）、Key（該版本憑證）、
  Journal（既有私有絕對目錄，0700）、MaxOutput、InputPrice、OutputPrice、FramingTokens。
  數值皆正整數，價格為每 token 的一億分之一幣別單位。限能保證輸入 token 上限
  不超過請求位元組數加 FramingTokens 的閘道，單輪執行。
- PM 和 RD 各可用 Alternatives 陣列列出完整候選。各定義須相異，Binding、Currency 與同角色 Proofs 須一致。版本化路由須填 Connection、Grant 和各自的 ConnectionVersion、GrantVersion。每個候選以 AllowFallback 明確授權備援，仍須符合規則、派送權、剩餘預算與停止回收條件。人工選定或失聯未對帳時禁止切換。
- a2a_1.0 需 Key、Journal、PublicKey（Base64 Ed25519 公鑰），不設 Instance。連線與授權版本欄位移入 Remote，另填 Source、Scope、Card。
  - corgi 需頂層 Parent、HTTPS origin 和 Remote.Publication、Remote.SchemaSHA256（業務契約原始位元組的 SHA-256 小寫十六進位值）。Scope 指向既有子專案。派送後查回與取消只還原原綁定。沒有獨立回收證據時持續待對帳。
  - external 另填 Remote 的 Service、Address（核准 IP）、AuthScheme、EvidenceDir（0700）和 ObserverKey（獨立 Ed25519 公鑰）。需另備可信觀測端，禁止以探索結果或遠端自行宣告作為回收證據。
- mcp 或 bridge 需 Instance（已配對實例 UUIDv7）與 Listen（127.0.0.1:非零埠），
  不填 Key。只在回環介面開對應的 /mcp 或 /bridge，Bridge 另有 /bridge/report。
  由可信 TLS 反向代理轉入，沿用 R6 認證領件。清理回報只留待對帳。

## RD 唯讀分析

頂層保留 PM 設定，選填 RD 物件，使用相同欄位與獨立的定義、指引、摘要白名單及憑證。Binding、Currency 必須一致。兩者都用外部實例時可各自指定 Listen，同一 Listen 僅可使用同一協定。管理端與 worker 需共用 COLLIE_REPOSITORY_ROOT。沒可讀庫時保留 PM 初判並交人工，R6 不接受空庫 RD 輸入。

RD.Proofs 將核准外送的 evidence UUID 對應到 sha256: 加 source_ref 原始 UTF-8 的小寫十六進位 SHA-256。只接受同單當版 iN、未過期、有期限、無附件、kind 為 repository_inspection 的紀錄，digest 須與部署設定相同。source_ref 由可信檢查端以 Go json.Marshal(analysisworker.Proof) 產生，依序包含 Version（ticket_versions.id）、Policy（policies.id）、Repository、Branch、BaseCommit（完整提交雜湊）、Risk、RuleVersion、Paths、PermissionChange、Preauthorized。每庫限一份，須已查證基底、實體路徑和實際變更。缺證時不能產生修復方案。部署設定變更需重啟，正式證據產生端待 R8。

RD 只收到摘要、契約識別碼及通過檢查的證據 ID。R6 事件缺少可信路徑參數，分析不啟用工具。R8 需在隔離 checkout 重新驗證基底、每個路徑與實際差異，重查逐庫核准及工具授權，風險或範圍變更須重新審核。

## 整合限制

先備妥工作區核准指引，再由管理 API 建立提供者和角色定義。外部實例由管理 API 發碼，透過 /api/v1/agent-pairings/exchange 一次兌換，與 MCP task_pair 分開。外部獨立查回與停止證明尚未接入。未證實停止與回收時不重送。整合後在 services/collie 執行
`unset GOROOT; go test ./cmd/collie-worker ./internal/analysisworker`。

## Jira 與 GitLab 分析

管理端與分析端共用 [collie-native 設定](../collie-native/README.md) 的 COLLIE_NATIVE_CONFIG、COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER。每份設定限一個工作區。管理端另保留 COLLIE_NATIVE_GRANTS，讀原單時須配置登入人員本人的 Delegates 項目，並通過工作區及來源驗權。分析端只用 ServiceActor，COLLIE_ANALYSIS_CONFIG 的 Binding 指向該來源綁定。更換設定或 writer_epoch 後同步重啟。

每個分析程序只領該 Binding 的 analyze、triage、analysis，工作區共用並行上限。原生同步與原生留言投遞只交給 collie-native，沿用逐筆外送核准及收據對帳。每個工作區同一供應商的綁定應放在同一份完整設定，避免多個原生程序用不完整的路由領取同一供應商的留言。Airedale 同步與留言仍使用原有設定，COLLIE_BINDING_ID 僅供 Airedale 同步。

在 services/collie 執行 `sh internal/native/test-fresh.sh`。使用本機映像、新建無外網 PostgreSQL 與合成來源回應，成功後停止測試容器。

## 直接派送與證據

修復與審查沿用各自的計畫設定，Remote 使用上述 A2A 欄位。QA 簽署指派的 RemoteDigest 為私有政策目錄中 `<digest>.transport` 檔案的 SHA-256 小寫十六進位值。檔案使用 0600，內容為 `verificationagent/remote.Config` JSON，Approval 欄位展開至頂層，Dir 指向私有收據目錄。未指定 RemoteDigest 的外部 QA 走既有 MCP 或 Bridge 領件。

外部 A2A 觀測端按 `remote.Config.evidenceDigest` 的 Go JSON 編碼計算摘要，綁定組織、工作區、任務、嘗試、授權、幣別、路由、收據、結果原文雜湊及工具。將 64 位元組 Ed25519 簽章接上簽署的 `json.Marshal(remote.Observation)` 放入 EvidenceDir 的 `<digest>.signed`（0600）。有效期至多一分鐘，收件與採用時均須有效。須證實用量和操作已對帳，完成時另驗結果，失敗或取消時另驗停止與回收，兩者須有不同證據識別碼。此程序只讀取證據，未包含觀測端。

### Corgi 停止查核

要採用取消結果，請在 Remote 設定 EvidenceDir（本機絕對路徑，0700）及 ObserverKey（獨立觀測端的 Base64 Ed25519 公鑰，須與 PublicKey 不同）。QA 的 transport 檔直接在頂層填寫這兩欄。缺設定或缺證時保持待查。

觀測端依唯一 Outbound 領件紀錄及副作用、子任務查核紀錄產生 `remote.StopObservation`。禁止從待驗的 stop/v1 或 Gateway 收據反填。以 Go `json.Marshal([]any{"collie/corgi/stop/v1", scope})` 的 SHA-256 小寫十六進位值作為 Digest，scope 為完整的 `corgi.StopScope`。將 64 位元組 Ed25519 簽章接上簽署的 `json.Marshal(remote.StopObservation)`，原子發布至 EvidenceDir 的 `<Digest>.signed`（0600，最多 8192 位元組）。

ObservedAt 至 ExpiresAt 最多一分鐘。AttemptCount 須為 1，Expected 填遠端 AttemptID、NodeID、DispatchedAtMs（UTC Unix 毫秒）、EffectsRef、SubtasksRef。即使無副作用或子任務也須留下對帳參照。Stopped、Released、EffectsReconciled、SubtasksReconciled 均須為真。查回及交易採用各自讀取有效簽證，兩次 Expected 必須一致。觀測端由部署方另備。

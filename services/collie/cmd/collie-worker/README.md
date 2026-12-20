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
  未核准或路由不符時由分析流程交人工。僅准文字與核准識別碼，無附件、知識、工具或自動替代路由。
- responses 或 chat_completions 需 Guide（與指引本文相同）、Key（該版本憑證）、
  Journal（既有私有絕對目錄，0700）、MaxOutput、InputPrice、OutputPrice、FramingTokens。
  數值皆正整數，價格為每 token 的一億分之一幣別單位。限能保證輸入 token 上限
  不超過請求位元組數加 FramingTokens 的閘道，單輪執行。
- a2a_1.0 需 Key、Journal、Parent（父專案）、PublicKey（Base64 Ed25519 公鑰）。
  Endpoint 僅填 HTTPS origin。取得派送許可後才開子專案，查回與取消只還原既有綁定。
- mcp 或 bridge 需 Instance（已配對實例 UUIDv7）與 Listen（127.0.0.1:非零埠），
  不填 Key。只在回環介面開對應的 /mcp 或 /bridge，Bridge 另有 /bridge/report。
  由可信 TLS 反向代理轉入，沿用 R6 認證領件。清理回報只留待對帳。

## RD 唯讀分析

頂層保留 PM 設定，選填 RD 物件，使用相同欄位與獨立的定義、指引、摘要白名單及憑證。Binding、Currency 必須一致。兩者都用外部實例時需共用 Listen 與協定。管理端與 worker 需共用 COLLIE_REPOSITORY_ROOT。沒可讀庫時保留 PM 初判並交人工，R6 不接受空庫 RD 輸入。

RD.Proofs 將核准外送的 evidence UUID 對應到 sha256: 加 source_ref 原始 UTF-8 的小寫十六進位 SHA-256。只接受同單當版 iN、未過期、有期限、無附件、kind 為 repository_inspection 的紀錄，digest 須與部署設定相同。source_ref 由可信檢查端以 Go json.Marshal(analysisworker.Proof) 產生，依序包含 Version（ticket_versions.id）、Policy（policies.id）、Repository、Branch、BaseCommit（完整提交雜湊）、Risk、RuleVersion、Paths、PermissionChange、Preauthorized。每庫限一份，須已查證基底、實體路徑和實際變更。缺證時不能產生修復方案。部署設定變更需重啟，正式證據產生端待 R8。

RD 只收到摘要、契約識別碼及通過檢查的證據 ID。R6 事件缺少可信路徑參數，分析不啟用工具。R8 需在隔離 checkout 重新驗證基底、每個路徑與實際差異，重查逐庫核准及工具授權，風險或範圍變更須重新審核。

## 整合限制

先備妥工作區核准指引，再由管理 API 建立提供者和角色定義。外部實例由管理 API 發碼，透過 /api/v1/agent-pairings/exchange 一次兌換，與 MCP task_pair 分開。外部獨立查回與停止證明尚未接入。未證實停止與回收時不重送。整合後在 services/collie 執行
`unset GOROOT; go test ./cmd/collie-worker ./internal/analysisworker`。

## Jira 與 GitLab 分析

管理端與分析端共用 [collie-native 設定](../collie-native/README.md) 的 COLLIE_NATIVE_CONFIG、COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER。每份設定限一個工作區。管理端另保留 COLLIE_NATIVE_GRANTS，讀原單時須配置登入人員本人的 Delegates 項目，並通過工作區及來源驗權。分析端只用 ServiceActor，COLLIE_ANALYSIS_CONFIG 的 Binding 指向該來源綁定。更換設定或 writer_epoch 後同步重啟。

每個分析程序只領該 Binding 的 analyze、triage、analysis，工作區共用並行上限。原生同步與原生留言投遞只交給 collie-native，沿用逐筆外送核准及收據對帳。每個工作區同一供應商的綁定應放在同一份完整設定，避免多個原生程序用不完整的路由領取同一供應商的留言。Airedale 同步與留言仍使用原有設定，COLLIE_BINDING_ID 僅供 Airedale 同步。

在 services/collie 執行 `sh internal/native/test-fresh.sh`。使用本機映像、新建無外網 PostgreSQL 與合成來源回應，成功後停止測試容器。

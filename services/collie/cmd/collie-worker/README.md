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
  未核准或路由不符時由分析流程交人工。僅准 PM 文字，無附件、知識、工具或自動替代路由。
- responses 或 chat_completions 需 Guide（與指引本文相同）、Key（該版本憑證）、
  Journal（既有私有絕對目錄，0700）、MaxOutput、InputPrice、OutputPrice、FramingTokens。
  數值皆正整數，價格為每 token 的一億分之一幣別單位。限能保證輸入 token 上限
  不超過請求位元組數加 FramingTokens 的閘道，單輪執行。
- a2a_1.0 需 Key、Journal、Parent（父專案）、PublicKey（Base64 Ed25519 公鑰）。
  Endpoint 僅填 HTTPS origin。取得派送許可後才開子專案，查回與取消只還原既有綁定。
- mcp 或 bridge 需 Instance（已配對實例 UUIDv7）與 Listen（127.0.0.1:非零埠），
  不填 Key。只在回環介面開對應的 /mcp 或 /bridge，Bridge 另有 /bridge/report。
  由可信 TLS 反向代理轉入，沿用 R6 認證領件。清理回報只留待對帳。

## 整合限制

先備妥工作區核准指引，再由管理 API 建立提供者和角色定義。外部實例由管理 API 發碼，透過 /api/v1/agent-pairings/exchange 一次兌換，與 MCP task_pair 分開。外部獨立查回與停止證明、
RD 選庫決策尚未接入。未證實停止與回收時不重送。整合後在 services/collie 執行
`unset GOROOT; go test ./cmd/collie-worker ./internal/analysisworker`。

# R9 管理 API 組裝

管理程序註冊 resolution、case-links、verifications、invitations。工作階段與本單來源由 resolutionapi 查證，交易鎖內再查 Recheck。其他外部單缺少該次操作者的來源觀測，一律隱藏。邀驗要求 comment，僅寫 accepted 與 case.invite，Lifecycle 和傳送另接。

COLLIE_DEPLOYMENT_SOURCES 為 JSON 物件，鍵為 environments.deployment_source，值為專用唯讀本機目錄的絕對路徑。禁止使用網路掛載、上傳或儲存庫目錄。由可信觀測器原子更新環境 UUID 加 .json 的檔案，格式為 json.Marshal(verificationproof.Release)，觀測限一分鐘內。inspect 透過 verificationproof 建立 24 小時證據，GET 僅重驗。任一庫缺證或漂移即封鎖。

## 本卡採用的證據格式

由可信審核端寫入 evidence，本 API 不提供自行核准入口。ticket_id 為收件單，revision 為該單版本 UUID，expires_at 必須仍有效。pin 是對以下依序排列的 JSON 陣列做 Go json.Marshal，再取 SHA-256 小寫十六進位並加上 sha256: 前綴。u 為 verification.Subject，ds 為依交付順序的 verification.Deployment 陣列，時間為 UTC。驗收條件取 repair_plans.acceptance，支援 JSON 字串陣列或單一文字。

| kind | visibility | source_ref | pin 輸入 |
| --- | --- | --- | --- |
| verification.coverage | internal | 方案 UUID | u，跨單時須核准該單適用整份方案條件 |
| verification.manual | internal | 執行者 UUID | u、ds、執行者 UUID、執行時間、結果、覆蓋陣列 |
| case.invitation | public | evidenceDigest | u、evidenceDigest、核准摘要、實際公開版本、步驟陣列 |

配置 Whippet 時須由組裝者提供 Config 的 Published、ValidateRuns、Whippet、QA 與對帳用 RecoverQA。前兩者限本地查證，須驗授權範圍、測試版本、當前 attempt、產物與 QA 證據。缺設定不降級人工。QA 須遵循 verification.QAKey。

從 services/collie 執行 `unset GOROOT; sh internal/verification/test-postgres.sh composition`。以新隔離容器跑 T21 disconnect 和 TestComposition，不呼叫外部服務。

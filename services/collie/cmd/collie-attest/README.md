# collie-attest

受控審核端使用 [R9](../../../../contracts/agents/R9.md) 與 [resolution 證據格式](../../internal/resolution/README.md)。只讓受信任操作端持有 collie_app 連線。以本人有效 human session 操作，需同時有工作區 reviewer 和 developer 或 admin 工程權限。單有 admin 不代替 reviewer。人工實測者須本人具審核權，本工具不接受代填執行者。沒有額外雙人簽核。

在 services/collie 執行。由受控環境注入 COLLIE_DATABASE_URL、COLLIE_ATTEST_SESSION（原始 session，無 Bearer 前綴），使用 db/manifest.json 驗庫。部署觀測沿用 COLLIE_DEPLOYMENT_SOURCES。外部來源依 collie-management 設定 COLLIE_AIREDALE_ORIGIN、COLLIE_AIREDALE_TOKEN_DIR 或 COLLIE_NATIVE_CONFIG、COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER。對收件單和方案擁有單在交易外以操作者權限即時讀原站，缺設定、失權或漂移即拒絕。沒有傳送、啟動測試或排程功能。

```sh
unset GOROOT
go run ./cmd/collie-attest < approved.json
```

每次讀一個 JSON 物件，欄名區分大小寫，上限 64 KiB。由內部審核紀錄取當前收件單及流程、不可變方案與環境。OperationKey 每次新操作產生 UUIDv7。以下為合成格式範例。

```json
{
  "OrganizationID": "01900000-0000-7000-8000-000000000001",
  "WorkspaceID": "01900000-0000-7000-8000-000000000002",
  "OperationKey": "01900000-0000-7000-8000-000000000003",
  "TicketID": "01900000-0000-7000-8000-000000000004",
  "VersionID": "01900000-0000-7000-8000-000000000005",
  "RunID": "01900000-0000-7000-8000-000000000006",
  "SourceRevision": "r2",
  "PlanID": "01900000-0000-7000-8000-000000000007",
  "PlanDigest": "synthetic",
  "EnvironmentID": "01900000-0000-7000-8000-000000000008",
  "Kind": "verification.coverage",
  "Coverage": ["重新整理後保留選項"]
}
```

保留前 11 個共用欄位，替換 Kind 和其後的欄位。收件單須處在 deployment 或 verification。

| Kind | 專用欄位與審核責任 |
| --- | --- |
| verification.coverage | Coverage 依原順序列完整方案驗收條件。逐單查核適用性後核准。跨單須先確認雙方同案例關聯。 |
| verification.manual | Coverage 同上，加 DeploymentDigest（inspect 後 resolution 的 deploymentDigest）、ExecutedAt（部署後 UTC RFC3339，Z 結尾）、Result（passed、failed 或 inconclusive）。本人實測後發行，將輸出 UUID 作為 manual 的 proofId，其餘值原樣送管理 API。 |
| case.invitation | EvidenceDigest 取 passed 的 evidenceDigest。Summary、Version、Steps 分別為公開摘要、當前 ReleaseRef、非空且不重複的步驟字串陣列。逐字確認只揭露本單可公開內容，人工排除其他單、個資與內部細節。版本若非公開代號不得核准。 |

邀驗核准時，同一交易另寫入同時到期的 internal `case.delivery`，保存 Gate 回傳的完整 Clearance 與核准公開內容。邀驗須由核准本人以同一工作區身分提出。原鍵重試須有唯一且內容、到期時間皆相符的送達證據。僅有舊公開證據時拒絕重試，須用新鍵重新核准。同一人、同單、同一 Subject 已有有效送達證據時拒絕另鍵重發。

本版未接 Whippet 產物查證，配置時阻擋人工與邀驗。成功只輸出證據 UUID，有效一小時。在有效狀態下用原鍵及相同內容重試可取回原 ID，異內容回滾。結果不明時先按工作區、actor_ref 與 operation_key 查 operation_receipts，external_ref 對應 evidence.id 與 audit_logs.trace_id，target_ref 是原單，expected_revision 是版本。收據與稽核只存參照和摘要，審核端另保管核准輸入。邀驗仍須由管理 API 重驗，發行不代表已送達。

## 隔離測試

從 services/collie 執行 `unset GOROOT; sh cmd/collie-attest/test-postgres.sh`。只使用本機快取映像、新容器與 T21 合成資料，記憶體 HTTP 路由搭配 resolution.Dispatch 驗證內建單公開留言、送達收據及去重，不啟動外部服務。成功回收本次容器，失敗保留。checks.go 對齊 resolution 的未匯出權限與觀測計算，調整任一側須重跑相容測試。

# R5 原生來源與中繼

[OpenAPI](openapi.yaml) · [合成案例](examples.yaml) · [Collie 設定](../collie/openapi.yaml) · [T10](../../services/collie/internal/queue/README.md)

根目錄執行 `node contracts/integrations/verify-r5.cjs`、`node contracts/collie/verify-r4.cjs`、`node packages/generate.mjs collie --check`。前置契約未接服務。下列簽名供三卡實作。

## 綁定與授權

- `connectionId`、`Route.Binding`、`Sync.Binding` 都是工作區來源綁定 UUID。組織連線 `connectionRef` 對應 `source.Reference.Connection`。站台、專案、服務帳號與委派身分取自可信設定及當前授權。不得從通知選租戶、端點或憑證。
- 工作區管理員以既有 sources CRUD 設定。服務端解析 grant 後，僅 Jira、GitLab 必填 native，部署與連線一致且不可變。api 禁填 ingress、verifySecretRef、webhookUrl，其他模式須有綁定專用驗證密鑰參照及 direct 或 receiver，網址由伺服器產生。無法驗證通知只開 api。錯配回 422，未授權資源隱藏。PUT 用強 ETag，輪替、撤權或停用立即封鎖舊工作。
- 預選 hybrid、label、comment，建立時明傳值及標籤。intervalSeconds 按綁定控制輪詢，health、lastSyncAt 由服務更新。capabilities 為最近探測的有效回寫上限，缺值不授權。每次取工作區、grant、綁定、實際委派帳號及物件權限交集。read 不寫，comment 可公開留言，update 只加白名單欄位，transition 再限指定轉換。欄位及轉換不可借留言通道送出。
- 可信執行帳號具 developer 或人員 admin 及已驗證外部帳號。用 scope.Within 內的 scope.Access(ctx, tx, bindingID, externalID, action) 解析 source.Binding，通知用 webhook，輪詢用 sync。交易外才連線，重驗授權及 epoch 後才提交。無權回 source.Hidden，無法查證停寫待對帳。

## T11 Jira、T12 GitLab

兩套件 `internal/integration/{jira,gitlab}` 各實作 [native.Adapter](../../services/collie/internal/source/native/contract.go)。注入受控 HTTP client、路由及密鑰解析器。以下為各自 Adapter 的方法。

```go
Kind() string
Read(context.Context, source.Reference) (source.Snapshot, error)
Changes(context.Context, source.Reference, string) (source.Page, error)
Post(context.Context, source.Comment) (string, error)
Lookup(context.Context, source.Comment) (string, error)
Verify(context.Context, native.Route, http.Header, []byte) (string, native.Hint, error)
Resolve(context.Context, source.Binding, string, native.Hint) ([]byte, bool, error)
```

| 卡 | 驗證與定位 | 權威重讀 |
| --- | --- | --- |
| T11 | jira_cloud、jira_data_center。以綁定密鑰驗原始本文 X-Hub-Signature。只收規格列出的六種事件，Cloud 優先 X-Atlassian-Webhook-Identifier。以站台與 issue.id 定位，key 僅顯示 | 依部署 REST 格式讀取工單、可見留言與允許轉換，映射結案及重開。限制留言權限不明即排除，跨專案移動須重授權 |
| T12 | gitlab_com、gitlab_self_managed。TLS、固定時間核對 X-Gitlab-Token，X-Gitlab-Event 與本文相符。只收 Issue Hook 和 Issue 的 Note Hook。核對 project.id，以站台、專案與穩定 id 定位，iid 僅供 API 與連結 | REST v4 重讀 Issue、Notes，逐次核對機密與內部可見性。排除 MR、提交留言。來源授權不含推送或建立 MR |

1. Verify 回 eventID 與 NativeHint。無可靠事件 ID 時以站台、專案、物件、事件種類與穩定異動識別組鍵。changeRef 識別該次異動，occurredAt 用來源時間，ID 轉十進位字串。不得以接收時間或本文猜測修訂。
2. Resolve 核對綁定、權威異動、作者、可見性與修訂，回 [正規化 JSON](../events/ticket.schema.json) 及 authorized。固定 event_id、connection_id 與原始異動，重播不得改綁最新修訂。Read 再取最新 Snapshot。刪除、失權或無法證實不得猜測、ACK 或推游標。
3. 先篩選再依 automatic、label、command、manual 判斷。以服務帳號與操作收據排除回聲。指令須核對可見留言、作者觸發權及精確指令，獲准才轉 analysis.requested 並省略 comment_id。手動、回聲與歷史匯入不自動觸發。觸發不授予回寫或核准權。
4. Changes 用重疊時間窗、穩定 ID 與不透明游標補漏。逐筆驗證後呼叫 sync.Receive(ctx, intake.Poll, change, authorized)，全頁提交後才保存游標。同綁定事件去重，同原單有效版本與階段合併。歷史匯入走 sync.Pull(ctx, operationUUID)，含起不含迄。
5. T10 Store.Deliver 按 Kind 選件，須依每筆 Reference 精確解析站台及帳號。Post 重驗版本、接手、結案及外送政策，標示 AI，回外部留言 ID。結果不明回 source.Unknown，僅 Lookup 以原操作鍵對帳。禁止外送內部討論、程式碼、敏感日誌與未映射附件。

## T13 直接入口與 DMZ

Collie 的 `internal/source/receiver` 提供以下接點。直接入口呼叫 adapter.Verify 後交給 Accept，主動取件逐筆呼叫同一函式。DMZ 為獨立 Go 模組，依 OpenAPI 自行驗證，不匯入 Collie internal。

```go
func Accept(ctx context.Context, sync intake.Sync, adapter native.Adapter, eventID string, hint native.Hint) (intake.Result, error)
func Pull(ctx context.Context, sync intake.Sync, adapter native.Adapter, client *http.Client, baseURL string) error
```

- 只收 TLS，限制大小、拒絕重複 JSON 鍵及重複驗證標頭。驗原始位元組、路由、供應者、站台與專案後才受理。直接入口以 Accept 提交後回 202。DMZ 僅存去敏提示及摘要，持久化後回 202，不進內網、不讀來源、不派工。同綁定 eventId 同內容回原收據，異內容 409。
- Pull 只用預設可信端點與授權該綁定的服務 Bearer，禁跨站轉送。先驗 delivery 外層、provider 與 NativeHint，拒絕未知欄位。Accept 依 webhook 驗權，呼叫 Resolve、intake.Notification(raw, sync.Binding)，核對事件與物件 ID，再呼叫 sync.Receive(ctx, intake.Push, change, authorized)。失聯以同一 change 查 sync.Lookup，pgx.ErrNoRows 才重試。不得接受外部 authorized。
- 只用已提交 Result.Receipt 當 receiptId。逐件 ACK 綁定消費者、綁定、deliveryId、leaseToken 與 Idempotency-Key。先驗權再查同鍵收據，異內容 409。首次確認同交易以資料庫時鐘驗租約，等於到期或輪替回 409 lease_lost。遺失回應原鍵重試，重領換 token 與操作鍵、沿用收件收據。
- 只有該綁定維運權可 GET 單件、POST quarantine 或 replay。兩寫入帶單件強 ETag 與操作鍵，缺版本 428、過期 412。無有效租約且未確認、未到期者才可隔離，隔離件停止派送。人工複核後僅未到期隔離件可回 pending，保留原 ID、內容與期限，下次領取換租約。非法狀態 409。限流、暫時失敗依 Retry-After 或退避重試，錯誤不得帶原文。

## 待整合

T10 的 admits 遇原生 query 一律拒收新單，Sync.Pull 僅替 Airedale 自動觸發，Store.Deliver 僅處理留言。不得移除篩選或繞過收據。原生查詢證明、輪詢授權與游標提交、欄位及轉換回寫、管理 API 儲存與 Receiver 隔離持久化仍需整合。現有 Receiver V1 僅有 pending、leased、acked。V11、V12 及實機尚未驗收。

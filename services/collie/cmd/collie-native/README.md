# R5 原生來源工作程序

從 services/collie 執行。每個程序只處理一個工作區。先用 Collie V1 完成建庫、管理端連線授權、來源綁定及外部帳號驗證。啟動會驗 db/manifest.json，可用 DB_MANIFEST 指定路徑。請先備妥下列環境變數。

- DATABASE_URL 使用 collie_app。COLLIE_ORG_ID、COLLIE_WORKSPACE_ID、COLLIE_WORKER_USER 均為 UUID。工作帳號必須有 developer 或人員 admin 權限。
- COLLIE_NATIVE_CONFIG 指向可信 JSON 陣列。設定、證據、金鑰均使用受保護目錄及 0600 一般檔案。每次取用重新讀取金鑰與證據。設定或 writer_epoch 變更後更新設定並重啟。
- 只要有 direct 就要提供 COLLIE_NATIVE_ADDR、TLS_CERT、TLS_KEY，將管理端公告的 /webhooks/{provider}/{binding} 導至此 TLS 入口。全為 receiver 或 poll 時不監聽。使用系統信任根，不跟隨重新導向。

```sh
unset GOROOT
go run ./cmd/collie-native
```

## 逐綁定設定

以下為欄位示意，角括號須替換。Binding、Grant、Connection、SecretRef、VerifySecretRef 對應綁定、授權、連線、連線 secret_id 及 webhook_secret_id。對照管理端 COLLIE_NATIVE_GRANTS 配置。每次驗權重新比對資料庫，不能用通知指定站台或帳號。

```json
[{
  "Binding":"<binding UUID>", "Grant":"<grant UUID>", "Connection":"<connection UUID>",
  "Instance":"<instance_key>", "Epoch":1, "SecretRef":"<API secret UUID>",
  "Provider":"gitlab", "Deployment":"gitlab_self_managed",
  "Endpoint":"https://gitlab.invalid", "Project":"7",
  "Mode":"hybrid", "Ingress":"direct", "VerifySecretRef":"<webhook secret UUID>",
  "VerifyFile":"/run/native/hook", "EvidenceFile":"/run/native/evidence.json",
  "ServiceActor":"9",
  "Delegates":{
    "9":{"User":"<worker UUID>","CredentialFile":"/run/native/api"},
    "8":{"User":"<staff UUID>","CredentialFile":"/run/native/staff"}
  }
}]
```

- gitlab_com 固定官方站台。GitLab 使用數字專案及帳號 ID，憑證檔放 PRIVATE-TOKEN。jira 使用 jira_cloud 或 jira_data_center，憑證檔放完整 Authorization 值，另填 ProbeIssue 數字字串及 DoneStatuses 結案狀態 ID 字串陣列。
- Mode 對應資料庫 hybrid、webhook、poll。poll 對應 API 的 api，省略 Ingress 及通知設定。receiver 保留 VerifySecretRef，把 VerifyFile 換成 ReceiverOrigin 與 PullFile，分別為 HTTPS origin 及該綁定的服務 Bearer 值，不含前綴。通知密鑰只交給 DMZ。每次取件及 ACK 都重驗權限。
- 每個工作區同一供應商的所有綁定和可留言人員須配置於同一組程序。Queue 依供應商取件，缺少委派可能耗盡重試。ServiceActor 對應工作帳號。每個委派須與 DB 及來源本人一致。服務帳號回聲、未驗證或失權編輯者不觸發分析。同步用 WithPoll 和 Due，沿用綁定間隔、游標與匯入規則。匯入收據須屬於工作帳號。
- 每分鐘 Probe，source_cursors 的 native:probe 保存逐綁定可用層級或錯誤，connections.health 顯示該連線最後一次探測，共用連線未彙總。授權已撤銷時不再更新。健康不代表同步成功，也不授予寫入權。

## 外部證據與限制

EvidenceFile 由可信審核流程逐綁定供應，格式如下。不得從通知自動產生核准。GitLab 新增事件用 API 重讀作者，其他異動需可信編輯紀錄。鍵依序為綁定、工單 ID、留言 ID（可空）、異動種類、UTC RFC3339Nano 修訂。缺證時拒收並停在該頁。Approved 以操作 UUID 對應已核准公開留言原文 UTF-8 的小寫 SHA-256 十六進位，須在取件前備妥。缺證或內容不符會阻擋送出，可能使收據失敗。

```json
{"Editors":{"<binding UUID>/101//ticket.updated/2026-01-01T00:00:00Z":"8"},
 "Approved":{"<operation UUID>":"<digest>"}}
```

## 單次回寫

常駐程序只處理公開留言及其對帳。欄位與狀態由維運人員一次執行一筆，使用綁定的 ServiceActor 與已驗證的工作帳號，沿用既有回聲排除。此入口不接 AI 工作租約、附件、內部討論或機密資料。禁止將程式碼、敏感日誌及未核准內容放進請求。

1. 確認 grant 與綁定都有 read、update。管理端 permissions 和可信 capabilities 均須列出該欄位或轉換。update 只開指定欄位，transition 另開指定轉換。每次仍向來源查證身分、原單、版本與權限。Jira 另查 editmeta 或可用轉換，GitLab 另查專案角色及封存狀態。
2. 依當前工單製作 0600 UTF-8 JSON 檔，最大 64 KiB。Operation 用新 UUIDv7。TicketVersion 取 tickets.row_version，InputID、SourceRevision 取該單 current_revision 對應的 ticket_versions.id、source_revision。ExternalID 用原單穩定 ID。Epoch 取綁定 writer_epoch。
3. 由獨立核准者核對目的地、工單、身分、版本及完整公開內容，執行 `shasum -a 256 "$request"`。將原檔含換行的十六進位小寫摘要加入既有 EvidenceFile 的 `"Writes":{"<Operation>":"<sha256>"}`，保留 Editors 和 Approved。請求者不得自行修改核准檔。核准後修改任何位元組都會被拒絕。
4. 沿用上方環境，執行 `go run ./cmd/collie-native write "$request"`。此模式不啟動監聽、輪詢或留言派送。

```json
{
  "Operation":"<UUIDv7>", "Workspace":"<workspace UUID>", "User":"<worker UUID>",
  "Binding":"<binding UUID>", "Actor":"9", "Epoch":1,
  "Ticket":"<ticket UUID>", "ExternalID":"101", "TicketVersion":1,
  "InputID":"<version UUID>", "SourceRevision":"2026-01-01T00:00:00Z",
  "Field":"title", "Value":"公開摘要"
}
```

| 來源 | Field 與 Value | 轉換時移除 Field、Value，改填 Transition |
| --- | --- | --- |
| Jira Cloud、Data Center | 例如 summary 與 JSON 字串，其他欄位依來源 set 格式 | 例如字串 "7"，須在當前可用清單 |
| GitLab.com、Self-Managed | title、description 或 labels，值為字串，標籤以逗號分隔。拒絕快速指令 | "close"。已結案不以此入口重開 |

接手、暫停、結案、撤權、過期均停止派送。最後驗權與來源寫入跨系統，無法原子化。送出前提交 V1 operation_receipts，按 Operation 查 id。成功為 recorded，Jira external_ref 為原單 ID，GitLab 為回應的更新時間。相同請求重跑只查收據，同原版不得換鍵再送。下一次異動須先同步新版本並重新核准。

若失聯或程序中斷，reconciling 會封鎖該單後續回寫。請以原鍵查收據，核對來源異動歷史、身分和版本，交由授權維運人員對帳。無法證實時保留現場，禁止刪收據或重發。此入口不自動解除待對帳狀態。

## 本機驗證

```sh
unset GOROOT
GOPROXY=off go test ./cmd/collie-native ./internal/source/worker ./internal/source/receiver -skip Fresh
GOPROXY=off go test ./internal/integration/jira ./internal/integration/gitlab
sh internal/source/worker/test-fresh.sh
```

最後一項需本機 Docker 已有 postgres:16.11-alpine、flyway/flyway:13.13.0，另需 openssl。使用全新 tmpfs、隨機回環埠及合成 GitLab／DMZ transport，並以回環 TLS 模擬 Jira Data Center 與 GitLab Self-Managed 回寫。撤權後以回環 TLS 啟動執行檔。成功停止本次測試庫，失敗保留現場。四部署的 Adapter 測試與工作程序整合測試分開，均無真站證據。

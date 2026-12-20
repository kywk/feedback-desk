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

本程序只接公開純文字留言與不明結果對帳。未接欄位／狀態操作收據、機密工單、附件、證據供應器及 AI 執行。外部寫入與本機交易無法原子化。管理端能力上限與即時探測都須允許留言。

## 本機驗證

```sh
unset GOROOT
GOPROXY=off go test ./cmd/collie-native ./internal/source/worker ./internal/source/receiver -skip Fresh
GOPROXY=off go test ./internal/integration/jira ./internal/integration/gitlab
sh internal/source/worker/test-fresh.sh
```

最後一項需本機 Docker 已有 postgres:16.11-alpine、flyway/flyway:13.13.0，另需 openssl。使用全新 tmpfs、隨機回環埠及合成 GitLab／DMZ transport。撤權後以回環 TLS 啟動執行檔。成功停止本次測試庫，失敗保留現場。四部署的 Adapter 測試與工作程序整合測試分開，均無真站證據。

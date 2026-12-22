# Corgi 消費端接入

[R13 設計](../architecture/ai-integration.md) · [ADR 0020](../adr/0020-external-a2a-corgi-sdk.md) · [驗收](../tracking/acceptance-r13.md)

目標契約依本機 Corgi `5fd9834fd63ffe2bcfe45e7a7b9da382954687a1`。開工重新比對該庫 sdks/go、docs/guides/consumer-registration.md、consumer-integration.md、subproject-consumer.md 及 contracts/a2a.md。R13 第二波已移除自製 Client，依 [SDK 版本](../../contracts/agents/R13.md)改用 `872434964e2efabc7c05486f423a22094f1c5d24`。受信的 GetTask 停止證據另需[獨立觀測與對帳](../../services/collie/cmd/collie-worker/README.md)，不支援或缺證時留待查核。

| 步驟 | SDK 與必要核對 |
| --- | --- |
| 建立連線 | NewClient 使用可信 Gateway 基址，保留部署前綴，不重複加 /v1。管理員預先核發 Bearer 憑證，沒有消費端自助註冊或專用握手呼叫 |
| 佈建 | ListSubprojects、CreateSubproject、GetSubproject。使用 /v1/projects/{parent}/subprojects、externalProjectId、name 及 Idempotency-Key。移除 /children 與 externalId 假設 |
| 探索 | ListAgents 處理分頁與 304，GetAgent 核對 alias、正式專案、available 與 cardUrl。由消費端另驗卡片簽章及受信介面。新發現的目標不自動取得角色 |
| 委派 | SendMessage 使用 A2A 1.0、唯一 messageId、ROLE_USER 與單一 data Part，承載[角色輸入](../../contracts/agents/input.schema.json)。確認所選目標支援業務契約。保存 task.id 和 contextId |
| 復原 | 已知 ID 用 GetTask，取消用 CancelTask。遺失 ID 時依 SupportsRecovery、GetTaskByMessageID 查回同一 messageId。未支援、查無或拒權均不得視為未送達 |
| 收據 | FetchJWKS 由可信來源取得金鑰，按 SDK ReceiptURI 取 metadata 中的收據，交 VerifyReceipt 核對 task ID、簽章及原始輸出。禁止拿重新序列化的 JSON 代替原始位元組 |
| 停止 | 取消回應、Task 終態、上游停止及資源回收分開留證。缺任一必要證據維持待確認。查回任務與釋放節點不互相替代 |

## 版本與跨庫變更

1. R13-01 記錄兩庫完整 SHA、SDK 模組路徑、來源、校驗值及鎖定方式。先確認可取得的發布模組。若未發布，採符合來源授權的固定版本工作區模組或可重現封裝，記錄來源與更新方式。禁止絕對路徑、浮動分支及另寫一份 SDK。以不含 Corgi 相鄰目錄的乾淨建置驗證。
2. R13-02 先用實際 SDK 回應測試原始成果位元組能否保留、卡片驗證、子案權限、查回和停止證據。若 SDK 僅回解碼物件而無法驗原件，先補保留原件的通用 API。若 Gateway 無法提供停止與回收證據，須能核對任務、嘗試、執行節點及時間，兩者各自具有可信狀態或可驗證參照。不得杜撰既有端點或以成功取消補值。
3. 需改 Corgi 時先在該庫核對規則，建立獨立變更紀錄、最小失敗案例、公開契約和回歸。通用擴充維持原 SDK 使用情境，跨語言影響列明。整合時重新固定版本，記錄兩庫受測組合。保留既有未結任務的查核資料，切換前排空或人工隔離，未知結果禁止新舊雙送。

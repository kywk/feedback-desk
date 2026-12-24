# Corgi 消費端接入

[R13 設計](../architecture/ai-integration.md) · [ADR 0020](../adr/0020-external-a2a-corgi-sdk.md) · [驗收](../tracking/acceptance-r13.md)

[Rudy 導入紀錄](../tracking/devlog/rudy.md) 的本機 Gateway 固定 df0f1632，正式 SDK 固定 v0.1.0，Rudy 固定 v0.2.0。子案查找與建立使用 Rudy，目錄與正式派工沿用 SDK，候選入口已通過本機驗收，待使用者決定切換。實站版本未確認。停止證據及回條的執行者欄位為 agentId，舊 nodeId 無效。Collie 本地獨立觀測的 NodeID 欄位維持原名。只有 [R13 跨庫測試](../../tests/e2e/v1/r13/README.md) 呼叫 Corgi 管理 API 來準備合成 Agent 與雙人覆核。受信的 GetTask 停止證據另需[獨立觀測與對帳](../../services/collie/cmd/collie-worker/README.md)，不支援或缺證時留待查核。

| 步驟 | SDK 與必要核對 |
| --- | --- |
| 建立連線 | NewClient 使用可信 Gateway 基址，保留部署前綴，不重複加 /v1。管理員預先核發 Bearer 憑證，沒有消費端自助註冊或專用握手呼叫 |
| 佈建 | Rudy EnsureSubproject 查找或建立，官方 SDK GetSubproject 另驗存取權與狀態。使用 /v1/projects/{parent}/subprojects、externalProjectId、name 及 Idempotency-Key。移除 /children 與 externalId 假設 |
| 探索 | ListAgents 處理分頁與 304。即使清單未變，仍以 GetAgent 核對 alias、正式專案、status 與 cardUrl。只選 `available`，遇到 `paused` 保留別名，下次同步或派工前重新探索。另驗卡片簽章及受信介面，新目標不自動取得角色 |
| 委派 | SendMessage 使用 A2A 1.0、唯一 messageId、ROLE_USER 與單一 data Part，承載[角色輸入](../../contracts/agents/input.schema.json)。確認所選目標支援業務契約。保存 task.id 和 contextId |
| 復原 | 已知 ID 用 GetTask，取消用 CancelTask。遺失 ID 時依 SupportsRecovery、GetTaskByMessageID 查回同一 messageId。未支援、查無或拒權均不得視為未送達 |
| 收據 | FetchJWKS 由可信來源取得金鑰，按 SDK ReceiptURI 取 metadata 中的收據，交 VerifyReceipt 核對 task ID、簽章及原始輸出。禁止拿重新序列化的 JSON 代替原始位元組 |
| 停止 | 取消回應、Task 終態、上游停止及資源回收分開留證。缺任一必要證據維持待確認。查回任務與釋放節點不互相替代 |

## 預算拒絕與對帳

有標價的 Outbound Agent 若缺適用預算、同範圍幣別衝突或超過 `hard` 額度，Gateway 會拒絕任務。`shadow` 只觀察。A2A 內部錯誤沒有預算專屬原因碼。先依原 `messageId` 查回，即使查到 `TASK_STATE_REJECTED` 也不能推斷原因。Collie 保留待對帳狀態，不自動重送或切換備援。請管理員查明拒絕原因與額度，完成對帳並重新授權後，才以新嘗試的 `messageId` 送件。

## 切換至重建後的 Gateway

1. 維運與工作區管理員約定停止派工與恢復時間。切換前排空在途任務，完成停止、回收、收據及費用對帳。新庫無法查回舊任務，有未結項目時先暫緩切換。
2. Corgi 維運端另行準備新庫。重新核發消費端 API Key 和上游 Agent 憑證，核對 Workspace、母子 Project、Agent ID 與授權。若另有 Webhook 訂閱，須重建訂閱並更新簽章金鑰。Collie 沒有接收 Corgi Webhook。
3. 更新 Collie 連線與提供者版本，核對受信公鑰。以新的私有日誌目錄及子案綁定啟用，保留舊紀錄供稽核。舊 `taskId`、目錄快取與 ETag 不可帶入新環境。重新探索可用目標並核對角色與權限。
4. 開放送件前在 Corgi 重設任務與成本預算。任務預算 `limitMicros`、`settledMicros`、`reservedMicros` 都是幣別一單位的百萬分之一，以十進位字串表示。100 美元為 `"100000000"`。核對原始單位再設定，新臺幣須先辨明元或分。Collie 的角色預算與 `remainingCost` 不寫入 Corgi 任務預算。

## 版本與跨庫變更

1. R13-01 記錄兩庫完整 SHA、SDK 模組路徑、來源、校驗值及鎖定方式。先確認可取得的發布模組。若未發布，採符合來源授權的固定版本工作區模組或可重現封裝，記錄來源與更新方式。禁止絕對路徑、浮動分支及另寫一份 SDK。以不含 Corgi 相鄰目錄的乾淨建置驗證。
2. R13-02 先用實際 SDK 回應測試原始成果位元組能否保留、卡片驗證、子案權限、查回和停止證據。若 SDK 僅回解碼物件而無法驗原件，先補保留原件的通用 API。若 Gateway 無法提供停止與回收證據，須能核對任務、嘗試、執行節點及時間，兩者各自具有可信狀態或可驗證參照。不得杜撰既有端點或以成功取消補值。
3. 需改 Corgi 時先在該庫核對規則，建立獨立變更紀錄、最小失敗案例、公開契約和回歸。通用擴充維持原 SDK 使用情境，跨語言影響列明。整合時重新固定版本，記錄兩庫受測組合。保留既有未結任務的查核資料，切換前排空或人工隔離，未知結果禁止新舊雙送。

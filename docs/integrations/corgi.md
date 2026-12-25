# Corgi 消費端接入

[R13 設計](../architecture/ai-integration.md) · [ADR 0020](../adr/0020-external-a2a-corgi-sdk.md) · [驗收](../tracking/acceptance-r13.md)

[Rudy 導入紀錄](../tracking/devlog/rudy.md) 的本機 Gateway 固定 df0f1632，官方 SDK 固定 v0.1.0，Rudy 固定 v0.2.0。子案查找與建立、目錄及正式新派工預設使用 Rudy。既有任務依原送件紀錄查回。部署設定、在途盤點及原入口回退見 [SIT 手冊](../deployment/rudy-sit.md)。實站版本未確認。停止證據及回條的執行者欄位為 agentId，舊 nodeId 無效。Collie 本地獨立觀測的 NodeID 欄位維持原名。只有 [R13 跨庫測試](../../tests/e2e/v1/r13/README.md) 呼叫 Corgi 管理 API 來準備合成 Agent 與雙人覆核。受信的 GetTask 停止證據另需[獨立觀測與對帳](../../services/collie/cmd/collie-worker/README.md)，不支援或缺證時留待查核。

| 步驟 | SDK 與必要核對 |
| --- | --- |
| 建立連線 | NewClient 使用可信 Gateway 基址，保留部署前綴，不重複加 /v1。管理員預先核發 Bearer 憑證，沒有消費端自助註冊或專用握手呼叫 |
| 佈建 | Rudy EnsureSubproject 查找或建立，官方 SDK GetSubproject 另驗存取權與狀態。使用 /v1/projects/{parent}/subprojects、externalProjectId、name 及 Idempotency-Key。移除 /children 與 externalId 假設 |
| 探索 | Rudy Discover 列出別名。可用目標以 Resolve 與 SDK GetAgent 核對 alias、正式專案、status 與 cardUrl。只選 `available`，遇到 `paused` 保留別名，下次同步或派工前重新探索。另驗卡片簽章及受信介面，新目標不自動取得角色 |
| 委派 | Rudy Send 使用 A2A 1.0、唯一 messageId、ROLE_USER 與單一 data Part，承載[角色輸入](../../contracts/agents/input.schema.json)。確認所選目標支援業務契約。保存 task.id 和 contextId |
| 復原 | 已知 ID 用 Get，取消用 Cancel。遺失 ID 時以 Recover 查回同一 messageId。舊意圖沿用 SDK 查回與取消。未支援、查無或拒權均不得視為未送達 |
| 收據 | FetchJWKS 由可信來源取得金鑰，按 SDK ReceiptURI 取 metadata 中的收據，交 VerifyReceipt 核對 task ID、簽章及原始輸出。禁止拿重新序列化的 JSON 代替原始位元組 |
| 停止 | 取消回應、Task 終態、上游停止及資源回收分開留證。缺任一必要證據維持待確認。查回任務與釋放節點不互相替代 |

## 未受理與對帳

Collie 控管工單預算。Rudy 和 Corgi 不管理預算，不能由拒絕狀態推定額度不足。明確 rejected、not_sent 依原意圖和送件結果驗證後才可結案。任務已取得遠端 ID、證據矛盾或受理不明時只查回，不重送或自動換備援。

下列重建步驟只適用於更換 Gateway 資料庫。單純切換派工入口須保留原綁定、私有目錄及所有在途證據。

## 切換至重建後的 Gateway

1. 維運與工作區管理員約定停止派工與恢復時間。切換前排空在途任務，完成停止、回收、收據及費用對帳。新庫無法查回舊任務，有未結項目時先暫緩切換。
2. Corgi 維運端另行準備新庫。重新核發消費端 API Key 和上游 Agent 憑證，核對 Workspace、母子 Project、Agent ID 與授權。若另有 Webhook 訂閱，須重建訂閱並更新簽章金鑰。Collie 沒有接收 Corgi Webhook。
3. 更新 Collie 連線與提供者版本，核對受信公鑰。以新的私有日誌目錄及子案綁定啟用，保留舊紀錄供稽核。舊 `taskId`、目錄快取與 ETag 不可帶入新環境。重新探索可用目標並核對角色與權限。
4. 開放送件前核對 Collie 的工單預算與代管模型別名限制，另驗讀取、取消及恢復能力。

## 版本與跨庫變更

1. R13-01 記錄兩庫完整 SHA、SDK 模組路徑、來源、校驗值及鎖定方式。先確認可取得的發布模組。若未發布，採符合來源授權的固定版本工作區模組或可重現封裝，記錄來源與更新方式。禁止絕對路徑、浮動分支及另寫一份 SDK。以不含 Corgi 相鄰目錄的乾淨建置驗證。
2. R13-02 先用實際 SDK 回應測試原始成果位元組能否保留、卡片驗證、子案權限、查回和停止證據。若 SDK 僅回解碼物件而無法驗原件，先補保留原件的通用 API。若 Gateway 無法提供停止與回收證據，須能核對任務、嘗試、執行節點及時間，兩者各自具有可信狀態或可驗證參照。不得杜撰既有端點或以成功取消補值。
3. 需改 Corgi 時先在該庫核對規則，建立獨立變更紀錄、最小失敗案例、公開契約和回歸。通用擴充維持原 SDK 使用情境，跨語言影響列明。整合時重新固定版本，記錄兩庫受測組合。保留既有未結任務的查核資料，切換前排空或人工隔離，未知結果禁止新舊雙送。

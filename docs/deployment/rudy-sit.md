# Collie 的 Rudy 派工切換與回退

適用於同一座 Corgi Gateway、同一資料庫及既有母子案綁定。只更換 Collie 的目錄及新派工入口。外部 A2A、諮詢、MCP、代管模型維持原設定。若 Gateway 要換庫，先依[重建程序](../integrations/corgi.md)完整排空，另排維護窗口。

## SIT 部署前檢查

每個組織、工作區分開留存時間、版號、去識別統計、核對人與結論。缺少可用的原綁定、查回權限或對帳負責者時暫停切換。

- [ ] 記錄實站 Airedale、Collie 各服務、Corgi Gateway 與執行端的版本、映像摘要和預定套件版本。核對發行清單與 Go 模組。開發驗收組合為 Go 1.27.5、Rudy v0.2.0、Corgi Go SDK v0.1.0、隔離 Gateway df0f1632。實站須另驗卡片簽章、訊息查回、時間戳、回條與停止證據中的 agentId。只有 nodeId 不合格。
- [ ] 依下節統計在途數量，盤點各提供者版本、角色、試跑、已送未回、待停及未回收筆數，對應負責者及原始日誌。保存原套件、私有設定與一致的資料庫及日誌備份。確認能讀舊證據，禁止改寫或以空目錄取代。
- [ ] 核對 HTTPS 端點、允許清單、單一核准 IP、TLS 憑證、受信公鑰、連線及授權版本。排除 CGNAT（100.64.0.0/10）等封鎖網段。核對正式子案、發布版本、角色、能力、輸入 Schema 摘要及恢復能力。逐項驗證 invoke、read、cancel 與工作區和來源授權。保留未結任務需要的舊版本與權限。
- [ ] 依[管理設定](../../services/collie/internal/agentadmin/README.md)核對試跑管理員、原工作階段及排程身分。核對各 Worker 的恢復身分、獨立停止觀測與副作用、子任務對帳來源。各程序需能讀回同一版私有持久日誌，支援檔案鎖、硬連結及同步。目錄 0700，私檔 0600。禁止輸出金鑰、原件或展開的環境。
- [ ] 從受管設定逐項列出 PM、RD、各自 Alternatives、試跑及其他啟用角色的實際模型別名。核對模型協定、輸入上界、輸出上限、推理設定、單價、幣別及額度。另核對 Corgi 的 Agent 別名，勿混用。工單預算由 Collie 控管，模型限制依 LLM Gateway 的核准設定。Rudy 和 Corgi 均不管理預算。缺計量先對帳，不把未知用量當成零。

## 在途盤點及排空

先暫停新收件、送件、試跑與備援，保留查回和收尾身分。使用有列級權限的唯讀交易，綁定已授權的組織及工作區參數。先確認範圍內可見已知紀錄，避免誤把不可見當作零筆。

```sql
SELECT role, state, count(*) AS open_tasks
FROM agent_tasks
WHERE organization_id = $1 AND workspace_id = $2
  AND state NOT IN ('completed', 'failed', 'cancelled')
GROUP BY role, state;

SELECT state, trial, count(*) AS open_attempts,
       count(external_ref) AS with_remote_id,
       count(*) FILTER (WHERE lease_until <= now()) AS expired
FROM agent_attempts
WHERE organization_id = $1 AND workspace_id = $2 AND ended_at IS NULL
GROUP BY state, trial;
```

再比對工作佇列、操作收據、派工快照與私有送件意圖，逐筆確認任務、嘗試、授權版本、遠端 ID 和停止、回收、用量證據。兩項統計涵蓋所有來源，分開標記 Corgi。沒有遠端 ID 仍可能已送達。正常在途可由本版沿用原紀錄收尾。無法確定對應者先隔離並交管理員查核。完整排空須重查上述統計，確認受影響的未結項目全為零，另確認沒有孤立意圖、待寫回或仍在執行的舊程序。

| 對帳負責者 | 操作與限制 |
| --- | --- |
| 分析 Worker | 啟動與領件間執行 Reconcile，依原租約處理待查與清理。過期結果禁止採用 |
| 修復及審查 | 由維運依原計畫執行 collie-repair 的復原流程（COLLIE_REPAIR_MODE=recover），逐案核查審查及交付紀錄。須安排執行，沒有全站自動掃描 |
| QA | 驗證流程使用獨立授權的服務身分 Reconcile 或清理。送件權不能代替查件權 |
| Corgi 試跑 | collie-management 有 Trial、PublicKey、Publications 及具管理權的 ScheduleUser 時，每兩秒查最多 16 筆已記錄、待對帳的執行試跑。每輪最多五秒，仍受原工作階段及原 18 秒期限限制。過期、撤權、程序中斷未留齊紀錄或無排程時交管理員查核，不重送或延長授權 |

只有意圖、原嘗試及本機結果相符，且沒有遠端任務或 Handle 的明確 rejected 或 not_sent，才可核實為 unaccepted，結束該嘗試並標為失敗。這項證據不能證明停止、回收、用量或允許備援。其他不明結果只查原 taskId，缺 ID 用原 messageId 查回。查無、失權、回覆遺失或日誌不全均保留待核。取消只有確知未送出才能再次要求，程序中斷留下的保留記號不可手動刪除。需另以 Get、獨立停止與釋放證據確認回收。

## 部署與放行

1. 由部署人員依核准的[部署程序](operations.md)驗證同版發行包與資料庫指紋。停止舊寫入程序，保留原卷、日誌、授權版本和綁定。驗庫失敗保留現場。不得以重新安裝、重建子案或清庫完成切換。
2. 在 collie-management、collie-worker、collie-repair 的受控環境一致指定 `COLLIE_CORGI_DISPATCH=rudy`。本版未設定時預設 rudy。使用 [V1 renderer](../../deploy/v1/RENDER.md) 時修改各自的 `private/env/{service}.env`，重新產生設定並重建對應服務。只核對入口值與映像摘要。不可混跑舊寫入程序。
3. 檢查管理端 /readyz、Worker 啟動及復原日誌。先唯讀探索與同步，核對子案、可用目標及授權。確認舊在途案件按原路徑查回，送件計數不增加。確認對帳程序可以取得原日誌。
4. 在核准的隔離範圍只開合成試跑與合成工作。驗正常派工一次、回覆遺失後只查回、Get 後失權不採用、取消直到獨立確認停止與釋放才結案。確認證據可重驗、待核數未異常增加，再逐來源開放。任何重送、授權異常、原件缺漏或未結數持續增加均停收查核。

## 回退

1. 停止新送件與備援，重做盤點。保留**本版**所有讀取與復原程序。將上列三個服務一致改成 `COLLIE_CORGI_DISPATCH=legacy`，重新產生設定、重建程序並核對。移除設定會回到 Rudy。
2. 先唯讀驗證，再以核准的合成樣本確認新派工走原 SDK。舊平面意圖繼續交原 SDK，新 JSON 意圖仍交 Rudy 查回與取消。保留雙格式證據與同一私有目錄。禁止改寫意圖、複製新嘗試、跨入口重送或以取消回覆判定成功。
3. 若需換回不認識 JSON 意圖的舊執行檔，保持停收並以本版完整排空。任何未結、待停、缺證或無法核對項目均阻止降版。另驗舊套件與資料庫及 Gateway 相容，依同版復原規則處理，保留本版讀取工具供稽核。無法滿足時維持本版 legacy。

## 授權時間差

Rudy v0.2.0 的每次 HTTP 請求都建立連線。Collie 在 Send 的每次 GetConn 重驗，使用未掛此追蹤的上下文驗權，失敗或逾時以 WithCancelCause 保留原因並取消。最後一次通過後到撥號、TLS、寫出之間仍可能撤權，與原入口同樣無法原子保證。送後不得假定未送達。採用前在 Get 後再驗權並於交易內驗證證據。升級須重跑 TestRevokeAfterEachRudyRequest、TestDispatchRollbackAndGrant 及隔離 Gateway 驗收，確認三次內部查詢後各撤權均零 POST、not_sent 可結案，正常一次 POST。

# 部署驗證

API 在同一交易鎖定原單與工單，核對工作階段、來源、最新方案與全單最新輪次，處理 If-Match 與操作收據。Scope.RepositoryIDs 依 deploy_order 排列。Record 與 Gate 透過 delivery.Load 重驗工程鏈，再以 Git 唯讀權限重建每庫的交付意圖並查證 MR、環境與部署。每次 inspect 都開新輪，即使版本相同仍要重新實測。邀驗時傳入該輪完整的 deploymentDigest 作為 version，另帶通過的 evidenceDigest。

## 可信收據

設定 AIREDALE_VERIFICATION_ROOT 為受保護、無符號連結的正規絕對目錄。目錄屬執行帳號，權限 0700。可信節點在 inspect 之後核對已部署的完整目標、實測涵蓋範圍、執行者與產物，原子發布一份 0400、同帳號、單一連結、最多 65536 位元組的 JSON。檔名為 deploymentDigest 去除 sha256: 前綴後加 .json。每輪一檔，保留原始收據與對應產物。限制同帳號寫入者與上層目錄權限，禁止將模型、前端或一般使用者提供的檔案直接放入。缺檔或無法核實時停止邀驗。

- 人工收據包含 mode（manual）、actorId（登錄者的 workspace_members.id）、deploymentDigest、executedAt（實測 UTC 時間，RFC3339 結尾 Z）、coverage（不重複的去敏案例識別陣列）、proofId、result（passed、failed 或 inconclusive）及 artifactDigest（sha256: 加 64 位小寫十六進位）。API 的 manual 五個欄位必須與收據逐項相符。
- 工作區配置 Whippet 授權後只能匯入 Whippet 收據。需要唯一有效且符合環境的授權，resource_ref 為環境 UUID，actions 包含 read 和 invoke。撤權或設定衝突時停止。收據 mode 改為 whippet，增加 runId、testVersion、qaId，result 取 QA 對本輪實測的判定。上述識別碼均用 UUIDv7。可信節點負責綁定已發布測試、Run、QA 與產物，本模組不發起或重送遠端測試。

資料庫只追加快照，工作區內 proofId 和 Whippet runId 不得重用。失敗或結果不明仍留證，下一次實測前需重新 inspect。Gate 會回讀收據並比對已保存的摘要，原始產物由可信節點管理。

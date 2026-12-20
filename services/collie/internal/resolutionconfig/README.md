# T22／T23 管理程序

HTTP 與命令共用 FromEnv。未設下列三項時保留人工與 handoff。環境已指定 Whippet grant 卻缺少接線或觀測時拒絕驗證。部分設定錯誤會阻止啟動。

- COLLIE_RESOLUTION_DIR 是獨立審核端原子更新的本機私有目錄，絕對路徑，目錄 0700、檔案 0600，管理程序唯讀。禁止使用上傳區、儲存庫或網路掛載。
- COLLIE_RESOLUTION_VERIFY_KEY 是專用 Ed25519 公鑰的標準 Base64。簽署端須先獨立驗證來源、授權、資料分類、外送目的地、憑證及各項證據。不可依管理 API 請求或操作收據直接核發。
- COLLIE_WHIPPET_ORIGIN 選填，限部署核准的 HTTPS origin，無尾斜線。沿用 COLLIE_DEPLOYMENT_SOURCES。部署端限制出口至此主機。未設 origin 時仍可單獨核准再次分析。

## 觀測契約

以 Go json.Marshal 編碼，H 為 sha256: 加 SHA-256 小寫十六進位。Key 為 H([用途, [依序參數]])，檔名取 Key 去前綴再加 .signed。內容是 64 位元組 Ed25519 簽章接 envelope[T] 的原始 JSON，簽章涵蓋完整 JSON，總長至多 1 MiB。ObservedAt 為實際觀測時間，ExpiresAt 取所有授權與觀測最早期限，最長一分鐘。不可續用舊觀測。精確欄位順序依本包 Go 型別。s 為 platform.Scope，u 為 verification.Subject。

| 用途 | 依序參數 | Value 與核發條件 |
| --- | --- | --- |
| whippet | s, u, resolutionauto.Request | permit。每個動作分開簽署，含原操作、外部工作區與環境、當前測試版本、Run、attempt 及逐項可讀產物。先持久保存原操作綁定，後續不得換綁。僅遠端動作帶短效 Token。published 免部署及租約。回收另核服務權限。 |
| qa | s, u, verification.QAKey(u,runs) | assignment。由排程端提供已持有的 verification 租約及政策額度，ProofTTL 單位為奈秒。限核准的 MCP／Bridge 主動領件，僅允許文字。Revision 固定授權與憑證版本。Cleanup 僅供已封鎖工作。 |
| recover | 服務 s, 原工程師 s, u, 同上 QA 鍵, 原 assignment | 服務身分的 sourcePin 字串。僅准同組織、同工作區的 COLLIE_WORKER_USER 查回指定工作，須有有效 service 與 developer 權限。 |
| receipt | s, u, 同上 QA 鍵, Task, Attempt, Currency, Proof | authority.Receipt。先查證原提供者、原始結果、用量與費用。Result 須依 PostgreSQL jsonb 讀回的欄位順序以 Go json.Marshal 編碼。 |
| analyze | s, cases.Comparison | analysisGrant。NewVersionID 由交易內產生，簽署時留空，核准確切前後輸入摘要、歷史證據及 PM 路由。 |
| stop | 服務 s, u, 驗證收據 UUID, 原有序 Runs | true。只准回收原操作。 |

Sources 以單號 UUID 對應 sourcePin，為 H([綁定 UUID, 綁定 row_version, 外部單號, instance_key, input_digest, source_revision, writer_epoch, 外部操作者])。分析的 Source 同此。Repositories 依 deploy_order、目標 UUID 排序，審核端逐路徑核准後附上版本及路徑。Deployments 須為同序的完整收件單證據。各 Version 取對應資料列 row_version。

## 首派與對帳

原工程師通過來源、工作區及逐項產物驗權後，首派以收件單與有序 Runs 建立 QA 鍵。外部 Agent 領件前保留待對帳。重入須由原工程師發起，另備 recover 簽章。服務身分只在獨立交易呼叫 R6 Recover，缺原任務不補派。完成後回到原工程師身分重驗權限，依原嘗試和收據建立證據並核對簽署結果，失敗回滾。

## 回收與限制

先由既有控制流程封鎖工作，再用原組織、工作區與 COLLIE_WORKER_USER 服務身分執行 `collie-management verification-stop <驗證收據 UUID>`。缺原任務、停止證明或觀測時保留待對帳。命令不重派，不建立或續租工作。

審核簽署端、租約排程及外部領件端需另備。管理端以 FromEnv 設定 Analyze，重開時檢查當版輸入、歷史證據和 PM 授權。cmd/collie-worker 啟用分析時，在 Run 前設定 AuthorizeComparison。執行端只載入觀測目錄與驗章公鑰，以 COLLIE_WORKER_USER 的服務身分另驗 analyze 簽章，派工與採納時均須有效。兩項皆未設定時拒絕比較輪，仍可執行一般分析。僅設一項或設定無效時停止啟動。

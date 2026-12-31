# Airedale API

從 services/airedale 執行。先用專用 Flyway 建立空庫 V1，透過受控環境提供 airedale_app 的 DATABASE_URL。預設讀 db/manifest.json，可用 DB_MANIFEST 指定受信任版本。兩個入口都先驗庫。

若 PostgreSQL 實體庫名不同，將 `AIREDALE_DB_CONFIG` 指向唯讀 JSON 檔，例如 `{"database":"support_qa"}`。未設定時預期庫名為 `airedale`。API、dbprobe、airedale-admin 與 dbcheck 都要掛載相同設定。連線字串仍由 `DATABASE_URL` 或維運端的 `AIREDALE_DATABASE_URL` 提供，Flyway 也要指向同一庫。每次驗庫會比對實際連線的庫名，設定檔無法讀取、格式錯誤或庫名不符時拒絕服務。

發行識別與 `dbcheck verify airedale <manifest>` 的參數固定為 `airedale`。沿用原版 V1、manifest、`airedale_app`、`airedale_migrator` 和獨立維運身分。庫名設定不改變權限檢查，也不建立或更名資料庫。

在 `AIREDALE_GATEWAY_CONFIG` 的 Corgi 授權中，`Endpoint` 可使用 HTTPS 根網址或 `/corgi` 前綴，不含 `/v1`。內網服務可為該筆授權設定 `PrivateIP`，只接受單一私有 IP。Rudy 會固定連往該位址，並依原網址驗證 TLS 主機名稱。未提供時沿用預設網路限制。位址異動時須同步更新 API 與對應工作區 Worker 的授權，重啟後重新探索並確認子專案對應。

- `go run ./cmd/airedale bootstrap` 只收標準輸入 JSON。必填 organization、project、slug、keyPrefix、admin。admin 含 login、displayName、password（至少 12 位元組）。可選 publicReporting 與 members 陣列，成員格式同 admin，服務成員只填 displayName 與 service=true。已有帳號或組織即拒絕。只輸出組織、工作區與組織成員 ID，順序為管理員再接 members。
- `go run ./cmd/airedale` 預設監聽 127.0.0.1:8080，可設 AIREDALE_ADDR。GET /readyz 驗庫。外層須保護傳輸及停用憑證和本文記錄。
- `sh internal/api/test.sh [測試名…]` 在斷網容器逐組建立空庫，驗證 API、自動化、資料範圍、來源同步、初判寫入與 AI SDLC。預設清單見 [test.sh](test.sh)。`bench` 改量測 5,000 張工單的清單。成功後移除容器與資料，失敗則保留現場。預設映像為 `postgres:16.16-alpine` 與 `flyway/flyway:13.15.0`，可用 `AIREDALE_TEST_PG`、`AIREDALE_TEST_FLYWAY` 改用已快取的版本，並在證據註明。

依[整併契約](../../../../contracts/unified/README.md)呼叫。寫入帶 Idempotency-Key，更新與刪除帶單筆 GET 的 If-Match。登入 session 有效 12 小時。公開 sessions 每個專案每個直連 IP 每分鐘 20 次，15 分鐘內換取 30 天限單憑證。憑證只回一次。工單清單與四欄看板共用 listTickets，工作項目看板另用 readBoard，登入送單以 resourceId 查詳情。

專案、成員與權杖管理限 session。新增授權時先用組織成員 ID 讀取候選人，再 PUT 並保存回傳的工作區 memberId。初始一般與服務成員皆為 reporter。管理員須先授予服務成員團隊角色，才可為其簽發 service。changes 只接受具 changes:read 的 service。變更成員授權會撤銷既有權杖。

## T08 人工處理、巡檢與 MCP

- 指派、認領、交接、分享、接手、交回、請求確認與重開限開發者或管理員。結案限管理員或登入的原報案人。指派只改追蹤責任，分享不擴張查讀範圍。交接歷史限團隊，V1 未保存每筆交接的接任者，請從原單讀目前 assigneeId。
- 請求確認會發布公開留言並進入 waiting。原報案人或限單憑證可送驗收，resolved 完成、unresolved 重開、help 轉人工。actions 和驗收使用 tickets:write，歷史使用 tickets:read。
- 來源同步以 service 的 changes:read 續讀變更，tickets:read 讀原單、驗收與公開對話附件，messages:write 回寫公開留言。用該服務讀單的 ETag 及穩定操作鍵送件。接手或完成拒寫，交回及重開後須重新讀單與驗權。
- 巡檢只用 inspection 權杖。inspection:read 取得摘要列及 etag，inspection:reply 管理團隊公開留言，inspection:confirm 請求確認。寫入使用該列 etag 作為 If-Match。
- 整併版兩個 MCP 入口與可用範圍見[整併契約](../../../../contracts/unified/README.md)。歷史工具未掛載。

## T07 留言與附件

- 以環境變數 AIREDALE_S3_ENDPOINT、AIREDALE_S3_REGION、AIREDALE_S3_BUCKET、AIREDALE_S3_ACCESS_KEY、AIREDALE_S3_SECRET_KEY 指定私有桶與專用讀寫身分。採 path-style、SigV4、HTTPS，僅 127.0.0.1 允許 HTTP。禁止公開讀取。測試自建容器內 HTTP 替身，檢查路徑、簽署標頭與內容摘要，未驗雲端身分及簽章。
- 單檔上限 32 MiB，暫存 15 分鐘。startUpload 取得 ETag 與一次性 Upload-Token。uploadContent 帶兩者，以 application/octet-stream 傳原始內容。completeUpload 帶新版 ETag 與 SHA-256，服務回讀並核對大小、摘要與 Go DetectContentType 辨識的 MIME。僅 available 可認領。每次下載重新驗權，禁止轉址。捨棄或移除草稿附件只封鎖讀取並標記待清除。
- 單下寫入帶 readTicket 的 ETag。markRead 以 latestActivityAt 或可見活動時間推進個人位置。管理員、開發者與審閱者可協作草稿及團隊留言，viewer 僅能檢視團隊對話及草稿。發布收據的 resourceId 為新留言 ID。來源服務僅見公開內容，可用 operationId 辨識回聲。

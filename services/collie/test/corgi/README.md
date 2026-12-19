# C3-05 PM 實機驗收

本手冊供專案負責人稍後驗收。兩個入口都直接呼叫 Gateway，不會啟動 Collie 服務。即使 PM 測試成功，仍須另核對模型節點回收和常駐程序復工，詳見[接手清單](../../../../docs/history/pre-r0/services/collie/docs/tracking/handoff/current.md)。

在服務根目錄執行。預設跳過兩個實機入口，開關只在單次命令設定。只用已核准的隔離專案、在線節點與已發布的 gateway_verified PM，禁止正式環境。事先在受限紀錄保存核准人、觸發人、兩個獲准身分、目標版本及本次操作鍵。PM 應能直接回傳 1.0 結果，且第二張要有足夠時間觀察 running。

所有變數加上 `COLLIE_C305_` 前綴，透過受控環境注入，勿將金鑰放入命令列或紀錄。

| 變數尾碼 | 內容 |
| --- | --- |
| URL | HTTPS Gateway 根網址，不含 /v1 |
| WORKSPACE、PROJECT、LINEAGE、PROJECT_KEY | 同一專案的 Workspace、Project、金鑰譜系 ID 與有效 Project Key |
| USER、OTHER_USER | 兩個不同的已驗證使用者 ID，均可見相同發布版本 |
| TYPE、TARGET、REVISION | agent 或 group、PM 目標 ID、正整數 publication_revision |
| RUN | 本輪唯一的非敏感識別碼，建議用 UUID |

## 唯讀事前檢查

先取消兩個開關的常駐設定。確認受控環境已核准查詢後，執行以下命令。

```sh
COLLIE_C305_PREFLIGHT=1 go test -count=1 -v -timeout=3m -run '^TestLivePMPreflight$' ./test/corgi
```

兩個入口共用檢查。缺漏或全空白時一次列出所有缺項的完整變數名稱，連線前停止。唯讀入口只以兩個不同的使用者 ID 分別呼叫 Prepare（`GET /v1/targets`），確認兩者都看得到指定目標與發布版本，不建立、重送或取消任務。失敗或跳過均不得視為通過。

發布清單無法證明身分授權、金鑰譜系、路由模式或節點可用。送件前另由 PM 核對隔離範圍、兩身分授權、無人值守核准、四角色發布、PM 的 `gateway_verified` 路由與在線節點。唯讀通過不代表 E14～E16 實機驗收完成。

## 核准後送件

兩開關互斥，另一個須未設定或為空。送件僅接受以下精確的 `-run` 選擇。TestLivePM 重新執行事前檢查，通過後才建立兩張合成任務、重送第一張並取消第二張。

```sh
COLLIE_C305_LIVE=1 go test -count=1 -v -timeout=7m -run '^TestLivePM$' ./test/corgi
```

## 發布凍結與驗收

從首次 Prepare 前到兩張任務完成對帳，凍結專案發布版本、PM 目標與路由。Prepare 只核對當下的發布清單，建立請求不帶 publication_revision，無法鎖住查詢到送件間的變更。若發現異動，停止新送件並對帳。

1. E01／E15 使用合成工單 tk_12、版本 42。新 client 以原請求重送須回同一 task。查回成功狀態、attempt、租約與釋出參照，再核對 no-store、摘要及 PM 輸出。
2. E16 用已確認可見相同發布版本的另一身分，直接 GET 第一張的 `/v1/tasks/{id}` 與 `/v1/tasks/{id}/result`。
3. E14 第二張送出前才重新 Prepare，核對原發布版本與目標。進入 running 後取消，查回相同 attempt 與租約、cancelled 且無待對帳。Client.Result 查回 task 後在本機回傳 ErrUnreleased，未呼叫結果端點。另以原身分直接 GET 第二張的 `/v1/tasks/{id}/result`。

三次拒讀探針都須收到 HTTP 404 且 JSON 的 `error.code` 為 `not_found`。禁止跟隨重新導向。探針遇 429 依 Retry-After 秒數與退避時間取較長者，原身分、原路徑最多重試兩次，受本輪逾時限制。

## 中斷與對帳

驗收紀錄只保留發布版本、租約版本、狀態及 task、attempt、result_ref 的 SHA-256 前 16 碼。原始 ID 僅在受限端查核。中斷時分別確認兩張任務是否已送出，勿直接重跑整輪。

- 已知 task ID 時，以原身分及同譜系金鑰直接 GET 原 task，核對範圍、派工快照、attempt 與租約。即使目標已下架也先按 ID 查回，不經 Prepare 或重新送件。
- 遺失 202 且未知 ID 時，依受限紀錄確認原送件、身分、範圍、金鑰譜系與發布狀態。路由仍有效且版本未變時，只能用原目標、相同 JSON 與該單原鍵（`c305:<RUN>:pm` 或 `c305:<RUN>:cancel`）重送查回。若路由已下架、版本異動、發生衝突或無法確認，停止重送，請 Gateway 管理者依原範圍與操作鍵查核受限收據，找回 ID 後按前項對帳。不得換鍵、改目標或自行恢復發布。
- 仍在執行的測試任務須取消，另向節點核對原 attempt、租約的停止與回收及外部收據。未證實回收不得重派。已取消的任務不會再進入 running，完成對帳後才可用新 RUN 開始下一輪。

host_reference 需另接受信回呼與私存收據。來源接單、服務中斷、節點回收及其他角色實機驗證另列，見[驗收紀錄](../../../../docs/history/pre-r0/services/collie/docs/tracking/devlog/C3.md)。

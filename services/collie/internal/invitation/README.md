# R9-02 邀驗 Outbox 接線

組裝層將 `invitation.Topic` 對應到 `h.Handle(ctx, scope, operationID)`。由可信排程器依組織、工作區選到期且未送達的事件，從同域收據的 actor_ref 還原原工程師 Scope。只傳 event_key，處理者會重讀並核對唯一欄位 operationId。不要預先取租約、改 attempts 或標記完成。並行派送由 cases 的工作區鎖及 Claim 狀態轉移排他。已完成或不可用的事件可能回 pgx.ErrNoRows。

- DB 使用 collie_app pool。Refresh 在交易外重新取證，回傳本次 cases.Store、獨立核准的 Approval 及錯誤。按組織、工作區、工程師、本單、版本、流程、方案及環境查有效核准，核對完整 Clearance 和公開摘要、版本、順序一致的步驟。禁止從邀驗請求或操作收據反推核准。Store 的 Access、Observe、Gate 及 Approved 依 [T22](../cases/README.md) 在交易內重驗本地狀態、證據、適用性及核准仍有效。缺證拒絕。
- Writer 依當次 source.Binding 回傳綁定原站與帳號的 source.Writer。Airedale 使用 integration/airedale.Reader，Jira、GitLab 使用對應原生 Adapter，保留其權限和發布檢查。來源必須允許 read、comment。只有公開摘要、版本和步驟組成留言，操作 ID 是去重鍵。內建單在 Claim 同交易寫入公開留言，依單號和操作鍵查唯一留言。Claim 同交易在收據 result 加 InvitationRoute 摘要，固定來源、寫入權限版本及內容，Outbox 不加欄位。
- Airedale 回呼參數依序為 context、原站參照、原操作鍵、Post 回傳的原站收據 ID（可能為空）。須唯讀查完該單所有符合項目，失權、分頁不完整或無法證明時回錯。Message.Receipt 是原站 messages 的 operationId，Message.Operation 是經證實的原去重鍵。兩者不同。已有收據可按收據查留言，未知時須由可信唯讀來源提供原鍵映射。現行公開 API 未提供此映射，缺少時留待人工對帳。禁止使用會重發 POST 的 airedale.Reader.Lookup。
- 只有 Confirm 成功才完成。原生 Lookup 須依原鍵、帳號、單號及完整內容唯一查回。送出後來源修訂變動也會阻擋採納。未知時保留 reconciling，由排程器退避後再呼叫 Handle。此時利用 cases.Claim 在檢查狀態前執行 Gate 與 Approved 的順序，僅在通過全部檢查後收到 Conflict 才允許唯讀查回。不得將收據改回 accepted。失權、漂移、持續缺證轉人工。

在 services/collie 執行 `unset GOROOT; sh internal/invitation/test-postgres.sh`。使用既有映像、全新回環 PostgreSQL、Flyway V1 和合成資料。成功移除本次容器，失敗保留。Gate、核准及外部來源為替身，未掛載正式排程器或實際外送。

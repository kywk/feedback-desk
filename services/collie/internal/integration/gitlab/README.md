# T12 GitLab

每條綁定各建一個 `gitlab.New(client, route, access)`。固定 TLS、可信站台與數字專案 ID，注入限制目的地且驗憑證的 HTTP transport。GitLab.com 固定官方站台，自管站可含相對根路徑。依 R5 的 native.Adapter 與 ticket 1.0 接入。

- T13 只在 TLS 入口呼叫 Verify。路由與密鑰參照來自綁定設定。直接入口與 Receiver 共用 Verify 產出的 Hint，changeRef 為 ticket.created、ticket.updated、ticket.closed、ticket.reopened、comment.created 或 comment.updated，配合 occurredAt 定位。Accept 以相同外部 ID 取得 Binding 後呼叫 Resolve。不得用接收時間替代來源時間。
- Access.Resolve 每次用綁定及完整 Reference 重驗委派，回傳當前 Session。Secret 只解析該綁定的通知密鑰。Check 對 read 驗機密與物件權限，對 event 依異動紀錄確認動作、編輯人、觸發權及操作收據回聲。無法證明即回錯。不得將工單建立者當作更新者。寫入前 Check 必須重驗版本、接手、epoch、收據、內容來源及外送政策，禁止內部討論、程式碼、日誌及未映射附件。所有網路請求在交易外執行。
- 管理端用 Probe 取得專案能力上限，錯誤時停寫。實際寫入還取 Session.Rights 與 Check 回傳權限的交集。read 唯讀，comment 開放 Post，update 增加指定 title、description 或 labels，transition 另限 close、reopen。Update 每次一欄，labels 為逗號分隔的完整集合。Transition 只送 state_event。由收據持有者傳入 source.Comment 的 Operation、Version、Body。留言結果不明只能 Lookup，PUT 結果不明需持原操作鍵對帳。
- T10 將 `intake.WithPoll(adapter)` 設為 Sync.Reader，由 Due 排程 Sync.Pull。PollAuthorized 按順序配對 Event.Change 與 Authorized，整頁成功且重驗綁定後才保存 NextCursor。歷史匯入傳入 operation UUID，由 T10 套用含起不含迄及禁止觸發。不可用 Changes 取代 PollAuthorized。
- MatchesQuery 將綁定的 query 當成 GitLab 專案內搜尋字串，以委派帳號重讀同一張單，再用 search 與 iids[] 限定查詢。只接受唯一、同專案、同 ID、同 IID、同機密等級且修訂吻合的結果。成功空集合表示未命中，缺證或修訂不一致則回錯。若最新公開留言比 Issue 更新，搜尋結果無法證明該版本，同樣停收待重查。
- Store.Deliver 選件須能唯一識別綁定，無法識別時拒絕。欄位與狀態回寫須另接操作收據。
- 真站待驗 REST v4 全域 Issue ID 定位、專案權限與委派 token 範圍、Notes 的 internal/system、異動者證據、Webhook 與 REST 時間精度及留言帶動 Issue updated_at。版本取 Issue 與公開留言最新時間，假設同一物件異動時間可區分。輪詢抓目前可見狀態，兩分鐘重疊，無法還原兩次查詢間已覆蓋的中間修訂。未提供優先序與元件映射時，相關篩選不命中。空描述以標題補足 intake 必填文字。

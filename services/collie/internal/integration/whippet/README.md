# T23 Whippet 接線

依 R9 1.0.0。組裝層以 whippet.New(endpoint, client, authorize) 建立 *whippet.Client，注入 verification.Whippet。endpoint 限受信任的 HTTPS origin，無尾斜線。使用驗證憑證、限制出口且不重送 POST 的 HTTP transport。所有 HTTP 在交易外執行。

- Authorize 每次按 Action 重查 Scope、來源、工作區、Subject、控制與租約、有效部署、GrantID、計畫與已發布版本、操作及已知 Run 歸屬。回傳原綁定的 Endpoint、外部 Workspace、Environment、短效 Token 與 Published。Accept 檢查結果及每個產物的讀取權。取消和確認可使用獨立回收權，測試下架後仍須驗權。
- 每項測試先持久化唯一 OperationID、完整 Subject、Test 和外部綁定。Start 授權須原子取得一次性派送權。啟動結果不明或重啟後只用原鍵 Lookup，零筆、多筆或不符皆留待對帳。保存 RunRef，再以 Read 查當前 attempt。Start 和 Lookup 只供識別及對帳。僅 Read 的當前實測和證據可交 QA，仍需逐項重驗後採納。
- Cancel 送一次並立即查狀態，只有 canceled 確認回收。尚未確認時保留操作，由組裝層以具體 client 的 ConfirmCancel 退避查回，跨重啟也只送 GET。ErrDenied 阻擋操作，ErrUnconfirmed 不代表失敗或可重送。兩者皆不得放行。

## 替身 HTTP 假設，實機待核對

[整合說明](../../../../../docs/integrations/whippet.md) 未定義完整 HTTP 格式。替身使用 Bearer。POST /api/tests/{id}/runs 與 POST /api/runs/{id}/cancel 的 JSON 為 client.go 的 binding。GrantID 留在本地驗權。啟動與 GET /api/runs/{id} 回傳 runs.go 的 remoteRun，須回顯完整綁定。GET /api/runs?operationId=... 回傳完整陣列，服務端須在授權範圍內唯一查回。GET /api/runs/{id}/artifacts 回傳當前 attempt 的 artifact 陣列，任何錯置、未授權、重複或缺證均阻擋。識別碼限 id 正規式，部署摘要用 sha256 加冒號及 64 位小寫十六進位。若實機不支援上述語意，維持阻擋。

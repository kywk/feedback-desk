# MCP 領件與外部 Agent

Collie 提供 Streamable HTTP `/mcp`。Airedale 的報案 MCP 只操作已授權的原單與留言，憑證不得跨服務使用。實例先由管理員登記工作區、角色、能力及併發，配對碼有效十分鐘且限用一次。透過受保護的配對請求換取個體憑證，撤權立即拒絕讀取及提交。

| 工具 | 輸入 | 回應 |
| --- | --- | --- |
| task_list | cursor | 可領任務摘要、下一游標，無原始客戶資料 |
| task_claim | taskId、operationKey | attemptId、leaseToken、expiresAt、deadline、允許工具及[任務輸入](../../contracts/agents/input.schema.json) |
| task_heartbeat | attemptId、leaseToken | expiresAt、continue 或 stop |
| task_tool_call | attemptId、leaseToken、operationKey、tool、arguments | 受控結果或證據參照 |
| task_submit | attemptId、leaseToken、operationKey、result | 驗證待辦收據 |

互動模式由人員啟動。常駐 Bridge 由跳板機主動連入，預設一次一件、每 30 秒心跳、90 秒租約，不延長硬期限。每次工具操作驗證當前實例、租約、工具許可及工作目錄。收到停止或失聯至租約截止時中止子程序，回報回收證據。過期回報僅供對帳。驗收雙重領件、過期配對、撤權、逾期提交與取消中斷線。

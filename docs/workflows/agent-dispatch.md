# 派工與結果採用

```mermaid
sequenceDiagram
  participant W as Collie Worker
  participant D as PostgreSQL
  participant A as 執行端
  W->>D: 鎖定待辦並取得限時租約
  W->>D: 保存版本、授權、操作鍵及執行嘗試
  W->>A: 交付任務或回應外部領件
  alt 收到成果
    A-->>W: 任務參照、成果與收據
    W->>D: 重驗輸入、權限、階段後提交結果與後續事件
  else 失聯或撤權
    W->>D: 阻擋過期寫入並保存停止意圖
    W->>A: 查詢或請求取消
    A-->>W: 執行狀態與回收證據
    W->>D: 完成對帳或等待人工查核
  end
```

按[角色輸入](../../contracts/agents/input.schema.json)交付，按[角色輸出](../../contracts/agents/result.schema.json)驗證。逐一比對 task_ref、attempt_ref、角色、輸入版本、政策及指引版本。所有證據、差異與執行參照均須在本次授權內。RD 修復的 approval_ref 可指預授權判定或人工核准，必須由服務端查驗。任務失敗與無變更時記錄原因，不偽造差異。

PM 追問按成功收據計次。RD 由服務端加總並套用[修復門檻](ticket-lifecycle.md)。Reviewer 比對實際差異，QA 比對部署與覆蓋。無效成果隔離，不更新來源。詳見[執行架構](../architecture/agent-execution.md)、[MCP](../integrations/mcp.md)、[Corgi](../integrations/corgi.md)。

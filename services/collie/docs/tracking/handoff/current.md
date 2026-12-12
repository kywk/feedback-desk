# Collie 目前交接

開工前先讀[開工指南](../../guides/kickoff.md)與[實作計畫](../implementation-plan.md)。C1～C11 已拆為 49 個子任務，第一項為 C1-01。每波依[派工指南](../../guides/dispatch.md)核對可並行範圍。C0 整合版本尚未填入，後續依實際驗收版本派工。

六輪 Q1～Q50 已確認。[C0 走查](../devlog/c0.md)涵蓋規格、初版契約及互動原型。現行 Airedale 仍走既有流程，沒有切換或搬移資料。舊版 W1～W4 的驗收不能視為 Collie 的驗收。

## 下個派工單位

C0 整合提交後，將其完整 SHA 填入 [C1 任務卡](../tasks/C1.md)。平台開發從空白資料卷驗證服務可獨立啟動、專案隔離與重新啟動。C1 不需要 Jira、Airedale 或模型憑證。C1～C10 驗收採隔離環境，正式接單需另外依切換計畫放行。

> Codex／Claude Code 接手指令
> 讀取 services/collie/AGENTS.md、docs/tracking/waves.md 與 C1 任務卡。核對 C0 SHA，僅在卡片列出的範圍內實作。依 docs/deployment/topology.md 與 docs/architecture/data.md 建置最小服務。回報 E16、E20 的本波證據、尚需後續整合項目與實際版本。

## 待實機確認

- C3 需已發布的 Corgi 角色、受核准的無人值守身分、結果回呼及取消回收證據。C6 需驗證實際 Coding Agent 僅能使用授權工具。
- C7、C8 需隔離 GitLab、部署版本與 Whippet 測試環境。C9 需限權匯出介面及寫入者切換演練。
- C11 需 Jira Cloud 和 JSM 隔離站台及受限身分。V1 的模擬來源不代替此驗收。

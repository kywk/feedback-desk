# 開工前的現況與相依條件

以可查驗的結果判定各波能否交付。未到該波的外部環境不擋 C1。此清單依既有文件及契約整理，未連線測試外部服務。

| 交付波次與負責人 | 已知基準 | 放行前應取得的證據 |
| --- | --- | --- |
| C0 → C1 · PM | [六輪決策](../requirements/decisions.md)、[設計走查](../tracking/devlog/c0.md) 已有紀錄 | C0 驗收後完整整合版本、派工檔案清單。起始版本不能代填 |
| C1 · 平台 | [部署拓撲](../deployment/topology.md) 為目標設計 | Go、容器引擎、Compose、PostgreSQL、Flyway 的實際版本及空資料卷啟動、重啟、錯誤版本拒絕就緒的紀錄 |
| C2、C4 · 來源整合 | [Ticket Adapter](../../../../../../../services/collie/contracts/ticket-adapter.md) 定義讀寫能力與收據 | Airedale 隔離專案、限權身分、可重播來源版本及自身事件排除證據。禁止從服務直接讀 D1 |
| C3 · Agent 整合 | [Corgi 契約](../../../../../../../services/collie/contracts/corgi-integration.md) 已有角色及輸出格式 | 真實 Project 及四角色已發布，無人值守身分、結果釋出、取消回收與異人拒絕均有實測 |
| C5～C7 · 政策、Runner 與 Git | [授權與修復規格](../../SPEC.md) 已確認 | 隔離程式庫、允許目錄、基底、必要檢查、受控工具、測試映像與專用 GitLab 權限，取得真實 MR |
| C8 · QA | [流程](../workflows/lifecycle.md) 已定義驗收門檻 | 目標部署及 Whippet 正式測試版本對應，重測可查到環境與 Run，舊成功不誤結案 |
| C9、C10 · 維運 | [安裝與恢復](../deployment/clean-install.md) | 空庫啟動、錯版拒絕、停機補件、未決收據及接手後拒寫均可核對 |
| C11 · Jira 整合 | [外部來源需求](../requirements/ticket-integrations.md) 已確認 | 隔離 Jira Cloud 與 JSM 站台分別驗證留言可見性、狀態轉換及事件重送 |

## 需優先防範的誤判

- 未配置工單來源仍可驗證獨立啟動。資料庫版本不相容時不得宣告就緒或開始領件。
- 既有 W1～W4 只提供行為基準。新的執行路徑需要新的服務版本與實際證據。
- Corgi 任務完成、MR 建立及部署完成分屬不同階段，不可由前一階段推定下一階段成功。
- 憑證只記受控參照與負責角色。驗收文件不含金鑰值、原始客戶留言或未遮罩的日誌。

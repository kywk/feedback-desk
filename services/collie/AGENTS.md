# Collie 開發規則

遵循[根規則](../../AGENTS.md)。依[工單流程](../../docs/workflows/ticket-lifecycle.md)核對狀態，跨服務介面以[根契約](../../contracts/README.md)為準。

- 未綁定的來源不領件。採用 AI 結果前重驗執行身分、收據、輸出、版本及當下授權。外部操作結果不明先對帳，禁止換鍵重送。
- Runner 隔離執行，API 程序不得執行使用者程式。依[調度設計](../../docs/architecture/ai-integration.md)區分外部 A2A 與 [Corgi](../../docs/integrations/corgi.md)，不得自動發送真實任務。

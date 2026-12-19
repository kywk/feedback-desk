# Collie 開發規則

遵循[根規則](../../AGENTS.md)、[當期交接](../../docs/tracking/handoff/current.md)、[詞彙](GLOSSARY.md)與[流程](../../docs/workflows/ticket-lifecycle.md)。依任務閱讀[資料設計](../../docs/architecture/database.md)、[任務調度](../../docs/architecture/agent-execution.md)及[共用契約](../../contracts/README.md)。

以工作區範圍、來源可見性、有效版本及最小權限驗證操作。AI 任務須驗收據、執行身分、輸出與當下授權。外部副作用不明先對帳，禁止換鍵重送。未設定的來源不接單，未設定模型保留人工操作。Runner 隔離執行，不在 API 程序執行使用者程式。

本目錄既有 contracts 與部署文件只對應重構前服務。新跨服務規格統一在根目錄。既有 Corgi 實測腳本只供舊版證據查考，禁止自動發送真實任務。

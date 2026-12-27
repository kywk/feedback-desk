# Airedale V1.0 重建規格

目標是讓一張報案從提交、AI 初判、人工介入到驗收都能追溯。以[產品故事](docs/requirements/product.md)、[整併決策 Q1～Q35](docs/requirements/unified-airedale.md)與 [ADR 0021](docs/adr/0021-unified-airedale.md)、[0022](docs/adr/0022-modular-airedale.md)、[0023](docs/adr/0023-unified-release.md)為準。U0 凍結需求，程式進度看[交接](docs/tracking/handoff/current.md)。舊 R 系列同號問題只在其文件內有效。

## 重建順序與不變條件

1. 先凍結[模組、資料責任與公開操作](docs/architecture/unified.md)。單一身分與主業務庫，來源和工作區兩層權限，預設拒絕。內建來源、外部同步、AI 執行各自可停用。即使沒有 AI，仍可報案、接單、對話、交接及驗收。
2. 依[介面規格](DESIGN.md)用合成資料實作同一 Web 外殼。公開入口限定單案，登入後依能力顯示功能，切換工作區或失權要清除舊內容並丟棄晚到回應。原型與真實後端共用型別和元件，正式包不含模擬入口。
3. 依[流程與競態](docs/workflows/unified.md)打通最短路徑。直接報案立即取得單號，AI 非同步處理，補件更新輸入版本。原文、整理結果、決策及對外留言分開保留。無法查證的分析不能當作缺陷、授權、驗收或知識。
4. 依[AI 接入](docs/requirements/ai-integration.md)延續 Corgi Rudy、外部 A2A／MCP／Bridge 與代管模型。角色、工具、執行隔離、預算及外送限制逐次生效。服務名稱與安裝方式以 U 系列為準。接手封鎖寫入和停止派工必須早於正式啟用 AI。
5. 重用[來源契約](contracts/README.md)的錯誤、收據、冪等及修訂語意。U1 產出整併版機器契約，U3～U8 以契約測試驗收實際功能。只允許產生器更新用戶端。未實作入口不得宣稱可用。
6. 依[任務卡](docs/tracking/tasks/U.md)分波交付。U4 交出可實際操作的報案與 AI 初判，U9 以同一候選執行[驗收矩陣](docs/tracking/acceptance-u.md)。各環境狀態分列，缺證保持待驗。

## 規格變更

領域用詞以[根詞彙表](GLOSSARY.md)為準。發現已核定行為互斥時先記錄受影響的決策與案例，暫停該衝突操作，其餘獨立工作可繼續。目標契約的欄位拼法、內部目錄及指標計算屬實作基準，可由負責卡補齊，變更須連動文件、測試和交接。

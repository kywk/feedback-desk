# Airedale 開發交接

## AI SDLC S1～S9 已完成本機驗收

2026-12-31，`feature/ai-sdlc` 從 `d7feba9` 開始，納入深淺色與雙語基準 `bceefe2`，已在 `98e27ef` 快轉合併至 `main`。見[分工與驗收](../tasks/ai-sdlc.md)及[分波紀錄](../devlog/ai-sdlc.md)。

**下一階段為 LabMasa 實際部署與調整，尚未開始。** 從同步後的 `main` 建立新分支與獨立工作樹。部署前先閱讀並遵循 LabMasa 主機的 `/nfs/src/AGENTS.md`，盤點既有服務、資料與掛載。依[建置說明](../../../scripts/release/BUILD.md)重建候選包。每庫僅支援空庫新裝或同版復工，禁止覆寫既有資料。

- 本機驗收基準 `94d948b`，修正測試及離線包後以 `937bfd1` 驗 Linux arm64 新裝、同版復工與隔離還原。後續 `307edd9` 僅調整報案人測資與復原手冊。216 項 HTTP 已掛載。舊 U 候選缺 MinIO 的紀錄僅供歷史查考。
- 尚未正式發行。下一步由發行負責人凍結新候選，依[驗收矩陣](../acceptance-u.md)補外部授權、來源重讀與回寫、實際執行端、交付及復原後對帳。正式自主執行及外送維持關閉。
- 重驗依[驗證規則](../../../.agent-rules/verification.md)重新 bootstrap。優先共用相容的 PostgreSQL，需改動叢集權限或比對 system ID 時隔離。驗完移除專用資源。只有值得保留的重要資產才依全域規則寫 Keep.md。

## U 系列基準與發行現況

**[U9 單站整合](../devlog/U9.md) 本機整合通過，暫緩發行。** 2026-12-27 從 main 的 U0 提交 `253adb7235c526bb265637c1b1a55c75a8fd5f5c` 開出 `feature/unified-v1`。前波見 [U8](../devlog/U8.md)、[U7](../devlog/U7.md)、[U6](../devlog/U6.md)、[U5](../devlog/U5.md)、[U4](../devlog/U4.md)、[U3](../devlog/U3.md)、[U2](../devlog/U2.md)、[U1](../devlog/U1.md)。受測程式固定於 `f8bb84b345a928423001e964f82c843edbe824c3`。本機 main 收錄受測程式與後續交接文件。

**2026-12-29 介面與效能整理**見[紀錄](../devlog/polish.md)。合併後以 `9dc2c1c825cc3099cf855f2941d511c9134c3367` 重驗，本機項目通過，但鎖定的 MinIO 映像已無法公開取得，**凍結受阻**，見[候選紀錄](../release/U-candidate.md)。

**2026-12-30 全面優化**見[紀錄](../devlog/top-v1.md)。含依賴與映像升級、清單查詢、頁面例外保護及文件更新，本機項目通過。上述候選都不含本次變更，**發行前須重新凍結並重驗**。

2026-12-29 [產品側欄](../devlog/polish.md#2026-12-29-產品側欄)已完成本機合成回歸，正式 API 與實站待驗。

## U 系列接續順序

1. [單站來源候選](../release/U-candidate.md) 已固定，依[逐案對照](../release/U-matrix.md)核對未驗項目。舊候選的 MinIO 缺件只適用該版本。S9 改採 Silo，須另行凍結候選。受控實站仍待驗。
2. 新程式採用 [單一契約](../../../contracts/unified/README.md) 與 `@airedale/airedale-client/unified`。舊 client 已移除。新版 170 項操作已掛載，含 11 項保存與清理，另有本機外送 Webhook。已驗內建原單撤權，外部原單授權採本機迴環驗證，本機常駐 Worker 已驗合成復工，實站 Worker、外部 OIDC 與發行鎖定版 Docker 驗庫待驗。
3. 依 [驗證規則](../../../.agent-rules/verification.md) 在隔離工作樹驗證。每卡只重驗異動及相依範圍。完成後更新本頁及 devlog，分列模擬、本機與實站證據。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

## 本機環境收尾

2026-12-27 核對 U1～U9 測試資源。本次專用原生 PostgreSQL、工具、資料、暫存與憑證已清除，包含 U1～U4 早期留存的 12 座合成叢集。測試使用 OrbStack 29.10.2，清場後本輪 Docker 容器、卷、掛載、網路均無殘留，保留映像。未清除其他專案、歷史交付紀錄或共用工具。

去敏摘要位於 `~/workspace/tests/airedale/unified-v1-evidence/README.md`，清理結果見同目錄 CLEANUP.md。驗收指令與限制見[本次交接紀錄](../devlog/U9.md)。重驗時需在 ~/workspace/ 建立新的隔離副本與快取，優先使用 Docker，完成後按歸屬回收。

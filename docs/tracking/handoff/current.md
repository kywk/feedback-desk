# Airedale 開發交接

## AI SDLC 下一步從 S1-01 開工

2026-12-31，`feature/ai-sdlc`。S0 已完成需求、視覺與技術訪談。使用者同意所有必要的 breaking changes。S1～S9 尚未實作。先做下列任務，無須重跑訪談或等待舊版發行。

1. 在 `~/workspace/worktrees/airedale/ai-sdlc` 核對 `pwd -P`、`git branch --show-current`、`git status -sb`、`git rev-parse HEAD` 與 `git worktree list`。從本分支最新狀態繼續，勿切換其他工作樹的分支。`5c21903` 是設計前基準。主線與 `ui/bilingual` 有其他人負責，整合前先核對差異。
2. 依 [AGENTS.md](../../../AGENTS.md) 讀個人規則、[重建規格](../../../SPECS.md)、[詞彙](../../../GLOSSARY.md)、[需求](../../requirements/ai-sdlc.md)、[視覺](../../requirements/ai-sdlc-visual.md)、[架構](../../architecture/ai-sdlc.md)、[流程圖](../../workflows/ai-sdlc.md)、[ADR 索引與樣稿紀錄](../devlog/ai-sdlc.md)及[分工與驗收](../tasks/ai-sdlc.md)。本機六輪互動樣稿入口為 `~/workspace/tests/airedale/sdlc-design-review/index.html`，正式規格均已入庫，樣稿僅供對照。
3. **S1-01** 讀[唯一契約](../../../contracts/unified/README.md)。以 `openapi.yaml` 的 paths 與 `inventory.cjs` 核對基準 170 個操作（主服務 158、中繼 7、維運 5），另列外送 `notifyTicketStatus`。在契約目錄新增 S 系列對照表，逐項記錄 operationId、沿用／修改／取代／移除、替代項、使用端、波次與測試。新操作另列。保留 U 系列歷史對照。
4. 先改 `contracts/unified/openapi.yaml`，定義工作區流程版本、工單、工作項目、造訪、移轉與看板投影。逐一列出權限、輸入版本、冪等鍵、強 ETag、收據、事件與錯誤。在 `examples.cjs` 及 `verify.cjs` 等契約檢查納入成功、錯區、失權、重播、同鍵異內容及過期版本。未掛載的操作不得標示 local。按[驗證規則](../../../.agent-rules/verification.md)準備隔離工具鏈，跑 `make generate`、`make test-contracts`、`make check-generated`，核對產生碼及使用端差異。禁止手改產生碼。
5. S1-01 完成後依相依表推進 S1-02～04，S1-QA 通過再做 S2。每次交接更新此節首個未完成編號、實際改動、驗證命令及結果、待驗與阻礙，同步到分波 devlog。保留單一 V1，只用隔離空庫與合成資料。此批授權限 S0 文件提交，未授權後續提交、推送、部署或外送。

## U 系列基準與發行現況

**[U9 單站整合](../devlog/U9.md) 本機整合通過，暫緩發行。** 2026-12-27 從 main 的 U0 提交 `253adb7235c526bb265637c1b1a55c75a8fd5f5c` 開出 `feature/unified-v1`。前波見 [U8](../devlog/U8.md)、[U7](../devlog/U7.md)、[U6](../devlog/U6.md)、[U5](../devlog/U5.md)、[U4](../devlog/U4.md)、[U3](../devlog/U3.md)、[U2](../devlog/U2.md)、[U1](../devlog/U1.md)。受測程式固定於 `f8bb84b345a928423001e964f82c843edbe824c3`。本機 main 收錄受測程式與後續交接文件。

**2026-12-29 介面與效能整理**見[紀錄](../devlog/polish.md)。合併後以 `9dc2c1c825cc3099cf855f2941d511c9134c3367` 重驗，本機項目通過，但鎖定的 MinIO 映像已無法公開取得，**凍結受阻**，見[候選紀錄](../release/U-candidate.md)。

**2026-12-30 全面優化**見[紀錄](../devlog/top-v1.md)。含依賴與映像升級、清單查詢、頁面例外保護及文件更新，本機項目通過。上述候選都不含本次變更，**發行前須重新凍結並重驗**。

2026-12-29 [產品側欄](../devlog/polish.md#2026-12-29-產品側欄)已完成本機合成回歸，正式 API 與實站待驗。

## U 系列接續順序

1. [單站來源候選](../release/U-candidate.md) 已固定，依[逐案對照](../release/U-matrix.md)核對未驗項目。下一步先決定 MinIO 映像來源，再做離線包、新裝與備份復原。受控實站仍待驗。
2. 新程式採用 [單一契約](../../../contracts/unified/README.md) 與 `@airedale/airedale-client/unified`。舊 client 已移除。新版 170 項操作已掛載，含 11 項保存與清理，另有本機外送 Webhook。已驗內建原單撤權，外部原單授權採本機迴環驗證，本機常駐 Worker 已驗合成復工，實站 Worker、外部 OIDC 與發行鎖定版 Docker 驗庫待驗。
3. 依 [驗證規則](../../../.agent-rules/verification.md) 在隔離工作樹驗證。每卡只重驗異動及相依範圍。完成後更新本頁及 devlog，分列模擬、本機與實站證據。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

## 本機環境收尾

2026-12-27 核對 U1～U9 測試資源。本次專用原生 PostgreSQL、工具、資料、暫存與憑證已清除，包含 U1～U4 早期留存的 12 座合成叢集。測試使用 OrbStack 29.10.2，清場後本輪 Docker 容器、卷、掛載、網路均無殘留，保留映像。未清除其他專案、歷史交付紀錄或共用工具。

去敏摘要位於 `~/workspace/tests/airedale/unified-v1-evidence/README.md`，清理結果見同目錄 CLEANUP.md。驗收指令與限制見[本次交接紀錄](../devlog/U9.md)。重驗時需在 ~/workspace/ 建立新的隔離副本與快取，優先使用 Docker，完成後按歸屬回收。

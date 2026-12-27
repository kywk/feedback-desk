# Airedale V1.0 開發交接

**U2-QA 通過，下一張卡為 U3-01。** 2026-12-27 從 main 的 U0 提交 `253adb7235c526bb265637c1b1a55c75a8fd5f5c` 開出 `feature/unified-v1`。派工見 [U2 紀錄](../devlog/U2.md)，前波驗證及保留項見 [U1 紀錄](../devlog/U1.md)。接班先核對 Herdr 與工作樹，避免重複派工。

## 接續順序

1. 依 [任務卡](../tasks/U.md#u1-契約與基礎) 先驗公開與登入報案、附件、對話、草稿及結案，才開 U3-02，接著 U3-03。U2 受測 SHA 為 `8a1398aee36059130ba168b69f5850fe7e2a6706`。
2. 新程式採用 [單一契約](../../../contracts/unified/README.md) 與 `@airedale/airedale-client/unified`。舊 client 的 index.ts 凍結供尚未搬移的程式使用。新版 169 項操作中 34 項已在本機掛載，135 項及外送 Webhook 待實作。原單授權須在 U3 重驗，真實 Worker、外部 OIDC 與 Docker 驗庫待驗。
3. 依 [驗證規則](../../../.agent-rules/verification.md) 在隔離工作樹驗證。每卡只重驗異動及相依範圍。完成後更新本頁及 devlog，分列模擬、本機與實站證據。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

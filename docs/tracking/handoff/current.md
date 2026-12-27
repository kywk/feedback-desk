# Airedale V1.0 開發交接

**[U4-03](../devlog/U4.md) 已整合，逾期異議重判已修，本機 QA 通過。** 2026-12-27 從 main 的 U0 提交 `253adb7235c526bb265637c1b1a55c75a8fd5f5c` 開出 `feature/unified-v1`。上一波派工及證據見 [U3 紀錄](../devlog/U3.md)，前波驗證及保留項見 [U2](../devlog/U2.md) 與 [U1](../devlog/U1.md)。接班先核對 Herdr 與工作樹，避免重複派工。

## 接續順序

1. 依 [任務卡](../tasks/U.md#u5-人工決策) 接續 U5-01。U4-QA 受測 SHA 為 `1c34cb10fde98e1d7afa6d4e95aca8d58ef4e7fc`。U3-QA 受測 SHA 為 `aa7b01e497665f297017cfddb516417fa0e43673`。
2. 新程式採用 [單一契約](../../../contracts/unified/README.md) 與 `@airedale/airedale-client/unified`。舊 client 的 index.ts 凍結供尚未搬移的程式使用。新版 169 項操作中 101 項已在本機掛載，68 項待實作，另有本機外送 Webhook。已驗內建原單撤權，外部原單授權留待 U7，本機常駐 Worker 已驗合成復工，實站 Worker、外部 OIDC 與 Docker 驗庫待驗。
3. 依 [驗證規則](../../../.agent-rules/verification.md) 在隔離工作樹驗證。每卡只重驗異動及相依範圍。完成後更新本頁及 devlog，分列模擬、本機與實站證據。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

## 本機環境收尾

使用者指定開發完成後清乾淨本次原生 PostgreSQL。各卡結束即停專用程序並清測試庫。全波結束核對 QA 樹 local/pg-cleanup.md 與後續新增路徑，清除本次叢集、socket、暫存與專用工具，複查無殘留。只保留去敏證據，既有資源及共用安裝維持原狀。

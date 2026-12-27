# Airedale V1.0 開發交接

**[U8 營運管理](../devlog/U8.md) 本機 QA 通過。** 2026-12-27 從 main 的 U0 提交 `253adb7235c526bb265637c1b1a55c75a8fd5f5c` 開出 `feature/unified-v1`。前波見 [U7](../devlog/U7.md)、[U6](../devlog/U6.md)、[U5](../devlog/U5.md)、[U4](../devlog/U4.md)、[U3](../devlog/U3.md)、[U2](../devlog/U2.md)、[U1](../devlog/U1.md)。接班先核對 Herdr 與工作樹。

## 接續順序

1. [U9 候選與復原](../tasks/U.md#u9-候選與復原) 接續 U8 整合版 `ce4db72c445a7ac0dc364343f1a188d71bcc7197`。核對單一發行入口與依賴，保留原有實站證據，未驗不得簽核。
2. 新程式採用 [單一契約](../../../contracts/unified/README.md) 與 `@airedale/airedale-client/unified`。舊 client 的 index.ts 凍結供尚未搬移的程式使用。新版 170 項操作中 159 項已在本機掛載，11 項保存與清理待整合，另有本機外送 Webhook。已驗內建原單撤權，外部原單授權採本機迴環驗證，本機常駐 Worker 已驗合成復工，實站 Worker、外部 OIDC 與 Docker 驗庫待驗。
3. 依 [驗證規則](../../../.agent-rules/verification.md) 在隔離工作樹驗證。每卡只重驗異動及相依範圍。完成後更新本頁及 devlog，分列模擬、本機與實站證據。

## 不可遺失的驗收責任

舊 [R13 交接](../../history/pre-u0/current.md)、[RC](../release/RC.md)、[逐環境矩陣](../release/RC-matrix.md)與 [AI01～AI12](../acceptance-r13.md) 保留為證據索引。V13、V14、V23、V24、真實來源 403／412、同單全鏈、Git 交付及常駐 Worker 重啟仍待驗。Corgi SIT 由使用者安排，未授權不得外送或動既有環境。缺實站不阻擋本機契約開發。舊版不搬遷、不重置、不雙寫。

## 本機環境收尾

使用者指定開發完成後清乾淨本次原生 PostgreSQL。各卡結束即停專用程序並清測試庫。U1～U4 早期留存的 12 個資料目錄已移除。全波結束核對 QA 樹 local/pg-cleanup.md 與後續新增路徑，清除本次叢集、socket、暫存與專用工具，複查無殘留。只保留去敏證據，既有資源及共用安裝維持原狀。

2026-12-27 使用者重啟 OrbStack 後，已確認 Docker Engine 29.10.2 linux/arm64、cgroup v2、seccomp。後續優先 Docker，現有專案測試環境可安全沿用時優先沿用。全任務結束時清除所有可確認屬 Airedale 測試環境的容器、測試卷、專用掛載資料、本機原生測試安裝與資料。保留 Docker 映像，不做全域 prune，不動其他專案及正式資料。

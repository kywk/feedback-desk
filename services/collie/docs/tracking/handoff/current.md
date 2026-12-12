# Collie PM 交接｜2026-12-12

**[G1～G4 清理](../../../../../docs/tracking/clean-baseline.md)已完成，接續 C3-05。** 在新的隔離資料庫使用單一 V1，依[驗收結果](../../../../../docs/tracking/devlog/G3.md)核對權限與版本。未取得受控節點實測前不放行 C4。以下早期 C 波次紀錄只供追溯。

**C3-05 本機隔離重啟、租約到期與受信回呼已通過，待受控節點驗收。** C1、C2 已驗收，C3-01～04 已整合。C4～C11 尚未派工。

[下一位 PM 啟動提示詞](next-pm.md) · [服務規範](../../../AGENTS.md) · [波次與交付規則](../waves.md) · [派工指南](../../guides/dispatch.md)

最新[本機補驗](../devlog/C3.md)基準為 `04e11c9631b8dd538ff5990509f5b91980f739e8`。前輪 PM 派工與復原已通過。本輪驗過常駐程序重啟、獨立 Runtime 跨程序恢復、租約自然到期與 host_reference 跨程序 HTTP 回呼。未綁來源時常駐服務只開探針，未驗自動領件復工。

## 1. 核對接手版本

在 Airedale 根目錄讀取 [AGENTS.md](../../../../../AGENTS.md) 與[根目錄交接](../../../../../docs/tracking/handoff/current.md)，再執行以下指令。

```sh
git status --short --branch
git rev-parse HEAD
git log -5 --oneline
git merge-base --is-ancestor c4e327153af2e4d2ba03482a316097cbb1e36798 HEAD
git worktree list
```

- G0 盤點時為 main@43022bc，開工重新核對實際分支與整合 SHA。舊交接中的 feature/collie 不再是固定基準。
- 用實際 HEAD 完整 SHA 派工。若已有新驗收紀錄，從第一項未完成工作接續。前輪 Herdr 子代理、臨時工作樹及已合併子分支已清理。
- 保留工作區既有未追蹤檔案，不納入提交。

| 里程碑 | 已有證據 | 接續注意事項 |
| --- | --- | --- |
| [C1](../devlog/C1.md) · 460959b | 真實容器、空庫、重啟、錯版停領、租戶隔離 | G3 整併為單一 Flyway V1 並同步 `internal/platform/schema.go` |
| [C2](../devlog/C2.md) · 792bb2c | PostgreSQL 競領、中斷恢復、拒寫不殘留待送收據 | 來源為替身，正式入口預設只開探針 |
| [C3](../devlog/C3.md) · 23bbc61 | 型別檢查、Worker 377、CLI 136、Go、契約、Flyway V1～V4 通過。另有 MinIO 實測 | Gateway 為替身，四角色實機覆蓋須分列 |
| C3 租約複驗 · c4e3271 | 真實 PostgreSQL 搭配模擬 Gateway，四項生命週期測試通過 | 待送任務須持有效租約呼叫 RecoverWithLease 或 PollWithLease |

C3-05 實機請使用包含 `5335763` 的版本。此版增加異人查詢任務與結果、取消後直接查詢結果共三次拒讀檢查。依[實測說明](../../../test/corgi/README.md)凍結發布和路由，區分已知 ID 與遺失 202 的對帳程序。

## 2. C3-05 待補實機證據

先核對受控環境的無人值守授權、四角色發布與真節點。補驗實際模型停止與節點回收收據，並在明確綁定來源與 Corgi 後查核常駐 Worker 自動復工。勿以計算子程序或獨立 Runtime 取代。若只驗本機，沿用日誌中的重跑工具，不沿用已回收的身分。以下為受控站驗收流程。

**主責**　`collie-c3-05-live`。先讀 [C3 任務卡](../tasks/C3.md)、[驗收日誌](../devlog/C3.md)、[實測說明](../../../test/corgi/README.md)及 [Corgi 契約](../../../contracts/corgi-integration.md)。可修改 `services/collie/test/corgi/` 與 `services/collie/docs/tracking/devlog/C3.md`。產品缺陷交原模組負責人修正。

1. **先做唯讀查核。** 依實測說明逐項確認執行測試的終端能取得 `COLLIE_C305_*` 設定，只列缺少的變數名稱。確認隔離 Gateway、Workspace、Project、金鑰譜系、兩位獲准身分、無人值守核准、四角色發布版本及在線節點。確認 PM 使用 `gateway_verified`。環境變數齊全仍須核對授權範圍。
2. **若缺條件。** 回報缺項、負責人及解除方式。只請使用者提供受控設定位置或另建隔離專案的明確授權，不索取金鑰內容。可同步準備測試資料、比對契約與整理驗收缺口。禁止自行發證、發布角色或操作正式站。
3. **條件齊備才送件。** 在受限紀錄保存核准人、觸發人、目標版本與本輪 RUN。以下指令會建立兩張合成任務，重送第一張並取消第二張。在 `services/collie/` 執行。

```sh
COLLIE_C305_LIVE=1 go test -count=1 -v -timeout=7m -run '^TestLivePM$' ./test/corgi
```

4. **中斷先對帳。** 原身分、原 RUN、原操作鍵查回任務，確認取消與節點回收後才開新一輪。不得以新鍵盲目重送。未設定、SKIP、替身通過都不能列為實機成功。
5. **交付證據。** 依下表補登受測 SHA、環境、命令、實測／模擬／未驗、清理與缺陷。識別碼僅留 SHA-256 前 16 碼。不要將原始輸出、客戶資料、憑證或內部對話寫入 Git。

| 驗收項目 | PM 放行前核對 |
| --- | --- |
| E01、E15 | 真 PM 原鍵重送取得同一 task，能查回 attempt、釋出參照、摘要及有效輸出 |
| E14 | 取消後結果不可讀，另核對節點停止與回收。補驗 Gateway 失聯、服務重啟、過期結果拒絕 |
| E16 | 異人查詢回 404，越界不可讀。另核對受信回呼、未釋出拒讀及跨專案限制 |

`TestLivePM` 僅涵蓋部分情境。依[驗收矩陣](../../testing/acceptance.md)另記 `host_reference` 與其他角色的覆蓋。完整 Airedale 接單歸 C4，勿拿舊 W1～W4 回歸代替。

## 3. 放行與後續派工

- PM 核對證據後更新 [C3 卡](../tasks/C3.md)、[波次表](../waves.md)與本文件。G4 與 C3-05 通過才將實際已驗收整合 SHA 填入 [C4 卡](../tasks/C4.md)。先派 C4-01 來源後端，契約固定後平行派 C4-02 報案介面及 C4-03 對話整合，合併後派 C4-04 獨立 QA。
- 使用 `herdr-core`，確認本次 Airedale PM 父終端，勿沿用歷史 ID。以 `hc run --bg --parent` 和互動式 `codex --no-daemon` 啟動 GPT-6.3 Astra medium，確認 Herdr 側欄歸屬。用 `hc wait` 收件，讀取結果並核對 SHA 後自動關閉與移除本次子終端。
- 平行任務各用 `~/workspace/worktrees/airedale/` 下的獨立工作樹。每張卡指定前置 SHA、允許檔案、驗收編號和交付條件。每次提交含合併提交先載入 `smart-commit` 並完成雙掃描。
- 單項只驗受影響路徑。每波整合至當次指定分支，獨立 QA 在根目錄跑 `npm run typecheck`、`npm test`，在服務目錄跑 `go test ./...` 及該波情境。契約變更另跑 `node contracts/verify.cjs`。修正後只複驗受影響案例。
- 全部波次通過後做最終整合驗證、更新文件、合回 `main`，清理本次已合併分支與乾淨工作樹。未授權不推送、不部署。
- Airedale 與 Jira 保有工單和結案權，Collie 管理流程、授權與收據，AI 只走 Corgi，Whippet 管理驗證。禁止直讀 D1、繞過 Corgi 或並行啟用舊輪詢。

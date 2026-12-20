# Collie PM 交接｜2026-12-13

**本批交接停在 [C3-05](../tasks/C3.md)。** 由專案負責人稍後執行受控實機驗收。接手時先查已有證據，勿自動啟動實機測試或建立外部任務。C1、C2 已驗收，C3-01～04 已整合，[G0～G4](../../../../../docs/tracking/clean-baseline.md) 已合回 main。C4～C11 尚未派工。

[專案現況](../../../../../docs/tracking/handoff/current.md) · [下一位 PM 提示詞](next-pm.md) · [服務規範](../../../../../../../../services/collie/AGENTS.md) · [波次](../waves.md) · [派工指南](../../guides/dispatch.md)

## 接手清單

| 負責人 | 現況與下一步 | 完成依據 |
| --- | --- | --- |
| 服務整合開發 | 啟動入口（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/cmd/collie/main.go`） 目前未注入綁定。將受信任來源、原 Corgi 身分、角色發布、即時授權與租約持有人交給 app.Run（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/internal/app/app.go`），未設定時維持停用 | 受控程序重啟後以同一操作鍵恢復，不搶有效租約，不重送已取消或版本改變的工作 |
| 服務整合開發 | ReplayPending（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/internal/agents/replay.go`） 只處理未確認送件。另接通已送件與取消中工作的對帳流程（Git `918c8c4cdfe4c492fcf3a305f498612f5f5a28b7:services/collie/internal/agents/recovery.go`） | 已知 ID 直接查回。停止與回收收據未齊前禁止重派。不得把測試環境變數當成服務設定 |
| 專案負責人與維運 | 依下方手冊在受控站測試。PM 直接測試可與服務綁定分開進行 | 留存去敏的任務、拒讀、模型停止與節點回收證據。另列其餘三角色覆蓋範圍 |
| QA 與 PM | 核對實機證據與受測版本，補登[日誌](../devlog/C3.md) | 完成跨程序驗收後判定 C3-05，通過才派 C4-01 |

## 1. 核對版本與證據

從 Airedale 根目錄執行。若祖先檢查失敗，先查明版本差異，不重設工作區。

```sh
git status --short --branch
git rev-parse HEAD
git diff --stat 45a69e8..HEAD -- services/collie ':(exclude)**/*.md'
git merge-base --is-ancestor 45a69e8961db75277c020affb2cbbbcbd2a355fa HEAD
git worktree list
```

| 基準 | 已有證據 | 接手限制 |
| --- | --- | --- |
| [G3](../../../../../docs/tracking/devlog/G3.md) · 1b97c2d | 單一 Flyway V1、結構與權限、同版重啟、錯版停領、佇列恢復 | 只用新建隔離庫。歷史日誌的 V1～V4 及舊卷不適用 |
| [G4](../../../../../docs/tracking/devlog/G4.md) · 89094b2 | 完整應用回歸、Go 與契約通過，52c519f 記錄結案 | 受控實機案例獨立驗收 |
| [C3 本機補驗](../devlog/C3.md) · 04e11c9 | 常駐程序重啟、Runtime 跨程序對帳、租約到期與受信回呼 | 使用合成輸出及計算子程序。尚缺實際模型停止、節點回收和綁定後自動復工證據 |
| [C3-05 預檢與復工](../devlog/C3.md#c3-05-預檢與復工) · 45a69e8 | 隔離 PostgreSQL、模擬 Gateway 及實際 app.Run 迴圈通過 | 預設命令未綁定。待真實節點與跨程序驗收 |

從 `main` 接續，派工填當次完整 SHA。先確認有無新證據，再依[實測說明](../../../../../../../../services/collie/test/corgi/README.md)凍結發布和路由，分開處理已知任務 ID 與遺失 202 的對帳。

## 2. C3-05 待補實機證據

先核對受控環境的無人值守授權、四角色發布與真節點。補驗實際模型停止與節點回收收據，並在明確綁定來源與 Corgi 後查核常駐 Worker 自動復工。勿以計算子程序或獨立 Runtime 取代。本機複驗請用[現行服務指南](../../../../../../../../services/collie/README.md)與新建的隔離身分。以下為受控站驗收流程。

**執行時機**　專案負責人開始驗收時使用以下步驟。先讀 [C3 任務卡](../tasks/C3.md)、[驗收日誌](../devlog/C3.md)、[實測說明](../../../../../../../../services/collie/test/corgi/README.md)及 [Corgi 契約](../../../../../../../../services/collie/contracts/corgi-integration.md)。可修改 `services/collie/test/corgi/` 與 `services/collie/docs/tracking/devlog/C3.md`。產品缺陷交原模組負責人修正。

1. **先做唯讀查核。** 依實測說明逐項確認執行測試的終端能取得 `COLLIE_C305_*` 設定，只列缺少的變數名稱。確認隔離 Gateway、Workspace、Project、金鑰譜系、兩位獲准身分、無人值守核准、四角色發布版本及在線節點。確認 PM 使用 `gateway_verified`。本輪未注入設定。確認授權後，在服務目錄執行 `COLLIE_C305_PREFLIGHT=1 go test -count=1 -timeout=3m -run '^TestLivePMPreflight$' ./test/corgi`。此步只查兩人可見的 PM 發布，無法驗證節點或授權。
2. **若缺條件。** 只記缺項、負責人與解除方式，保留待驗狀態。不要索取金鑰、自行發證、發布角色或操作正式站。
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

- PM 核對證據後更新 [C3 卡](../tasks/C3.md)、[波次表](../waves.md)與本文件。G4 已通過。C3-05 通過後才將實際已驗收整合 SHA 填入 [C4 卡](../tasks/C4.md)。先派 C4-01 來源後端，契約固定後平行派 C4-02 報案介面及 C4-03 對話整合，合併後派 C4-04 獨立 QA。
- 使用 `herdr-core`，確認本次 Airedale PM 父終端，勿沿用歷史 ID。以 `hc run --bg --parent` 和互動式 `codex --no-daemon` 啟動 GPT-6.3 Astra medium，確認 Herdr 側欄歸屬。用 `hc wait` 收件，讀取結果並核對 SHA 後自動關閉與移除本次子終端。
- 平行任務各用 `~/workspace/worktrees/airedale/` 下的獨立工作樹。每張卡指定前置 SHA、允許檔案、驗收編號和交付條件。每次提交含合併提交先載入 `smart-commit` 並完成雙掃描。
- 單項只驗受影響路徑。每波整合至當次指定分支，獨立 QA 在根目錄跑 `npm run typecheck`、`npm test`，在服務目錄跑 `go test ./...` 及該波情境。契約變更另跑 `node contracts/verify.cjs`。修正後只複驗受影響案例。
- 全部波次通過後做最終整合驗證、更新文件、合回 `main`，清理本次已合併分支與乾淨工作樹。未授權不推送、不部署。
- Airedale 與 Jira 保有工單和結案權，Collie 管理流程、授權與收據，AI 只走 Corgi，Whippet 管理驗證。禁止直讀 D1、繞過 Corgi 或並行啟用舊輪詢。

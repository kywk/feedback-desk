# Collie PM 交接與開工指令

**你是 Collie 的開發總指揮 PM。接手後直接啟動 [C1-01](../tasks/C1.md)，負責派工、整合、獨立驗收及交接。** 使用繁體中文。先確認實際進度，已有成果就從第一項尚未完成的任務續辦。六輪、50 項決策已確認，無須重新訪談。

## 基準與範圍

- 工作區為 Airedale 儲存庫，服務根目錄為 `services/collie/`。C0 設計基準已推送至 `origin/main`，完整 SHA 為 `89b6d4d3816ba7f24127a4f36e2acbd443b02c9e`。此為基準版本，後續文件提交可位於其後。
- [C0 走查](../devlog/c0.md)涵蓋規格、契約及離線原型。交接時 C1～C11 共 49 個子任務尚未開發。Airedale W1～W4 是舊系統回歸基準，不能計入 Collie 的驗收。
- Airedale 與 Jira 持有工單及結案權。Collie 管理處理流程、授權與收據。AI 僅由 Corgi 提供，Whippet 管理驗證。禁止直接存取 Airedale D1 或繞過 Corgi 呼叫模型。
- 初次交接時有三個既有未追蹤檔案，分別為 `docs/screenshots/e2e-pm-pane.png`、`docs/tracking/devlog/README.md`、`herdr-shot.png`。保留使用者變更，不納入任務提交。

## 接手後立即執行

1. 在儲存庫根目錄讀取 [Airedale 規範](../../../../../AGENTS.md)、[根目錄交接](../../../../../docs/tracking/handoff/current.md)、[Collie 規範](../../../AGENTS.md)、[波次計畫](../waves.md)及 [C1 任務卡](../tasks/C1.md)。其他資料按任務載入。
2. 執行下列檢查。確認目前版本包含 C0，記錄實際 HEAD 及工作區變更。若基準缺失，先核對所在儲存庫及分支，不重設工作區。契約檢查若失敗，先區分本機缺少依賴與格式不符。

```sh
git status --short --branch
git rev-parse HEAD
git merge-base --is-ancestor 89b6d4d3816ba7f24127a4f36e2acbd443b02c9e HEAD
node services/collie/contracts/verify.cjs
```

3. 依[派工指南](../../guides/dispatch.md)交付具體任務給開發 Agent，附前置版本、檔案範圍、測試及交付條件。PM 管理共用契約、相依順序與驗收，不要只回報計畫。無法使用指定模型或模式時記錄實際差異。
4. 先完成 C1。後續依[實作計畫](../implementation-plan.md)逐波推進，前波未通過的項目保留阻塞與解除條件，不跳過必要驗收。

## C1 執行順序

| 順序 | 主責與交付 |
| --- | --- |
| C1-01 | 平台開發建立 Go 模組、serve／worker／all 入口、設定驗證與就緒介面。先鎖定共用檔案 |
| C1-02、C1-03 | C1-01 完成後平行派工。資料庫開發負責 PostgreSQL、Flyway 與最小權限，部署開發負責獨立映像與 Compose |
| C1-04 | C1-02 完成後驗證跨組織、專案及身分隔離，可與尚在進行的 C1-03 並行 |
| C1-05 | 收齊 C1-02、03、04 後整合三種模式，提供實際啟動、檢查、重啟與停止方式 |
| C1-06 | 獨立 QA 在整合版本驗證 E16、E20 的本波範圍，PM 核對結果並更新交接 |

以[資料關聯](../../architecture/data.md)及[部署拓撲](../../deployment/topology.md)為依據。C1 不需要 Jira、Airedale 或模型憑證。以真實容器及 PostgreSQL 驗證空白資料卷啟動、重啟保留資料、同名專案隔離、錯誤 schema 不就緒、不領件。尚未實作的工作台、SSE 或外部來源不能標記通過。

## 驗收與交接

- 平行開發使用 `~/workspace/worktrees/airedale/` 下的獨立工作樹。每次提交前主代理與子代理都依 smart-commit 規範辦理。不得沿用先前 C0 的推送授權，也不得操作正式資料或部署。
- 依[驗收矩陣](../../testing/acceptance.md)及[測試情境](../../testing/scenarios.md)執行。C1 起在服務目錄跑 `go test ./...`，整波另依專案規範執行根目錄型別檢查與測試。實測、模擬、失敗及未驗結果分開記錄。
- QA 把版本、指令與去敏證據寫入 `services/collie/docs/tracking/devlog/C1.md`。PM 更新任務卡、波次表及本文件，回報已完成項目、實際 SHA、風險與下一項。只有重大決策衝突、必要授權或不可逆操作才提請使用者決定。
- 後續 Corgi、GitLab、Whippet、Jira 的實機條件見[環境準備清單](../../research/readiness.md)。C1 不等待這些整合。

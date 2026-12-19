# 開工與驗收手冊

[規格](../requirements/clean-baseline.md) · [任務](../tracking/tasks/clean-baseline.md) · [現況](../research/clean-baseline.md)

## 開工前

1. 核對分支、完整 SHA、工作區及 worktree。確認本批前置證據，禁止把既有未追蹤檔案納入交付。
2. 使用獨立工作樹及全新的測試 HOME、XDG 設定、Wrangler persist 目錄、Compose project 名稱和資料卷。先確認無繼承的正式連線設定、不掛載原始資料卷。以新建測試帳號產生合成資料，禁止複製 .feedback-desk、.wrangler 或雲端資料。
3. 核對 Node、npm、Go、Docker Compose、PostgreSQL 及 Flyway 版本。依 package-lock 與 Go 模組安裝相依，使用服務 Compose 指定的映像。沒有 Docker 或受控授權時標待驗，不能用 SQLite 或替身代替相應實測。
4. G1 先在舊程式的隔離空庫量測基準，再用另一組全新資源驗新版。只比較去敏結構與合成測試結果，禁止把舊庫接到新部署。

## 必驗矩陣

| ID | 操作與反例 | 通過證據 |
| --- | --- | --- |
| T1 | 用新設定目錄登入、建單、附檔及管理帳號。再只放合成的舊設定，逐項送舊命令、混合新舊參數、狀態別名與舊工具請求 | 正例成功。舊設定未讀取，命令失敗、路由或工具未註冊，密碼、工單與通知數不變 |
| T2 | 團隊與客戶分別操作留言、附件、草稿、收回、未讀及完成。比對單頁、詳情、面板、清單及看板 | 無調整重點欄位、事件或附件種類。功能仍共用，草稿不可外洩，收回附件回 404，權限與未讀數正確 |
| T3 | 無 Corgi、未綁來源時送單、回覆和結案。查入口、程序、網路請求及資料庫 | 未啟動輪詢、直連模型或舊工作。人工操作成功。C4 後另驗真接單、接手與重送，見 E01、E10、E15 |
| T4 | 全新 D1 和 PostgreSQL 各部署兩次，另測無 Airedale 的 Collie | 首次各一筆成功的版本化 SQL，第二次無新增。比對物件清冊、外鍵、唯一性、索引、觸發器、權限與資料預設值。應用帳號不能執行 DDL |
| T5 | 留下合成工單、工作與收據後同版重啟。分庫注入錯誤校驗、同名錯版、缺表、額外歷史、無歷史非空庫、權限不足 | 同版保留資料且不重複派工。異常在部署或就緒檢查被拒，無自動修復、丟資料或新增工作。逐案保存錯誤類型與前後筆數 |
| T6 | 乾淨建置與打包，核對 CLI help、MCP 列表、路由、Docker 入口、產物及指南。用下方命令複查 | 清冊逐項結案。殘留字串分別註明現行語意、防回歸反例或歷史證據。裸掃描零筆不足以通過 |
| T7 | 比對測試前後原始目錄與卷的識別，列出本次建立的資源和清理結果 | 原有資料未動。僅報告候選路徑、用途、風險、排除項及授權狀態，不附內容或憑證。即使無刪除授權仍可交付 |

T2 涉及控制項時，在 Chromium、WebKit 各驗 375、768、1280px。檢查按鈕不折行、同列控制項實測高度、鍵盤操作及 1280px 清單無橫向捲軸。

## 基本命令

在乾淨隔離工作樹執行。以下命令未涵蓋實機驗收。

```sh
git status --short --branch
git rev-parse HEAD
git worktree list
git ls-files 'migrations/*.sql' 'services/collie/db/migrations/*.sql'
git grep -nEi 'legacy|deprecated|feedback-desk|client-account|--image|adjustment|pm_poll|automation_|opencode|舊版|向下相容' -- src client scripts test services/collie package.json README.md
npm run typecheck
npm test
npm pack --dry-run
git diff --check
(cd services/collie && go test ./... && node contracts/verify.cjs)
```

- D1 用當版 Wrangler 在獨立 persist 目錄套用，核對 sqlite_schema、PRAGMA foreign_key_check、integrity_check 與 d1_migrations。檔名不足以驗證內容，建置時產生結構指紋，對正規化後的應用物件比對，排除平台內部表。部署前檢查既有庫，安裝後再驗。另測容器入口與 CLI 部署流程，禁止使用真實遠端庫。
- Collie 依[部署說明](../../../../../services/collie/README.md)指定隔離 Compose 專案。核對 Flyway validate、flyway_schema_history、pg_catalog、角色權限與 readyz。測試逾期租約回收、跨租戶拒讀和操作鍵重送。只改隔離庫做故障注入，不在正式程式加測試旁路。
- 有跨服務行為時依[實機矩陣](../../services/collie/docs/testing/acceptance.md)區分契約、本機整合、受控實機及未驗項目。C9 演練使用 C8 後的新基準。

## 交付紀錄

每批在 docs/tracking/devlog 記下任務、前置與受測 SHA、環境、命令、測資摘要、預期、實際、證據、缺陷與重跑、資源回收、阻塞及下一卡。禁止貼原始票據、金鑰或完整工單。更新兩端交接。缺少實證時標「待驗」，不得將跳過視為通過。

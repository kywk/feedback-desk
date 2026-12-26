# R3 端對端驗收

從根目錄執行 `make e2e`，只跑本波可獨立驗證的主流程。全系統驗收另依[同版矩陣](../../docs/testing/README.md)執行三組 PostgreSQL、瀏覽器、部署、復原與受控實站測試。單跑本卡可用 `make e2e-r3`。

需本機 Docker、Python 3、Bash、Node 26.15.x、pnpm 12.30.1、Go 1.27.5，並預備 Go 模組快取與本機映像 `postgres:16.11-alpine`、`flyway/flyway:13.13.0`。乾淨工作樹先跑 `pnpm install --offline --frozen-lockfile`。缺映像或 Go 模組時停止。

每次建置 CLI 與 Linux Go API。PostgreSQL 使用每次新建的 bind 目錄及 `--network none`，重用 [R2 角色初始化](../../deploy/r2/init-roles.sh)與空庫檢查，TCP 登入使用 SCRAM-SHA-256 與當次隨機密碼。Flyway 共用該網路，驗證歷史只有成功的 V1。

依 [Q67 帳號維運契約](../../docs/deployment/accounts.md) 於 V1 外建立 NOLOGIN 群組 `airedale_account_ops` 與獨立合成登入 `airedale_qa_ops`，僅授予該庫 CONNECT。以尚未加入群組的合法登入執行 JSON bootstrap，確認拒絕後由 DBA 直接授予群組成員資格，重試須成功並核對 `system_audit` 的兩筆紀錄及操作者。維運密碼僅透過環境注入角色配置與 bootstrap 程序。

Go API 以獨立程序在 PG 容器內使用 airedale_app，通過 readyz 後，主機以臨時回環埠經 docker exec 和 nc 轉送 TCP。CLI 只取得回環位址及當次登入憑證。請在可信任的單人主機執行。

合成報案人建單，管理員認領並交接給開發者，開發者請求確認，報案人驗收後讀回 resolved。另驗報案人認領及讀取交接紀錄都遭 403。任一步失敗皆回傳非零。未涵蓋瀏覽器、MinIO 或完整 V07、V08。

正常結束或測試失敗時只停止當次 PG 容器，保留容器、資料及暫存建置檔。預設根目錄為 `~/workspace/tests/airedale/r3/`，可用 `AIREDALE_E2E_ROOT` 指定該專案測試目錄下的其他子目錄。資料在根目錄的 `docker/<暫存目錄名>/`。輸出列出 PG 容器 ID 和暫存目錄。勿將保留資料用於後續驗收。

## 雙引擎介面回歸

在隔離副本安裝鎖檔依賴後，另備可由 Node 解析的 Playwright 與對應 Chromium、WebKit。外置套件用 NODE_PATH 指向其 node_modules，PLAYWRIGHT_BROWSERS_PATH 指向測試專用瀏覽器目錄。執行時攔截網路，使用合成資料。從根目錄依序執行。

```sh
unset GOROOT
make build-airedale-web build-collie-web
node tests/e2e/ui-alignment.cjs
node --test apps/airedale-web/focus.test.cjs apps/airedale-web/albums.test.cjs apps/airedale-web/pagination.test.cjs
node --test apps/collie-web/src/monitoring/records.test.mjs
(cd apps/collie-web && for f in test/*.browser.mjs; do node "$f" || exit 1; done)
```

可設定 UI_SCREENS 為測試目錄下的絕對路徑保存畫面。對齊測試涵蓋兩站入口、登入、工作區與導覽。另驗 Airedale 焦點、刪單、長清單相簿、游標翻頁、失敗重試及跨專案失權，Collie 角色、鍵盤分頁、看板衝突、代理、驗證與保存。這些命令獨立於 make verify 和 make e2e。

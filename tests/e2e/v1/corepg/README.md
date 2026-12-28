# R11-01 隔離 PostgreSQL 專項

從儲存庫根目錄執行。需本機 Docker、Python 3、已快取的 Go 1.27.4、模組與下列兩個映像。每行可單獨重跑，失敗即停。

```sh
unset GOROOT
qa=tests/e2e/v1/corepg/run.py
python3 "$qa" scope management
python3 "$qa" identity vault
python3 "$qa" accounts
python3 "$qa" ticket queue
python3 "$qa" native-crud native-sync
```

| 矩陣 | 組別與證據 |
| --- | --- |
| V05、V06 | scope 驗 Airedale 跨庫拒絕與租戶隔離。management 驗 Collie 指紋、交易範圍、連線、工作區與範本邊界。兩組都重啟並再跑 migrate validate。 |
| V06 | identity 驗本機身分、合成 OIDC 與權限。vault 驗金鑰輪替與資料隔離。 |
| V07、V08 | 整併 API 改用 [test.sh](../../../../services/airedale/internal/api/test.sh)。accounts 分庫跑兩服務原管理命令的 CHECK，含首次建帳競爭、救援及稽核。 |
| V09、V10 | ticket 跑 TestFreshV09。queue 的競領、租約及收據在 integration/airedale 的 TestFreshWorker，使用兩個 goroutine 與傳輸替身。 |
| 附帶入口 | 原腳本帶入的 R5 TestNativeCRUD 與 TestFreshNativeSync 各需空庫，拆為最後兩組，獨立計分。 |

每組每服務新建 postgres:16.11-alpine 匿名卷，沿用 deploy/r2 角色及本版 V1。flyway/flyway:13.13.0 共用 PG 的 none 網路，禁止拉取、無發布埠。僅使用合成資料。原版 Go 測試以 go test -c 交叉編譯，每次執行一次。identity、vault 測試內的 go build 由容器腳本核對參數並複製本次預編譯的對應程式。管理種子與帳號 CHECK 直接讀原腳本的 heredoc，無清卷步驟。

每服務輸出一行去敏 JSON，依 sha、group、service、stage、passed、result、container、volume、stopped 索引。只計 run.py 的 CASES 清單。跳過、漏跑、重複、非零退出或未確認停止均不得通過。失敗依 stage 定位，重跑另建新庫。保留停止的容器及卷，勿散布原始日誌、環境或卷內容。

Q67 首次建帳需要獨立驗權。僅 identity（collie-admin）與 vault（TestVault 直接呼叫 identity.Bootstrap）由執行器建立 fixture_ops，加入該服務的 account_ops 群組。accounts 的原版 CHECK 自建 synthetic，驗證未授權、授權與撤權，勿預先授權。其餘組別不建立維運角色。

## 本卡乾跑索引

基準 `19c2b5060cb1532dbe0855cfb37b4e24d5726553` 加本目錄工作版。Go 1.27.4，Linux arm64。首次建置選到舊版 Go，固定離線工具鏈後重跑。

- identity / collie 通過 TestPassword、TestIdentity，無跳過。容器 5d1f5a271d55 已停止，保留卷 52d3858f84de40b4fa2a605ee1de0e83ed3af1b23be9355eb9a1dbdeb1d575cc。
- 其餘僅離線編譯，未判定 PG 通過。正式 RC 由獨立 QA 同版重跑。

RC2 修正自驗以 `2bb31d8dbb96a6b5349d54bc15156254093e7af8` 加本目錄工作版執行 `python3 tests/e2e/v1/corepg/run.py vault`。TestEnvelope、TestVault 均通過，無跳過。容器 81e574cc8dae 已停止，保留卷 1757bde3868ba2cb872b3a3d7455fac4751f7ed7c6d7fd71296becf92d72d988。其他組別僅核對程式與環境需求，未重跑。

本入口未串入 make e2e。三庫聯驗、Receiver、錯版與越權故障注入全矩陣、外部 IdP、真物件儲存、瀏覽器、獨立 CLI／MCP、雙程序重啟對帳與跨服務實站仍需另驗。帳號專項不代表 V08 或 V21 完成。

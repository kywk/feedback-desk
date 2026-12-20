# R8-QA｜V17 T20 獨立驗收（私人交接）

2026-12-20 · **原基準到期分類未通過，修正版停止路徑複驗通過。**

- 原基準及受測版本 `98278894b75151e0de3f671385699ef49418fbdb`，修正版 `5df38bfb1e9463fff6d3d8fcee080c42cb491246` 以 `git archive` 展開私人副本。修正版未重跑 PG，既有 T20 repair Go 檔及其測試經版間比對一致。
- 契約為 [R8 1.0.0](../../../contracts/agents/R8.md) T20，依 [V17](../tasks/R8.md) 驗整組授權、嘗試、期限、停止與回收。Go 1.27.4（darwin/arm64）、Docker 29.8.2、PostgreSQL 16.11-alpine、Flyway 13.13.0、固定 Runner 映像 `sha256:d1bc0f00c05a24cd683dedbfc646002be4721ad993f09ea3f3188e55c2bfe319`（linux/arm64）。解除 GOROOT，Go 與映像皆用離線快取。

## 原基準 PG 及隔離驗證

原腳本 `sh internal/repair/test-postgres.sh all` 經全新 PG、Flyway V1 migrate/validate 後通過 9/9（pass、multi、drift、limit、revoked、unknown、cancel、takeover、scope）。實際 RLS 交易、queue、workflow.Reviews 與 agent.Store 使用合成資料，來源授權證明、RD、Runner 和監督證明使用替身。

私人 Go overlay 僅擴充測例，第二座全新 PG 補驗 7/7。

| 情境 | 預期及實測 |
| --- | --- |
| 整組、跨庫上限 | 政策 5 次、60 分鐘時仍各庫三次，兩筆不同 RD、六個不同 attemptId、同一 `repair.begin` 及相同期限（起點加 30m0s），兩庫皆 reviewing 後才排一筆 review。 |
| 缺一庫核准 | handoff/blocked，0 repair task、RD、Runner、review；舊方案失效。 |
| Reviewer 撤權 | 真實刪除合成 Reviewer 角色後，兩庫 blocked，0 RD、Runner、review。 |
| 第二庫撤權 | 第一庫在途時新增第二庫的 deny 規則版，心跳於 1.13 秒情境中取消 Runner context，Inspect 1 次，注入的晚到完成結果未落盤；兩庫 reconciling/blocked、0 review，第二庫未派送。 |
| 持久期限 | 合成已過 31 分鐘的 `repair.begin` 事件後重建 Store，兩庫 blocked，0 RD/Runner，新起點未重置。 |
| 次數耗盡 | 政策允許 5 次仍於第 3 次失敗後 handoff；更嚴政策 2 次、RD 剩餘 8 分鐘時計 2 次、同一期限（約 7m59.958s）。 |
| 停止與封鎖 | 原腳本另驗基底漂移、越界、接手、失權、未知回收與 RD 取消收據；失效均無可採納之晚到嘗試。 |

`TestSharedDeadline`、`TestSupervisorEvidence` 及 Runner 的 `TestPrepare`、`TestRefusal`（14 項）、`TestStrict` 通過，涵蓋第四次、31 分鐘、工具及網路、越界、連結、測試/設定弱化、錯誤基底、竄改、缺證和未回收拒絕。

## 原基準真實離線 Runner

`LIVE=1 go test -count=1 -v .`（repairsandbox，私人 overlay 僅加證據斷言及紀錄）在固定映像無容器時執行。新容器固定 `network=none`；直接 Runner 的額外成功案例亦實驗 UID 65534、只有 lo、socket 不存在、根檔案系統拒寫。

| 案例 | 觀察結果 | elapsedMs | 回收 |
| --- | --- | ---: | --- |
| 修復通過 | passed，unit/regression 通過，`src/filter.go` 改為 `return x` | 11090 | true |
| 測試失敗 | failed，unit 通過，regression 失敗，`return x*2` | 9264 | true |
| 主動取消 | cancelled，觀察到執行中容器並以完整 ID 確認消失 | 543 | true |
| 四秒期限 | **cancelled，預期 timed_out，測例失敗** | 4053 | true |
| 拒絕變更 | blocked，注入測試宣告的補丁遭拒 | 168 | true |

`TestDenied`、`TestStrict`、`TestEvidence` 均通過。四秒期限另外複驗三輪（3992、3995、3972 ms），結果依序 cancelled、timed_out、cancelled，合計四輪三次分類失敗。三輪追加測試均續驗 Inspect、無封存、原檔及回收通過。獨立 Runner 的四秒到期則正確 timed_out（4201 ms），回收為 true。

到期分類競態位於 Adapter 同期截止時間的 SIGTERM（[runner.go](../../../services/collie/internal/repairsandbox/runner.go#L37) 與 [launch](../../../services/collie/internal/repairsandbox/runner.go#L74)）及 Runner 的取消優先判定（[main.go](../../../runtimes/repair-runner/main.go#L94)）。原基準尚無法穩定區別到期與主動取消。

成功與失敗案例的 diff、report 原始位元組已擷取並重算 SHA-256，與 Runner 輸出一致。成功 diff `269f7af56d14975b8ea09654170f90c5cbe0b165d888d64863d7d3fbd4437b7d`、report `0fd6e86b6e8916aab57fa7210291b337d1ce98c6fac7e2e25b21635d2aeab07d`。失敗 diff `835fc99c773183d4ef86457f9007c0bfdcbeaf06fabb4540c8532abf10c16ff1`、report `4579d2c426ddbca9cc2cd99031ddd09dd272ddbaba62f63470dd959ce88c1278`。

## 修正版限定複驗

在 `5df38bfb1e9463fff6d3d8fcee080c42cb491246` 的封存來源中，`TestStopResult` 與 `TestSignalAtDeadline` 通過，含到期訊號競態、提前取消後清理跨期限及回收缺證拒絕。於 repairsandbox 執行 `LIVE=1 go test -count=4 -v -run '^TestLive$/^(cancelled|timed_out)$'`（私人證據 overlay），結束碼 0。

| 輪次 | 主動取消（ms） | 四秒期限（ms） | 回收 |
| --- | --- | --- | --- |
| 1 | cancelled 1047 | timed_out 4161 | 兩者 true |
| 2 | cancelled 708 | timed_out 4035 | 兩者 true |
| 3 | cancelled 802 | timed_out 4080 | 兩者 true |
| 4 | cancelled 1707 | timed_out 3913 | 兩者 true |

八次皆無變更路徑、通過檢查或封存摘要；Inspect 通過。四次取消逐一核對實際容器完整 ID 消失，測試結束時同映像容器數為 0。兩份合成原檔在所有八次前後一致，`src/filter.go` SHA-256 `30a8bedc9c8cf9824c36955602f19a5f9ac2799c930dc97e4fb8f0cfdf9a9d0f`、`src/filter_test.go` `6e5ef41ed7bf944003e939b94e6a0f87fa27d6e551e3e45bdf746ed77355ad4a`。原先到期分類阻擋項已取得修正版複驗證據。

## 私人證據與資源

私人目錄 `/private/tmp/airedale-r8-v17-qa.kKkeoxER/`（0700），下列路徑均相對於該目錄。

| 路徑 | 內容 |
| --- | --- |
| `pg-none-qxogi3dv/postgres.log`、`pg-none-0hctze37/postgres.log` | 原腳本及七情境補驗，兩次退出 0，Flyway V1 通過。各目錄 `isolation.log`、`relay.log`、`remaining.log` 確認 network=none、loopback 轉接結束及容器數 0。 |
| `run-pg-none.py`、`none-bin/docker`、`pg-overlay.json`、`store-v17-probe_test.go` | 私人重現入口與額外斷言。原腳本經 Docker exec 本機 loopback 轉接重跑，未更動原檔。 |
| `logs/postgres-internal-network.log`、`logs/pg-internal-retained.log` | 初次預設位址池已滿；新 internal /28 網路上 Flyway 通過但 Docker 無發布埠，腳本退出 1。僅本次初驗容器 `a43847c009ef` 已停止並保留庫、卷及隔離網路供查核。 |
| `logs/repair-unit.log`、`logs/runner-refusal.log`、`logs/runner-direct-live.log` | 上限、監督證明、拒絕與直接 Runner 驗證。 |
| `logs/repairsandbox-live.log`、`logs/runner-timeout-retry.log`、`logs/*preflight.log`、`evidence/{passed,failed}.{diff,report}` | 原基準真實執行、失敗、重試、回收及原始合成差異報告。 |
| `fixed-5df38bf/src/`、`fixed-5df38bf/adapter-overlay.json`、`fixed-5df38bf/run-fixed-live.sh`、`fixed-5df38bf/logs/{version,stop-unit,live,preflight}.log` | 修正版私人封存、焦點複驗命令、四輪結果與回收證據。 |

## 待驗及交接

- 30 分鐘以持久起點、縮短期限與實際四秒 Runner 驗上限行為。完整 30 分鐘牆鐘實跑及節點硬中斷復工待驗。
- PostgreSQL 及真實 Runner 的證據分屬兩個執行入口。正式 cmd 注入、正式 Objects 後端、真實來源/RD 動態驗權及串接另卡，V18/T21 不在本次範圍。修正版僅限定複驗停止路徑，整個修正版整合版重跑由後續整合驗收負責。
- 外送 0、既有資料未改。僅留下本機 QA 報告及私人去敏證據，原基準工作樹程式碼維持受測版本。

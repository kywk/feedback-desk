# R9-QA｜整合獨立驗收

2026-12-20 · **修正版根測試及管理、工作程序編譯通過，V19、V20 仍有整合待驗。**

- 初驗基準 `ff5839c18bb07dc135d5795bc9eec1ac7323ec80`。複驗 `c2a62558f974a8bf044b00ce9237b9d682aa52c4`，以 git archive 展開新私人來源副本。兩版鎖檔與工具鏈設定一致。
- R9-QA 獨立驗收，[R9 契約 1.0.0](../../../contracts/agents/R9.md)、[V19、V20](../tasks/R9.md)。Go 1.27.4、Node 22.23.2、pnpm 11.25.0、Docker 29.8.2。PG 16.11-alpine、Flyway 13.13.0。
- unset GOROOT、GOPROXY=off，使用私人 HOME、離線依賴副本與合成資料。首次 `pnpm install --offline --frozen-lockfile` 缺 devtools-protocol 完整 metadata，兩版以相同鎖檔加 `--trust-lockfile` 安裝成功。供應鏈 metadata 重新驗證待驗，鎖檔未修改。

## 命令與結果

| 受測版 | 命令 | 實測 |
| --- | --- | --- |
| ff5839c | `make test && make e2e` | 退出 2，停在 test-collie；根契約通過 129 operations、4 roles、ticket events。 |
| ff5839c | `go -C services/collie build -o <私有目錄>/ ./cmd/...` | 退出 1，見下列編譯缺陷。 |
| ff5839c | 獨立 `make e2e` | 退出 0。新建 network=none PG、唯一成功 V1，R3 建單、認領、交接、報案人拒權 403、確認及結案通過。腳本停止本次 PG 並保留卷。 |
| ff5839c | `node contracts/agents/r9.verify.cjs`、Collie client `check:generated` | 均退出 0。 |
| ff5839c | `make build-collie-cli build-collie-web`、R9 CLI 定向既有測試、Collie Web 既有測試 | 均退出 0，CLI 1/1、Web 21/21。collie-attest 個別 Go 編譯亦通過。 |
| c2a62558 | `make test` | **退出 0**。根契約、62 個 Go 套件回報 ok，workspace Airedale Web 19/19、CLI 1/1、Collie Web 21/21、CLI 4/4；舊版 worker 348/348、CLI 60/60。 |
| c2a62558 | `go -C services/collie build -o <私有目錄>/ ./cmd/collie-management ./cmd/collie-worker` | **退出 0**，兩個執行檔皆產生。 |

初驗編譯缺陷已通知 PM，修正版根測試確認解除。

- `internal/resolutionconfig/stop.go:57` 缺 QAKey 的 Subject 參數。`worker.go:44` 引用不存在的 verificationproof.QAKey，`config_test.go:131` 同樣引用舊名稱。
- `internal/resolution/postgres_test.go:8,25` 重複匯入 errors，使 TestComposition 無法編譯。

## 修正版接線核對

- **V19 自動續查仍缺接線。** `internal/verification/service.go:84–109,184–187` 同鍵重試回既有收據，首次 Verify 才呼叫 Engine.Resume。正式 Go 程式僅此一處呼叫 Resume。`whippet.go:153–155,180–190` 的 Run 未終態或 QA 尚未確認會保留 reconciling，需後續續查。既有 PG 測試才有直接 Resume 呼叫。
- 續查接點在 `cmd/collie-management/auto.go:14–23`（目前只有 verification-stop，再委派 invitations、source-response）。應由受控續查命令／排程，透過 `internal/resolution/worker.go` 同域驗權與 `register.go:68–85` 的組裝引擎，依原驗證收據、工程師 Scope、Subject、有效租約及簽署觀測呼叫 Resume。已開始的 Run 沿原鍵 Lookup，QA 沿原鍵 RecoverQA。
- 邀驗已有 `cmd/collie-management/worker.go:54–98` 接入 case.invite Dispatch、Airedale 查回及 Jira/GitLab Writer，並支援簽章 source-response。修正版編譯與 HTTP/CLI 替身驗證通過，實際收據與送達待 PG 專項。根 Makefile 的 collie_commands 仍缺 collie-attest。
- V20 的 `cmd/collie-worker/main.go:78` 已接 ComparisonFromEnv。若舊任務尚忙，`internal/cases/lifecycle.go:158–171` 產生 case.reclaim 後留 handoff，仍待回收端消費事件並以原參數重試 Reopen。以上為源碼核對，動態結果待驗。

## 待驗及放行

- 依 PM 最新分工，V19/V20 的 PostgreSQL 專項交由既有驗證者持續執行，本 QA 未重複啟動。根 make test 內含環境旗標未啟用的 PG／實機案例，不能據此記為通過。
- 根 make e2e 目前僅接 R3，修正版按指示只複驗 make test 及管理、工作程序編譯。R9 逐庫部署、Whippet Run／attempt／產物、QA、逐單邀驗、關單隔離及重分析的完整本機整合，Chromium／WebKit 介面與實站仍待獨立證據。實際來源、模型及 Whippet 外送均為零。
- 私人日誌目錄 `/private/tmp/airedale-r9-join-qa.o2Ve5mk1/logs/`（0700），重現證據為 `root-test-e2e.log`、`collie-build.log`、`e2e.log`、`recheck-root-test.log`、`recheck-command-build.log`、`r9-*.log` 及兩版離線安裝日誌。交付僅此去敏報告，原工作樹保留初驗 SHA。
- `git diff --check`、報告候選機密掃描通過，無暫存或提交。

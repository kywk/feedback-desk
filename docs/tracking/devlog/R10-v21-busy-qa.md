# R10-QA｜V21 鎖競爭稽核獨立複驗（私人交接）

2026-12-20 · **PASS，R10-02 的 V21 稽核缺口複驗通過。** [前次驗收](R10-v21-qa.md) 的兩筆 `ops-busy` 拒絕缺 SHA，本次兩站拒絕及新增的 `local-busy` 拒絕均留下可信完整 SHA。首帳唯一性通過，已停機留卷。

- 負責人 R10-QA（GPT-6）。基準及受測 SHA `b972c1233d899299b2404caf28e918f69691970e`。起始工作樹乾淨。[R10 V21](../tasks/R10.md)、[部署契約](../../../deploy/v1/README.md)、[受控維運](../../deployment/operations.md)、[帳號](../../deployment/accounts.md)。
- macOS 27.3 arm64、Node 22.23.2、pnpm 11.25.0、Go 1.27.4（unset GOROOT）、Python 3.13.15、Docker client/server 29.8.2、Compose 5.5.0。
- 執行 `scripts/release/build.sh b972c1233d899299b2404caf28e918f69691970e`，由 Git archive 及指定 pnpm 離線快取的新副本建置。實際 `pnpm install --offline --frozen-lockfile` 通過 131 筆政策檢查、76 套件重用、下載 0。Go 使用本機檔案 proxy。建置 exit 0。layout 1、Linux arm64、19 項白名單產物、66 個發行檔逐項重算摘要通過。Manifest SHA-256 `8f8ffc1d7cee07fecd4c4d75b9cff078a4ad7fe8927fb122ce7c7ac1f7713001`，Airedale／Collie／Integrations OpenAPI 1.1.0、Agent 契約 1.0／1.0.0、事件 1.0。完整映像 ID 及契約版本見 `evidence/manifest-summary.json`。

## 本機整合複驗

執行 `make up-all RELEASE_DIR=dist/v1/b972c1233d899299b2404caf28e918f69691970e/linux-arm64`，exit 0。新 run ID `396385a3a3728b715fe3e4d1`，infra 加 airedale、collie、receiver Profiles，三庫完成 V1 初始化、雙站基礎及 HTTP 就緒檢查。實際核對新卷建立時間、網路完整 ID、容器 ID、鎖版映像與本次所有權標籤。資料網路 internal、masquerade 停用、發布埠僅動態回環。兩站原庫 users、organizations、bootstrap 稽核各為 0，V1 歷史成功且唯一。私有初始化 journal 的 run、SHA、manifest 摘要、卷、網路及 PG system identifier 與實際資源吻合。

每站分別以真實 `scripts/ops/v1.sh bootstrap RUN SITE LOGIN` 啟動兩筆不同的合成帳號請求。第一筆發出 started 稽核後保持密碼 stdin 開啟，第二筆立即進入並於第一筆仍執行時退出。再透過私有管線送入第一筆密碼，等候成功終結。兩筆重疊且共用真實維運鎖。外層成功各為 started/success 同 request ID，競爭拒絕各僅追加一筆 denied。

| 站台／操作 | 退出碼 | 拒絕原因與 request ID | 實際結果 |
| --- | --- | --- | --- |
| Airedale bootstrap × 2 | 0／1 | ops-busy · `8d032455-a7d2-4749-8067-abbad539b63a` | users 0→1、organizations 0→1 |
| Collie bootstrap × 2 | 0／1 | ops-busy · `32f7bfa3-5b22-4ed5-a8d7-08d314930a5c` | users 0→1、organizations 0→1 |
| 持有 local.lock 呼叫 backup | 1 | local-busy · `50d23ce8-a552-4e64-9a20-97c261fcd2fb` | 狀態位元組及雙庫首帳／稽核觀察值一致，無備份及停領標記 |

三筆拒絕的實際 `sha` 皆為 `b972c1233d899299b2404caf28e918f69691970e`。以新發行包的實際 digest、state 的 run/owner/project/scenario/releaseDir、manifest SHA 及初始化 journal 獨立對帳。核對 stderr request ID 與稽核一致，run ID、操作者 UID、動作、目標、起訖時間、denied、reasonCode、exitCode 均完整。共 13 筆 ops 稽核（初始化 6、bootstrap 6、backup 拒絕 1）全數綁定同一 SHA。

兩站各有一位 platform admin、一筆組織成員及一筆 recorded 的 `system_audit.bootstrap`。以 PG 角色 OID、資料庫使用者 UUID 關聯及去敏 trace hash 查核成功的實際落盤、組織 UUID 輸出亦與資料庫摘要相符。競爭輸家無額外帳號／組織。成功 request ID 分別為 `b71746b2-d6ed-4659-834f-919e645c1125`（Airedale）與 `33eef88f-eaa6-4878-beaa-ec4281aab842`（Collie）。

`local-busy` 使用本卡私人 QA 行程持有新 run 現成的 `local.lock`（fcntl 排他鎖），呼叫真實 `scripts/ops/v1.sh backup RUN`，未提供保管金鑰。入口立即拒絕，僅新增一筆對應稽核。檢查 state 未變、無 recovery-hold、無備份目錄、雙庫只讀觀察值相同。此項為鎖競爭路徑的受控複驗。

## 停機及證據

執行 `scripts/release/local.sh stop 396385a3a3728b715fe3e4d1` exit 0。私人探針 `busy_qa.py probe` 與 `busy_qa.py final` 各 exit 0。最終 phase=stopped、endpoints 空、執行中容器 0，原 9 容器、5 卷、8 網路完整識別相符並保留。發行 66 檔及 manifest 摘要再核對通過。全程使用本卡新資源與合成資料，維持隔離。無真實外送。

私人目錄 `/private/tmp/airedale-r10-v21-busy.bZFrXT0R/`（0700）。證據索引如下。

- `evidence/manifest-summary.json`、`resources-ready.json`、`empty-databases.json`（發行、資源、兩站空庫及 V1）。
- `evidence/airedale-race.json`、`collie-race.json`、`local-busy.json`、`ops-audit.json`（退出碼、時間線、SHA、去敏 DB 稽核及對帳）。
- `evidence/probe-result.json`、`final-resources.json`（複驗與停機保留結果）。
- `logs/release-build.log`、`up-all.log`、`stop.log`、`build-tmp/airedale-v1-build-g8r3ff8f/build.log`、`busy_qa.py`（私人建置、生命週期及重現探針）。新 run 的私有復工資料留於工作樹忽略的 `.feedback-desk/v1/396385a3a3728b715fe3e4d1/`。

前置預設沙箱拒絕本機 Docker socket（exit 1），使用受審查本機權限排除，其後建置、up-all、探針及 stop 均 exit 0。

## 未驗與提交範圍

本卡只複驗鎖競爭的可信版本稽核及首帳唯一性。其他 V21 情境（其餘組合、錯版、復工、CLI／救援及觀測）沿前次報告追蹤，未在此 SHA 全量重測。錯誤歸屬或 manifest 的拒絕歸因亦未注入重測。當次 pending 為 collie-vault 授權實際操作、collie-worker、collie-native、receiver、dmz-egress。備份／還原的實際資料操作、V22、外部實站及 RC 另驗。先前唯一稽核缺陷可關閉，其餘待驗維持原驗收責任。

唯一提交候選 `docs/tracking/devlog/R10-v21-busy-qa.md`，同份私人報告 `report.md`、完整提交訊息 `commit-proposal.txt` 置於上述私人目錄。程式碼與前次報告均未更動。

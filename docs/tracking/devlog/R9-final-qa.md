# R9-QA｜V19、V20 整合複驗（私人交接）

2026-12-20 · **R9 阻擋。** 原基準的 T23 V19、審核端與 Web 六組通過。HTTP 組裝測例無法編譯，限定診斷另確認外部雙單關聯阻擋。實站證據待驗。

- 負責人 R9-QA（GPT-6）。受測完整 SHA `76d9a30ad91d660642259da3126579bd3592d133`，工作樹起始乾淨。[R9 1.0.0 契約](../../../contracts/agents/R9.md)、[驗收卡](../tasks/R9.md)。
- 環境 macOS 27.3 arm64、Go 1.27.4（解除 GOROOT、GOWORK=off、GOPROXY=off、GOTOOLCHAIN=local）、Docker 29.8.2，固定 PostgreSQL 16.11-alpine 與 Flyway 13.13.0 linux/arm64 快取映像，逐次使用空庫、V1 migrate/validate、T21 disconnect 雙庫合成前置。
- PG 腳本經私人 `run-pg.py` 使用 network=none、共享 PG 網路命名空間的 Flyway 及 127.0.0.1 Docker exec relay。Web 取同 SHA 的私人 git archive，瀏覽器以禁止 IP 外連的 sandbox-exec 執行。外送 0。

## 原基準執行結果

Go 命令均自 `services/collie` 執行。證據目錄見下節。

| 範圍及命令 | 結果及證據 |
| --- | --- |
| R9 契約 `node contracts/agents/r9.verify.cjs` | 通過，正反例符合 schema。 `logs/r9-contract.log` |
| V19、V20 HTTP `sh internal/verification/test-postgres.sh composition` | **失敗，exit 1。** Flyway、T21 前置通過。TestComposition 編譯報 `errors redeclared in this block`。 `composition-original/test.log` |
| T23 V19 `sh internal/verification/test-postgres.sh` | **通過，exit 0。** TestV19 及五項竄改／失權子測試全數通過。 `v19-original/test.log` |
| 審核端 `sh cmd/collie-attest/test-postgres.sh` | **通過，exit 0。** TestAttest、TestRefresh、TestDecode 3/3。 `attest-original/test.log` |
| Web `pnpm install --offline --frozen-lockfile`、`make build-collie-web`。於 apps/collie-web 執行 `node test/resolution.browser.mjs` | **通過，exit 0。** Chromium、WebKit 各 375、768、1280px 6/6。 `logs/pnpm-install-verified-cache.log`、`logs/web-build.log`、`logs/web-browser-final.log` |

**V19 本機 PG 與替身證據**

- 缺庫、錯版、缺／舊 ETag、CI 綠燈不足、實測早於部署、缺覆蓋及摘要漂移均依測例拒絕。人工通過後有兩筆驗證，改綁定、拒權及新 inconclusive 封鎖舊證據。合成版本 `01a291a0-73d4-7111-9f07-8c3ecf40a7c8`、proof `01a291a0-73d4-7117-97ff-188c925f7e30`、部署摘要 `sha256:7bd6dda4a7c62404d1a15c1689abe671ac57c8f0f1606fe477dcf00e3992b4b1`。
- 合成 Whippet Run `run-list`、`run-detail`，R6 Dispatch/Apply 實寫 QA 收據並按 QAKey 查回。模擬 ACK 遺失後維持 reconciling，查回變 recorded。兩項測試的 Start 計數為 2、QA 呼叫 1 次，Gate 通過四筆驗證，證據摘要 `sha256:01f5ceec6d14e112ef861a86c2c18e7b2302ca310bd637e4658afb67754f354a`。proof substitution、authorization、usage、lease、grant 五項竄改均阻擋，取消未確認、QA 撤銷、部署回退及 MR 收據竄改均拒放行。
- 審核端 `issue()` 搭配記憶體 HTTP 路由與真實 collie_app 交易，拒絕舊版本、部署前人工證據、異內容原鍵、錯發行／摘要、缺 reviewer 或 developer、撤除 comment 權限及重複核准。合法邀驗經 Dispatch 只產生一則已確認公開留言及一筆送達收據，三項核准稽核均對應證據。這是合成內建來源的本機證據。

**Web 回歸**

Node 22.23.2、pnpm 11.25.0、Vite 8.0.16、Playwright 1.65.1、Chromium headless shell 159.0.8154.6（1255）、WebKit 27.2（2388）。私有複製套件 store、指定 metadata 快取 `/private/tmp/r10-meta.R84Hdg/reuse/pnpm/v11/` 及 pnpm 既有同鎖檔查驗快取，安裝 336 套件、下載 0。保留 frozen lockfile 與原查驗政策。metadata 單獨重試缺 devtools-protocol 完整紀錄，使用 pnpm 正常已驗鎖檔快取後通過（記錄顯示四小時前已完成套件政策查驗）。

| 引擎 | 375px | 768px | 1280px |
| --- | --- | --- | --- |
| Chromium | PASS | PASS | PASS |
| WebKit | PASS | PASS | PASS |

以實際瀏覽器和攔截的 API 合成回應驗解除關聯、人工實測、邀驗 payload、強 ETag、三個唯一操作鍵、412 清除過期表單、唯讀與 reporter 授權、鍵盤 Enter、原生選擇及水平溢出檢查。六組無 pageerror。

## HTTP 限定診斷（每列全新 PG）

私人 Go overlay 僅供定位，產品及工作樹測試原檔皆以指定 SHA 為準。以下結果另列。

| 模式 | Overlay 與觀察值 | 證據目錄 |
| --- | --- | --- |
| 預設 builtin | 僅移除重複 import，PASS。A/B 共用修復、逐單部署／人工證明隔離、混證拒絕、解除 B 後 A 證明不變。A 邀驗無重送、工程師拒答、授權失效拒答、報案人結案及重開 i2/handoff。 | `composition-overlay-builtin/` |
| revoked | 同一 import 修正，PASS。撤除必要庫 grant 後清除可見驗證組合，原操作鍵寫入回 403。 | `composition-overlay-revoked/` |
| external、unresolved | 同一 import 修正，FAIL。兩路均在 GET 第二單 resolution 預期 200、實際 404。 | `composition-overlay-external/`、`composition-overlay-unresolved/` |
| external | 另讓合成 reader 正確回傳 B 的快照，GET B 通過，POST case-links confirm 仍 404（預期 202）。 | `composition-b-fixture-external/` |
| external、unresolved | 限定 A 單，略去共享 B 的準備與斷言，保留 A 原測例部署、邀驗、遺失 ACK、查回與回應斷言。兩路 PASS。外送替身呼叫 1 次。重播接受、異內容鍵衝突。resolved 關閉後重開、unresolved 更新輸入均為 open / revision 2 / handoff，acceptances 各 1。 | `composition-single-external/`、`composition-single-unresolved/` |

## 缺陷與解除條件

1. **組裝測例編譯阻擋。** `services/collie/internal/resolution/postgres_test.go` 第 8、25 行重複匯入 errors。保留原版失敗，需原卡修正後重跑。
2. **外部雙單替身不符。** 同檔第 161～174、407～409 行，B 的外部單號與報案人為 b，reader 永遠回 A。`internal/resolutionapi/access.go:135` 正確拒絕不符來源。需逐單合成快照。
3. **組裝缺相關外部單觀測。** 修正 B 替身後，同一工程師仍無法確認已含 A 的案例。 `internal/resolution/register.go:116–121` 與 `internal/resolutionapi/access.go:29–41` 只准當前主單觀測。`internal/cases/service.go:229–245` 驗所有既有成員而拒讀 A。T22 共用案例及 V20 外部雙單受阻。需在交易外取得各相關原單的操作者授權觀測，再於鎖內逐單重驗。維持失權／漂移拒絕，重跑雙單及四條 composition 路徑。

## 待驗與私人證據

- V19 受控實站 Airedale、Jira／GitLab、真實 MR／部署元件與版本、Whippet 已發布測試／attempt／產物及 QA 實際工作人員、真實邀驗送達與正式程序設定仍待驗。審核端為 issue 函式／HTTP 替身測試，正式 collie-attest 命令與受控帳號待驗。
- V20 外部雙單共用與獨立結案仍阻擋。builtin 診斷在結案前已解除 B，尚無兩單保持關聯時只結 A 的組裝證據。獨立 cases/TestV20 與 Config.Analyze 接通 AI 比對前輪並再次派工未在本次指定入口複驗。跨工作區、其他來源的真實驗權與事件待驗。
- Web 本次限新 resolution 操作與合成 JSON。全站附件／草稿／看板等回歸、控制項逐列高度、完整按鈕不換行及 Esc 互動未由本測例逐項驗收。完整 e2e、全庫、真實外部環境及 RC 待其他卡。

私人目錄 `/private/tmp/airedale-r9-final-qa.2tLPg225/`（0700）。每組 PG 有 `test.log`、`result.json`、`resources.log`。`logs/composition-*.diff`、各 overlay JSON 及測例副本可重現。原始前置紀錄含三次資源 inspect 格式錯誤（各新容器保留），其後正常測試均通過 V1 前置。Web 初次快取路徑不符、metadata 缺項與沙箱 Mach port 啟動拒絕留於 `logs/`，最終原測例 exit 0。Docker 只核對本次 13 座新 PG，成功的 6 座和匿名卷已回收、其餘 7 座已停止並保留其卷，皆 network=none。詳 `logs/resource-audit.log`。本報告為唯一提交候選，證據檔及完整提交訊息（`commit-proposal.txt`）留私人目錄。

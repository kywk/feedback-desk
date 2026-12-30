# R11-01 · T26 同版驗收與證據索引

> **歷史文件，指令多已失效。** 現行測試見[驗證規則](../../.agent-rules/verification.md)。`tests/e2e/v1/accept.py` 仍會讀取本頁的表格，因此保留原文。本頁保留 R 系列回歸步驟與證據。雙站發行及三庫初始化入口已退役。整併版依 [U 系列驗收矩陣](../tracking/acceptance-u.md)及 [V1 部署契約](../../deploy/v1/README.md)驗收。

設計基準 `19c2b5060cb1532dbe0855cfb37b4e24d5726553`。本表補充[原矩陣](../tracking/acceptance-matrix.md)的操作與必留證據，兩者由入口合併。歷次 [R2～R9 devlog](../tracking/devlog/) 只供定位反例。[T26](../tracking/handoff/tickets.md) 的正式候選由 R11-02 凍結，另派 R11-QA 驗收。

## 離線入口

根目錄執行。`plan` 不需依賴、Docker 或發行包。`init` 與 `check` 限乾淨候選工作樹，需先由發行工程依 [BUILD](../../scripts/release/BUILD.md) 以 `scripts/release/build.sh "$sha"` 產出同版 Linux arm64 包。`sha` 由 QA 從凍結紀錄獨立取得，`private` 指向本次新建的樹外私有父目錄。勿使用舊 run。

```sh
unset GOROOT
export GOPROXY=off GOSUMDB=off npm_config_offline=true
tool=tests/e2e/v1/accept.py
python3 -IB "$tool" plan
python3 -IB tests/e2e/v1/test_accept.py
```

```sh
: "${sha:?需完整候選 SHA}" "${private:?需私人目錄}"
release_dir="$PWD/dist/v1/$sha/linux-arm64"
folder="$private/r11"
python3 -IB "$tool" init "$sha" "$folder"
# QA 按下表執行、填寫及封存後再查核
python3 -IB "$tool" check "$sha" "$folder"
```

入口核對發行包逐檔 SHA-256 與檔案集合，產生與查核索引，不會執行表內命令、開服務、連站或寫入核准。`index.json` 的 `rc` 鎖住 SHA、manifest SHA-256 與 contractVersions（本基準三份 OpenAPI 1.1.0、Agent operations 1.0），`plan` 列出原卡、操作、必留證據及回歸。`cases` 每個環境一筆。不得刪列或跨版套用。每次複驗另建新目錄，保留首敗及修復 SHA，回連原報告編號。

- `PASS` 全部正反例及回歸符合預期，`FAIL` 有觀察差異，`SKIP` 未執行，`BLOCKED` 前置、授權或證據不足。後三者填 `reason` 含解除條件及責任卡。單列依 FAIL、BLOCKED、SKIP、PASS 優先彙總，逐環境仍列原狀。V23 依賴 V01～22，V24 再依賴 V23。check 回傳 1 有失敗、2 缺件、跳過或阻擋、0 僅索引完整。
- 已執行填 `owner`、`setup`（時間、工具版本、隔離 run、角色與前置）、`operation`（實際命令或 UI/API 步驟）、`positive`、`negative`、`regression`（預期對觀察、首敗與複驗）。實站另填 `authorization` 核准編號。每筆附同目錄 `<case>.md`，首行以單一空格串接 case、sha、manifest 三個欄值，次行起放去敏紀錄、證據編號及摘要。將 `shasum -a 256 "$folder/$case_id.md"` 首欄填入 `evidence_sha256`。勿放密鑰、可用網址、私人原文或附件。工具只驗識別、欄位及摘要，真實性、授權有效性、映像與發行白名單比對及結論由 QA 審閱。
- contract 是契約，local 是本機整合，synthetic 是合成替身，authorized 僅另獲授權的實站，均使用合成案件。缺任何一站不得簽完整 V1。`ui` 展開 Chromium、WebKit 各 375、768、1280px，逐一執行[全部介面回歸](../requirements/acceptance.md)，附畫面、同高與換行量測、焦點順序、客戶 HTML/JSON 與附件拒讀。`sites` 展開 Jira Cloud/DC、GitLab.com/Self-Managed，`ai` 展開 Chat Completions、Responses、MCP、Bridge。`profiles` 展開 airedale、collie、dmz、all。

## 每列命令、證據及失敗回歸

> 引用 Collie 目錄、`tests/e2e/v1/{aipg,fixpg,r13}` 或 `make *-collie` 的歷史步驟已無法執行，程式見 Git `17b4926`。現行驗證依[驗證規則](../../.agent-rules/verification.md)。

命令為定位測試的起點，人工步驟與實站另做。先在無外網的新隔離環境準備固定快取、清空外部設定，指定 Go 1.27.4。`C` 表示先 cd services/collie，其他從根執行。標 † 的歷史腳本可能成功刪卷或回收現場，只查閱其測例，禁止直接執行。另以本次新留卷環境重現，未有等效受控入口即 BLOCKED。每輪成功或故障均只停止當輪資源並核對保留卷。Go 使用 `-count=1 -v` 查實際 SKIP，make test 不涵蓋旗標實庫。

| ID | 環境 | 實際命令或操作入口 | 回歸與補充證據 |
| --- | --- | --- | --- |
| V01 | contract | `python3 -I scripts/verify-r0.py` | 對 Q1～73、ADR 與派工連結，副本斷鏈須報錯，預排命令不可當實作。 |
| V02 | contract | `node contracts/verify.cjs`、`make test-r6-contracts` | 重驗本地參照、租約、重讀、附件作者與可見性，跨模式樣本拒收，附三庫/API 獨立審閱。 |
| V03 | local | `make bootstrap OFFLINE=1`，逐一 `make build-<name>` 後 `make build` | 依 Makefile single、service_builds、runtime_builds 順序，逐次用 `shasum -a 256` 比較 dist 其他專案及整庫，鎖檔不得漂移。 |
| V04 | contract local | `make generate check-generated check-boundaries`、`git diff --check` | 另在拋棄式副本更動兩份 API，先驗過期失敗再重生，注入私有匯入須失敗，查現行入口未指向封存。 |
| V05 | local | [R2 三庫](../../deploy/r2/README.md)新裝與同版復工（歷史），另驗 V21 | 三庫 V1 歷史與指紋，故障副本授 secrets 單欄、停強制 RLS、錯版均拒，動態埠重查，固定埠 ready 200→503→200。 |
| V06 | local synthetic ui authorized-oidc authorized-vault | C `sh internal/identity/test-postgres.sh` †，另帶 management、vault | 080d522、303db5b 驗無效 401、同區拒 403、跨組 404，補交易漏範圍、範本、撤權清畫面及輪替前後解密。 |
| V07 | local ui authorized-s3 | `python3 -I deploy/acceptance/airedale/run.py` | 開窗標讀後回覆不再 412、本人完成不再 409，刪單返回與 WebKit Esc/Option+Tab，草稿隔離及收回後物件拒讀。 |
| V08 | local authorized-mcp | `make e2e-r3`、`node apps/airedale-cli/dist/index.js --help` | 補巡檢、MCP、Token 撤銷、交接歷史 403 與依賴清單，檢查容器可讀 manifest。 |
| V09 | local synthetic ui | `make build-collie-web build-collie-cli`，C `sh internal/ticket/test-postgres.sh` † | 無 AI 雙入口重播，69c3f04 強 ETag 與修訂分存，接手或關單後 POST 為零。 |
| V10 | local synthetic | C `sh internal/queue/test-postgres.sh` † | 另跑兩程序，截斷 202 再重啟，以同鍵同文同版本查回唯一收據，未知保持待對帳。 |
| V11 | synthetic local sites | `bash services/collie/test/r5qa/run.sh all`，另跑 DMZ | 四站各驗三模式、封入站補漏、偽造拒絕、Receiver 重啟取件與 ACK 去重。 |
| V12 | synthetic sites | `bash services/collie/test/r5qa/run.sh recheck`、`make test-collie` | 35e9174 轉義重複鍵拒絕，手動觸發、跨站撞號、GitLab 回聲、未知不重送，列逐欄收據。 |
| V13 | synthetic local ai authorized-corgi | `make test-r6-contracts test-agent-runtime test-agent-bridge`，C `go test -count=1 -v ./internal/agent ./internal/integration/openai ./internal/integration/mcp` | 四角色混配，跨次用量、配對重用、撤權、cleanup 補登、遺失 handle 只查不換源。 |
| V14 | synthetic authorized-corgi | C `go test -count=1 -v ./internal/integration/corgi` | TestRestart、TestUnknown、TestRecoveryIsolation，再以受控 A2A 跨程序查已送與取消中，驗拒讀、偽收據、一次送件、停止及回收雙收據。 |
| V15 | synthetic local | C `sh internal/analysisapi/test-postgres.sh` | 應用角色首派不得 42501，兩輪各三題，第三輪轉人工，重送不加計，補件或求助拒晚到。 |
| V16 | synthetic local ui authorized-git | C `go test -count=1 -v ./internal/policy ./internal/workflow`，同 V15 | 4/5、7/8、零分與缺證，十分權限升 R3，競態 202/412，b817ce7 撤一庫再授兩庫仍 412，核准 Esc 回焦。 |
| V17 | local synthetic | `make test-repair-runner`，C `sh internal/repair/test-postgres.sh multi` †，另驗 focused | f4ef5aa 第二庫 RD 可派，兩庫共用 30 分鐘，三次含首次，5df38bf 四秒到期與取消分列，附原樹摘要及回收。 |
| V18 | synthetic local authorized-gitlab-com authorized-gitlab-self | C `sh internal/repair/test-postgres.sh t21` †、`sh internal/git/test-worker.sh` † | 逐級 R0～4、缺第二庫核准 412、服務核准 403，row_version 由觸發器維護，首庫 MR 斷線只查回，次庫未知保留首據。 |
| V19 | synthetic local-manual authorized-whippet authorized-model authorized-airedale sites ui | C `sh internal/verification/test-postgres.sh` †，依 續查（`services/collie/internal/resolution/README.md`） TestVerificationResume † | ba64334 直接取 ETag 拒絕，管理 HTTP 逐單觀測後原 QAKey 續查，缺庫、錯版、僅 CI 綠燈或取消未明禁邀驗。 |
| V20 | synthetic local authorized-airedale sites | C `sh internal/cases/test-postgres.sh` †、`sh internal/invitation/test-postgres.sh` †，同 V19 跑 TestComposition † | b15bac4、763234a 雙單各持證據，B 不讀 A 快照，關 A 後 B 可獨立邀驗，借證、解除、撤權拒絕，再分析留原單。 |
| V21 | profiles synthetic | `make up-airedale`、`make up-collie`、`make up-dmz`、`make up-all`，另跑下節兩探針 | 逐組新裝復工、錯版停用、CLI 拒特權，併發首帳拒絕也要 SHA，心跳後 last_seen_at 更新，附資源清單、救援及追蹤。 |
| V22 | local synthetic authorized-s3 authorized-vault | `python3 -I scripts/ops/recovery_test.py -v`、`make test-airedale test-collie test-webhook-receiver`，另做下節還原 | 不能沿用 reserved，缺外部版本、錯摘要、未結收據拒復工，跨桶拒讀、輪替後解密、保留案不刪、預覽過期與重放 409。 |
| V23 | local synthetic sites ai authorized-corgi authorized-whippet authorized-api authorized-airedale | `make bootstrap OFFLINE=1 && make build && make verify && make e2e`，逐列重跑 V01～22 | make e2e 只有 R3 CLI。按下節串案，附同版逐站時間線、失敗與獨立複驗。 |
| V24 | local contract authorized-corgi | `git rev-parse HEAD`、`git diff --check`，核對 `dist/v1/$sha/linux-arm64/manifest.json` 及 V21～23 | 重核新裝、同版復工、異地隔離還原、Corgi 實機，逐檔與映像摘要、相依清單、退役與遮密審閱、四類手冊、獨立 QA 結論及 PM 決議。 |

## 隔離執行順序

下列入口使用同一份乾淨候選版，分別產生測試資源。執行前清除外部服務設定並備妥各組映像。保留成功與失敗的卷及去敏索引。若執行器遇錯停止，記下未跑的組別，另以單組命令完成。每組的通過僅涵蓋該組實際斷言。

- V05～V10 依[核心服務](../../tests/e2e/v1/corepg/README.md)分組操作，另跑 [R3 CLI](../../tests/e2e/README.md) 與 [API 及附件](../../deploy/acceptance/airedale/README.md)。
- V11～V16 依來源及 AI（`tests/e2e/v1/aipg/README.md`）執行 r5、r6、r7。直接套用 SQL 的測例另列，驗庫以 Flyway 及 dbcheck 為準。
- V17～V20 執行修復、逐庫交付與邀驗（`tests/e2e/v1/fixpg/README.md`）的 all 組，再依矩陣補隔離 Runner 與介面操作。
- V21～V22 參閱[實際部署](../../scripts/release/LOCAL.md)、[分區取件](../../scripts/release/dmz.md)、[受控服務](../deployment/scoped.md)、[分站觀測](../../deploy/v1/RENDER.md)及[復原](../deployment/recovery.md)。以三站各自的保存測例驗證[報案](../../services/airedale/internal/retention/README.md)、接單（`services/collie/internal/retention/README.md`）及[接收端](../../services/webhook-receiver/internal/retention/README.md)。
- V23～V24 以[凍結程序](../../deploy/release/README.md)核對產物後，使用本頁開頭的索引對應各環境及同版證據。實站需受控授權與實際送達收據。

## 串案與維運操作

1. V05 舊流程以全新隔離專案記錄容器 ID，停機後保留資料卷供同版復工比對。V21 依 [LOCAL](../../scripts/release/LOCAL.md) 各記新 run ID，依序 `scripts/release/local.sh stop "$run_id"`、`scripts/release/local.sh up "$run_id"`，比對卷 ID、V1、合成資料與 ready。故障限新副本。結束再 stop，核對零運行、卷仍在。另跑 `python3 -I scripts/release/dmz.py "$release_dir"`、`python3 -I scripts/release/scoped.py "$release_dir"`。依[維運](../deployment/operations.md)驗 init、bootstrap、recover-account、普通帳號拒絕及請求稽核。回查[併發缺口](../tracking/devlog/R10-v21-qa.md)與[心跳缺口](../deployment/scoped.md)，ready 或 pending 不等於全通。
2. V22 在本輪 all 以[保存政策](../deployment/retention.md)核對預設停用、用量、preview、execute 與逐項稽核。依[復原手冊](../deployment/recovery.md)停領，執行 `backup_id=$(scripts/ops/v1.sh backup "$run_id" < "$CUSTODY_KEY_FILE")`、`backup_dir="$PWD/.feedback-desk/v1/$run_id/private/backups/$backup_id"`、`new_run_id=$(scripts/release/local.sh new all "$release_dir")`。目的端不得先 up。備妥同版外部秘密後 `scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" < "$CUSTODY_KEY_FILE"`。逐步驗成功才續行。比對三庫三桶、附件按需取得、收據、密鑰及兩端 --review，未明或未經獨立對帳不得 --resume，故障保留 hold。最後兩端 stop 留卷。
3. V23 本機跑 Airedale 單站與 Collie 內建無 AI 人工流程。另經授權後，對 Airedale、外部 API、四原生站和內建逐一重送、重開、收回、撤權、關單與回聲，交叉三種接入（含雙模型協定及 MCP/Bridge），逐格記來源修訂、領件、追問、接手、失權拒寫、取消、重啟查回、雙庫 MR、部署版本、Whippet/人工驗證、邀驗送達、未解決再分析到再次驗收。按原單與任務 ID 對帳，不得重送或自動合併部署。未接通列 BLOCKED。
4. V24 對 [layout](../../deploy/v1/layout.json)、manifest.files、images、鎖檔與執行中版本逐項核對。分開查 CLI、設定、映像、路由、庫及發行包有無退役輪詢、舊別名、雙寫、歷史升級與秘密。拒絕測例與歷史文件另列。補使用、管理、API、開發手冊位置及限制。缺實站證據保留阻擋，不由工具或作者簽核。

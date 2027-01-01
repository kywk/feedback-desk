# Duke API 實作與整合驗證

2027-01-01。從 `4e50736` 的[契約基準](duke-v2.md)開始，整合程式版本 `d0d3984`。保留 229 項既有操作與 1 個外送 Webhook。新增的 59 項含先前已實作的能力查詢。OpenAPI、[清單](../../../contracts/unified/duke.tsv)和實際掛載路由比對為 288 項 local、0 項 planned。

## 實庫驗證

本機 macOS arm64、Go 1.27.5、PostgreSQL 16.16、Flyway 13.15.0。只用隔離容器、每組空庫與合成資料。從 services/airedale 執行 `sh internal/api/test.sh`，50 組通過，涵蓋既有流程、Worker 及就緒檢查。新增案例依下表追蹤。

| 批次 | PostgreSQL 測試 | 覆蓋重點 |
| --- | --- | --- |
| A1 | TestDesktopPostgres | 限定 loopback、原瀏覽器與 PKCE、過期和重複換證、切區與裝置撤銷 |
| A2 | TestActionsV2Postgres | 回答、投票、回饋凍結、遺失回應後的本人查核與操作讀取 |
| A3 | TestThreadPostgres | 討論、分頁、重播與失效通知，驗證失權和游標隔離 |
| A4 | TestReviewPostgres | 成果版本、內容範圍、標註修訂、匯入回滾、個人進度與可見性 |
| A5 | TestDispatchV2Postgres | 租約、輸入關聯、可信受理、完成證據與結果版本 |

A4 首次驗出舊 since 與目前 ETag 同時送出時被誤判為 304。移除 HTTP 層重複判斷，統一由標註集合核對兩者。新增授權頁 JSON 回呼和 206、416 內容範圍後，另跑 A1、A4 通過。

`sh db/test.sh snapshot` 後核對[主庫指紋](../../../services/airedale/db/manifest.json)，再執行 `sh db/test.sh verify` 通過。新裝、V1 帶資料升版及還原後升版得到相同指紋，核對工單、操作收據、稽核與待送事件。服務拒絕 V1，遷移工具仍可核對[原指紋](../../../services/airedale/db/manifest-v1.json)。兩庫的 V1 SQL 均未更動。

## 建置與瀏覽器

- Node 26.15.1、pnpm 12.31.0。依序執行 `make bootstrap`、`make generate`、`make build`、`make verify`，邊界、產生碼、型別、SDK、契約及 Go 套件通過。建置測試 11、Web 293、CLI 6 項通過。收尾的驗庫限制與 HTTP 回應調整另行建置 API、Worker、管理命令和 dbcheck，重跑受影響 Go 套件通過。
- 桌面授權頁使用正式 Web 產物與離線模擬回應。Chromium、WebKit 各驗 375、768、1280 px，涵蓋本機登入後同意、OIDC 登入後拒絕與阻擋不安全回呼。WebKit 攔截器未提供 Cookie 標頭，改核對瀏覽器 Cookie、同源請求及可取得的標頭。Node 24.21.0 執行瀏覽器重驗，6 項通過。

## 本機發行合成自測

在乾淨的 `d0d3984` 工作樹以 Node 26.15.1 執行。測試使用合成的 Linux arm64 產物。工作樹位於實體 `$HOME/workspace` 下，保留使用者 HOME，將暫存及快取設為本次隔離目錄。獨立工作樹未安裝鎖版依賴時，將 NODE_PATH 指向同版本已執行 make bootstrap 的整合工作樹 node_modules。

| 命令 | 結果 |
| --- | --- |
| `python3 -IB deploy/release/test_rc.py $(git rev-parse HEAD)` | 40 項通過，含凍結、重驗及竄改拒絕。首次獨立工作樹無 yaml，提供鎖版依賴後通過。 |
| `python3 -B scripts/release/test_build_inputs.py` | 10 項通過。首次隔離 HOME 導致實體工作區檢查拒絕，恢復正確 HOME 後通過。 |
| `python3 -B deploy/v1/test_render_scope.py` | 9 項通過。 |
| `python3 -B scripts/ops/v1_audit_test.py` | 11 項通過。 |

## 放行限制

本機測試未連實際 IdP、桌面應用或外部轉接器。完整離線候選、直連與 DMZ、實站資料升版仍待驗。部署前須配置 HTTPS 發行者、核對同源 Web 路由與回呼，依 [ADR 0030](../../adr/0030-duke-contract.md) 驗證備份、在途操作與回退條件。本輪未部署。

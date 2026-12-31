# Airedale R3 T07 隔離驗收

本機整合驗收 V07 的附件、留言、草稿及權限回歸。以 Airedale 真實 API、PostgreSQL 與 Silo 驗證，依 [OpenAPI 1.1.0](../../../contracts/airedale/openapi.yaml) 的授權及修訂規則。

## 執行

需要 Python 3.12 以上、Git、Go 1.27.5（含本機模組快取）、本機 Docker Unix socket、`lsof`，以及 macOS 的 `netstat` 或 Linux 的 `ip`。Docker 須已快取下列版本的映像。

- `postgres:16.16-alpine`
- `flyway/flyway:13.15.0`
- 社群維護的 pgsty/silo 標準版（含 `/bin/sh`、`mc` 與 `mcli`）。從[共用版面](../../v1/layout.json)讀取 `release.images.s3`，核對本機映像完整 ID 與 `release.platform`，更新方式見[建置手冊](../../../scripts/release/BUILD.md#更新-silo)。

從儲存庫根目錄執行。

```sh
python3 -I deploy/acceptance/airedale/run.py
```

每次執行都建立全新具隨機識別的專案、容器、網路、資料卷、儲存桶及合成帳號。以當次 HEAD 的 Git 快照建置 `airedale` 和 `dbcheck`，固定契約版本及 SQL/manifest 摘要。Go 建置使用本機快取、`GOWORK=off`、`GOPROXY=off`，清除繼承的 Go 設定（含 `GOROOT`）。Docker 使用快取映像 ID 與 `--pull=never`。

## 隔離與驗庫

- 入口不接受參數，拒絕繼承的資料庫、Airedale、R2、S3、AWS、`MINIO_*`、Flyway、Docker 與 Compose 目標設定。子程序從固定環境啟動，移除代理設定。Docker 查核當前 context 為本機 Unix socket，再使用獨立空白 client config。
- 先檢查資源名稱，再以識別標籤核對全新卷、網路及容器。依本機 Docker IPAM 與主機 IPv4 路由選擇不重疊的明確 /28 子網，使用單一專屬 bridge、停用 IP masquerade。Flyway 共用新 PG 容器的網路命名空間，容器 DNS 指向回環。
- PostgreSQL 和 Silo 由 Docker 動態發布於 `127.0.0.1`。API 使用系統配置的回環埠，以 `lsof` 確認是當次子程序的 listener 才查詢就緒及執行 API。
- 重用 [R2 角色初始化](../../r2/init-roles.sh)與[空庫前置檢查](../../r2/preflight.sql)。TCP 登入使用 SCRAM-SHA-256 與當次隨機密碼。僅在空庫以專用遷移身分執行唯一 V1 migrate 與 validate，再由應用身分以版本內 manifest 檢查歷史、指紋、結構及權限。任何不符即停止。
- 依 [Q67 帳號維運契約](../../../docs/deployment/accounts.md) 於 V1 外建立 NOLOGIN 群組 `airedale_account_ops` 與獨立合成登入 `airedale_qa_ops`，僅授予該庫 CONNECT。先驗未入群組時 JSON bootstrap 拒絕，再由 DBA 直接授予群組成員資格，驗成功及 `system_audit` 操作者與目標。維運密碼只注入角色配置及 bootstrap 程序，API 常駐程序使用應用身分。
- Silo 以新根管理身分建桶並停用匿名存取，另建只具該桶 `GetObject`、`PutObject` 的應用身分。API、附件內容及來源服務帳號皆由當次執行自建，所有服務呼叫限本機合成資料。

## 驗收與證據

| 腳本 | 驗收範圍 |
| --- | --- |
| `run.py` | 建置、隔離資源、V1、驗庫、啟動、停機留卷及結果 |
| `account-ops.sql`、`bootstrap-audit.sql` | 與 R3 CLI 驗收共用的維運角色配置及首帳號稽核查核 |
| `qa_api.py` | 公開和登入客戶報案、PNG/文字上傳與下載、ETag/摘要/上傳憑證、限單和跨單認領、團隊草稿隔離、發布/捨棄、編輯/收回、未讀及來源串流 |
| `qa_s3.py` | 私有桶拒絕匿名及錯誤 SigV4、應用身分拒絕列桶、逐一以獨立簽章 GET 驗證實際物件大小與 SHA-256 |

成功退出 0，失敗或中斷退出非 0，保留已執行的檢查及失敗項目。終端會顯示各階段結果及私有執行目錄。每次在系統暫存區新建 0700 目錄，密鑰和設定檔以 0600 保存。

- `evidence/report.json` 包含受測完整 SHA、契約與 V1/manifest 摘要、映像 ID、各階段及 API HTTP 狀態統計、合成物件大小與 SHA-256、留存卷及未驗項目。
- `evidence/checks.jsonl` 逐筆記錄固定案例名稱、預期、實測狀態碼或斷言及結果。這兩個檔案供去敏交接。
- `private/` 保存當次的憑證、建置快照、識別及診斷紀錄，僅供本機查核。分享結果時使用 `evidence/`。

一般結束、驗收失敗及 SIGINT/SIGTERM 中斷會停止當次 API 子程序及具本次識別的容器，確認卷保留。容器、網路及資料卷留供查證。再執行同一命令會建立另一組新資源。如果 Docker 失聯或程序遭強制終止，依當次 `private/resources.json` 核對屬於該專案的容器 ID 及標籤再停機。

## 放行範圍

本入口涵蓋 T07 的 V07 API/S3 本機整合。V07 雙瀏覽器三寬度 UI、T08 指派／認領／交接／驗收及結案、V08 CLI／巡檢／MCP、外部 S3 HTTPS 與其他受控實機整合由對應驗收另行記錄。

2026-12-20 於 `396e7f8086940f58375c1d3bd38d8699f6af6702`（Darwin arm64、Docker 29.8.2、Go 1.27.4、OpenAPI 1.1.0）連續建立兩套隔離環境並通過。最終複驗 319 個 HTTP 請求（259 個成功、60 個預期拒絕）、API 1,881/1,881、原生 S3 28/28（9 個真實物件）、啟動 54/54、停機留卷 11/11。兩次的專案、子網及資料卷各自獨立。

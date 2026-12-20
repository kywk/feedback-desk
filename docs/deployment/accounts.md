# Q67 首位管理員和本機帳號救援

僅在受控維運主機執行。從各服務目錄建置 `go build ./cmd/airedale-admin` 或 `go build ./cmd/collie-admin`。兩者使用相同參數。一般 CLI、網站和常駐服務均不得取得維運密碼。

## 前置設定

- DBA 在對應的 PostgreSQL 16 庫外部配置角色。建立 NOLOGIN 群組 `airedale_account_ops` 或 `collie_account_ops`，每位維運人員使用獨立 LOGIN，直接加入該群組，只授予對應庫 CONNECT。群組不授予業務表權限。禁止使用超級使用者、建庫、建角色、複寫或 BYPASSRLS 權限。撤權時移除群組成員資格。勿修改 V1 或應用角色。
- 每次執行由信任的秘密管理程序注入下表變數。使用單一可信 PostgreSQL 直連端點、正式環境驗證 TLS 主機名與憑證，維運登入強制 SCRAM-SHA-256。禁止輸出環境、開啟 shell 追蹤、記錄輸入或 SQL 綁定值。保護應用連線字串，持有者具備直接寫庫能力。
- `DB_MANIFEST` 指向同版可信指紋，預設為服務目錄的 `db/manifest.json`。每次先驗應用角色、權限、Flyway 歷史與結構，再以同一端點獨立驗證維運登入和群組。舊的 Airedale 伺服器 bootstrap 也須提供維運身分，原 JSON 和 DATABASE_URL 介面保留。

| 服務 | 應用角色連線 | 維運登入及密碼 | 核發檔案路徑 |
| --- | --- | --- | --- |
| Airedale | AIREDALE_DATABASE_URL | AIREDALE_OPS_USER、AIREDALE_OPS_PASSWORD | AIREDALE_RECOVERY_FILE |
| Collie | COLLIE_DATABASE_URL | COLLIE_OPS_USER、COLLIE_OPS_PASSWORD | COLLIE_RECOVERY_FILE |

## 腳本介面

以下範例的 ADMIN 為對應二進位檔路徑，LOGIN 為已核對的登入名稱。密碼檔限單行 12～4096 位元組，使用私有目錄與 0600 權限。禁止把密碼或救援碼放入參數。各段獨立執行。

```sh
set +x
set -eu
umask 077
"$ADMIN" bootstrap "$LOGIN" < "$INITIAL_PASSWORD_FILE"
```

只允許使用者與組織皆空的庫。成功輸出預設組織 UUID。Airedale 同時建立 Default 專案，代號 D，關閉公開報案。並行時只允許一次成功。

```sh
# 先向目標本人確認身分及核准紀錄，使用私有暫存目錄下尚不存在的檔名
export AIREDALE_RECOVERY_FILE="$CODE_FILE"  # Collie 改用 COLLIE_RECOVERY_FILE
"$ADMIN" issue-recovery "$LOGIN"
```

限啟用中的本機人員帳號。新碼僅寫入指定新檔，權限 0600，資料庫僅存摘要。十分鐘內有效，重發立即撤銷前碼。透過受控管道交付，兌換前再次核對目標。

```sh
cat "$CODE_FILE" "$NEW_PASSWORD_FILE" | "$ADMIN" recover "$LOGIN"
```

兌換輸入依序為救援碼與新密碼各一行。成功時在同一交易消耗救援碼、更新密碼、撤銷該帳號的 credentials 並寫入稽核。保留角色、成員資格、OIDC 綁定及獨立工作區 API token。懷疑權杖外洩時另循工作區權限撤銷。兩個救援命令成功皆無標準輸出，完成後依秘密管理程序銷毀暫存檔。

## 失敗處理與查核

退出碼 0 表示成功，2 表示用法、輸入或檔案錯誤，1 表示拒絕或執行失敗。查核 system_audit 的 bootstrap、recovery.issue、recovery.complete。成功為 recorded，目標為使用者 UUID。拒絕為 denied，目標固定 account。操作者為 pg: 加角色 OID，無法驗證時為 unverified。使用 trace_id 與時間對帳。輸入解析、驗庫失敗或庫不可用時由維運執行器另記退出碼與操作者，禁止記錄秘密。

連線中斷、寫檔失敗或狀態不明時先對帳。核發失敗可能留下空檔或已提交的救援摘要，請換新路徑重發。密碼變更後需再救援時重新核發，勿還原舊密碼或重新啟用撤銷的憑證。驗庫失敗停止並保留現場。

從儲存庫根目錄執行 `sh services/airedale/cmd/airedale-admin/test-postgres.sh` 可用本機映像、無外網新容器及合成帳號驗證兩個服務。失敗保留容器，通過僅回收當次測試容器。

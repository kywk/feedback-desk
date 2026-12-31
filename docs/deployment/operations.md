# 安裝、CLI 與救援責任

> R 系列歷史手冊，含已退役的 Collie 指令與資料庫。現行操作請依[單站部署契約](../../deploy/v1/README.md)與[啟停流程](../architecture/unified.md#單站啟停)。

| 入口 | 目標操作 | 權限與失敗行為 |
| --- | --- | --- |
| airedale | login、workspace list、report list/create/show、message send、attachment upload、token issue、mcp | 與網站使用同一 API。依個人或受限巡檢身分授權，不能取得資料庫憑證 |
| collie | workspace/source/repository/agent/task list、task cancel、ticket analyze/takeover、doctor | 逐工作區查權。取消先封鎖結果，對帳前不能宣稱已回收 |
| `scripts/ops/v1.sh init` | 受控環境逐庫初始化 | 限新空庫與可驗證同版。憑證和遷移角色不注入一般 CLI |
| `scripts/ops/v1.sh bootstrap` | 建立首位管理員及預設組織 | 僅使用者與組織皆空時允許，並行執行也只成功一次 |
| `scripts/ops/v1.sh recover-account` | 驗證維運身分及目標，核發與兌換短效單次救援憑證 | 完成後撤銷帳號 credentials 並稽核操作者與結果 |
| make doctor | 確認版本、探針、驗庫、來源與佇列 | 唯讀報告可用、缺項與修復方式，敏感值一律遮罩 |
| `scripts/ops/v1.sh backup`、`scripts/ops/v1.sh restore` | 一致備份或新隔離 run 還原 | 驗本機 run、發行、摘要及資源；停領，對帳核准後復工 |

## T24 本機維運

從儲存庫根目錄執行。需要 Python 3、本機 Docker Compose、[layout.json](../../deploy/v1/layout.json) 鎖定的快取映像與同版發行檔。由 `scripts/release/local.sh new` 建立隔離 run，以該 run 的本機擁有者操作。私有目錄為 `.feedback-desk/v1/<runId>/private`，目錄 0700、機密檔 0600。run ID 為 24 位小寫十六進位。

- `state.json` 包含原契約欄位、發行目錄的絕對路徑 `releaseDir` 及數字型別 `ownerUid`。資源紀錄須含完整資料網路 ID 與卷名。每次核對擁有者、組合、發行 SHA、manifest 摘要、使用的發行檔摘要與映像 ID。DB 容器須符合本次 Compose 專案、服務、卷、內部 data 網路及健康檢查。
- 由部署腳本在 `private/secrets/` 分別提供 `{db}-{postgres,migrator,app,vault,ops}.txt`，每檔使用獨立隨機密碼。各庫維運登入為 `{db}_operator`。角色 `{db}_account_ops` 為 NOLOGIN 群組，僅有該庫 CONNECT，維運者透過直接成員資格取得連線權。Collie 另有 `collie_vault`。Receiver 保留維運登入，現階段帳號操作限兩站。
- 所有維運工作使用一次性容器、限定對應 `{db}-data` 內部網路與本機映像。密碼透過受控容器環境或 stdin 傳入。資料庫由本機隔離網路直連，正式維運另依 [帳號契約](accounts.md) 驗證 TLS。一般服務與 CLI 只取得各自業務權限。

### 初始化與復工

```sh
scripts/ops/v1.sh init "$run_id" airedale
scripts/ops/v1.sh init "$run_id" collie
scripts/ops/v1.sh init "$run_id" receiver
```

逐庫選擇當次組合已啟用且健康的 DB。首次驗 PostgreSQL 16.16 及空庫，建立獨立 migrator、app、維運角色及 Collie vault 角色，撤除 PUBLIC 跨庫權限。只遷移唯一 V1，執行 Flyway validate、應用身分 dbcheck verify、維運及 vault 權限與登入查核。成功退出碼 0。

`private/journal/{db}-init.started.json` 在角色建立前記錄發行、卷、網路與 PostgreSQL system identifier。全部通過後寫入相同識別的 `{db}-init.verified.json`。同版復工要求兩份紀錄、原庫識別及 V1 歷史一致，僅重驗。首次空庫以外、遷移中斷、身分或權限錯配、歷史缺失及漂移均停止。編排器收到非零退出碼須停止該庫相關服務及領件，保留卷與私有紀錄。禁止 baseline、clean、repair 及自動重設角色密碼。

### 首位管理員及帳號救援

兩站皆使用 [accounts.md](accounts.md) 的專用管理二進位。先確認操作人的 run 歸屬、目標帳號與救援核准，再以私有密碼檔執行。以下 SITE 取 `airedale` 或 `collie`，LOGIN 為已核對的登入名。密碼檔使用 0600 權限，單行 12～4096 位元組。

```sh
scripts/ops/v1.sh bootstrap "$run_id" "$SITE" "$LOGIN" < "$INITIAL_PASSWORD_FILE"

# 指定 private/recovery/ 下全新的檔名，目錄由入口建立。
code_file="$PWD/.feedback-desk/v1/$run_id/private/recovery/recovery-01.txt"
scripts/ops/v1.sh recover-account "$run_id" "$SITE" issue-recovery "$LOGIN" "$code_file"
cat "$code_file" "$NEW_PASSWORD_FILE" |
    scripts/ops/v1.sh recover-account "$run_id" "$SITE" recover "$LOGIN"
```

入口注入 `DB_MANIFEST`、`AIREDALE_DATABASE_URL` 或 `COLLIE_DATABASE_URL`、對應的 `*_OPS_USER` 與 `*_OPS_PASSWORD`。核發時另注入 `*_RECOVERY_FILE`。首帳成功輸出預設組織 UUID，救援命令成功皆無標準輸出。救援碼限十分鐘、單次使用，核發重送立即撤銷舊碼。兌換在同筆交易中撤銷帳號 credentials、更新密碼與寫入 system_audit。獨立工作區 API token 依工作區權限另行撤銷。完成後依秘密管理程序處理私有救援檔。

### 稽核、失敗與備份還原

`evidence/ops.jsonl` 以追加方式寫入 request ID、本機 UID、run ID、SHA、動作、目標庫、操作步驟、起訖時間、結果、原因代碼及退出碼。取得維運鎖後先記 `started`，結束追加 `success`、`denied` 或 `failed`。同一 run 的維運工作互斥。備份、還原與對帳按 local.lock → ops.lock 取得鎖，持鎖至稽核完成。若 run 或證據路徑無法安全歸屬，僅以標準錯誤回報去敏原因。密碼、救援碼、登入名、完整連線 URL 與 SQL 參數皆排除於操作日誌。

退出碼 1 表示拒絕或執行失敗，2 表示用法或輸入錯誤。帳號操作另依 [system_audit](accounts.md#失敗處理與查核) 的 actor、時間、trace ID 及結果對帳。若只見 `started`、救援碼寫入失敗或遷移紀錄中斷，先停止操作並保存私有狀態，對帳後依故障原因處理。新安裝需要新的 run ID 與隔離卷。

```sh
scripts/ops/v1.sh backup "$run_id" < "$CUSTODY_KEY_FILE"
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" < "$CUSTODY_KEY_FILE"
```

備份及還原依[復原作業](recovery.md)執行。維運入口建立 `private/recovery-hold.json` 並停領，編排啟動及其他維運操作均須遵守閘門。目的 run 須為全新、空卷、同版且無已初始化容器。完成還原後仍停領，以原操作鍵、租約、收據及 journal 對帳，通過受控 resume 並完成稽核後解除。編排閘門與 V21/V22 組合部署驗收由整合版本確認。

## 部署順序

1. 依[部署拓撲](../architecture/overview.md)選擇獨立或組合服務，分開提供資料庫、物件桶及 Secret。DMZ Receiver 不持有內網資料庫權限。
2. 檢查發行版本，逐庫 Flyway 初始化並驗證，建立首位管理員。先通過唯讀探針，再開放人工報案。
3. 設定來源、起點、可回寫範圍。先送一張合成單確認重送不重派，再逐角色啟用 AI。跨來源備援及定期清理預設關閉。
4. 復原演練時封鎖對外寫入，使用隔離站核對原單、證據、工作與外部收據。已發送未確認的操作由原身分查回。只在有明確授權且對帳完成後恢復正常排程。

其餘維運與復原要求詳見[資料保存與維運要求](../architecture/storage-operations.md)。

## R13 選配 AI

依當時版本的設定與掛載表核對服務身分、授權版本、端點、金鑰檔及獨立 journal。未啟用時保持人工處理。連線檢查只探測，不代為建立子案或試跑。啟用後先驗 /readyz、工作區目錄與實例心跳，再核對試跑收據和實際用量。試跑須另有授權與確認。

停用時先停止新派工，保留操作鍵及原服務對應。追蹤取消、程序退出、槽位釋放與外部副作用，缺證通知管理員並維持待確認。重新啟用前以原操作鍵查回，重驗授權、目錄與在途工作，避免重送。實際部署及復原演練依 [AI12](../tracking/acceptance-r13.md) 另行簽核。

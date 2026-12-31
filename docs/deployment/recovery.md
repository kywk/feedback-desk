# V1 單站隔離備份與復原

依 [layout 版本 2](../../deploy/v1/layout.json) 與[本機啟停手冊](../../scripts/release/LOCAL.md)，由 run 擁有者在同版工作樹根目錄操作。只支援同一情境的完整備份與還原。

| 來源與目的情境 | PostgreSQL 資料庫 | S3 私桶 |
| --- | --- | --- |
| `airedale`（直連） | `airedale` | `airedale-s3` 的 `airedale-attachments` |
| `dmz` | `airedale`、`receiver` | 同一個附件桶，Receiver 無獨立桶 |

依[離線候選準備步驟](../../deploy/v1/README.md)備妥同版發行包、Python 3.11.4 以上、Go、OpenSSL、本機 Docker Unix socket、Compose 與鎖定的 Linux arm64 映像。缺件或映像 ID 不符即停。只用隔離網路與合成資料，密碼、封裝金鑰及服務原文不得輸出到終端或公開報告。

以下各步成功後才繼續。`run_id` 是來源識別，從 `local/v1/{runId}/private/state.json` 核對 `scenario`、`release_dir`（欄位 `releaseDir`）與已匯出的 `AIREDALE_DOCKER_ROOT`（欄位 `dockerRoot`）。沿用原本的 `$HOME/workspace/tests/airedale/<任務>/docker`，掛載目錄為 `$AIREDALE_DOCKER_ROOT/{runId}/{volume}`，不得使用符號連結。一般測試優先共用相容的 PostgreSQL。整站還原須建立角色並驗證不同的叢集識別，因此由編排器配置獨立空庫及專屬 bind 掛載。

## 停領及鎖順序

- `backup`、`restore`（包含 review、resume）依序以非阻塞方式取得 `private/local.lock`、`private/ops.lock`，持有至稽核及停領閘門處理完成。一般 `init` 仍只取得 ops.lock，因 local up 持有 local.lock 呼叫 init。
- 來源或目的 run 在停止業務程序／載入資料前，新建 `private/recovery-hold.json` 並落盤。檔案含 run、發行摘要、備份 ID、來源、動作及 request ID。
- 編排端的 `local up` 須在持有 local.lock 後、變更 phase、endpoints、失敗紀錄或操作 Docker 前，以 lstat 確認此路徑不存在。存在（含失效連結）或無法確認不存在，一律拒絕。local stop 仍可執行。runtime、Bridge、Runner、排程及任何受控手動啟動也須遵守停領。
- 停領時僅操作已驗證的當次容器與資源。維運者先凍結其他節點的領件、外部執行器及私有檔案寫入，保留節點上尚未移交的 journal 與停止證據。備份與還原均無外部查詢或送件。
- 過程失敗、稽核失敗或結果不明時保留停領檔、私有狀態、已建立的掛載目錄、dump 及紀錄。不得手動移除停領檔、重用部分還原的目的 run 或清除舊資源。

## 備份

維運者在所有 run 與備份目錄之外的受保護位置持有 32 隨機位元組的封裝金鑰（64 位小寫十六進位加換行）。私有檔 0600，與備份分開保管，可經受控秘密管理服務提供 stdin。首次產生時，在受保護目錄指定尚不存在的 `CUSTODY_KEY_FILE`，執行 `(umask 077 && set -C && openssl rand -hex 32 > "$CUSTODY_KEY_FILE")`，後續均沿用同一把金鑰。禁止把金鑰放在命令列、環境變數、備份或稽核。

```sh
unset GOROOT
umask 077
backup_id=$(scripts/ops/v1.sh backup "$run_id" < "$CUSTODY_KEY_FILE") || exit 1
backup_dir="$PWD/local/v1/$run_id/private/backups/$backup_id"
```

來源須為已初始化附件桶與情境內全部資料庫、無停領檔且 phase 為 `ready`、`stopped` 或 `recovery-released` 的 run。驗發行完整 SHA、manifest、契約、映像、操作人、資源 ID 及掛載路徑、裝置號與 inode。停業務容器後只保留／啟動基礎設施，再驗各庫 PostgreSQL 身分、Flyway V1、dbcheck 與角色。所有讀取使用該 run 內部資源。

備份目錄 0700，其下保留下列資料。

| 路徑 | 內容 |
| --- | --- |
| `db/{db}.dump` | PostgreSQL custom 格式全庫邏輯 dump，含 schema、ACL、Flyway 歷史、收據、租約、稽核及資料 |
| `objects/{bucket}/`、`objects/index.json` | 每個原有 key、大小、Content-Type、檔案 SHA-256 與完整物件位元組 |
| `journal/run/`、`journal/audit/` | 原初始化識別、執行 journal、當次開始及歷史維運／編排稽核 |
| `journal/reconciliation.json` | 各表筆數、操作、工作、嘗試及收件收據的狀態、租約與身分／列摘要，加上執行 journal 摘要 |
| `config/index.json`、`config/release-manifest.json` | 封裝設定路徑索引與原發行清單 |
| `keys.enc` | AES-256-GCM 封裝的完整原設定、env、secrets、TLS、Compose、狀態、Vault MAC 與各歷史主金鑰 |
| `external-refs.json` | 外部秘密的組織、不可變版本參照、掛載路徑及以封裝金鑰派生的摘要 |
| `manifest.json` | 格式及 layout 版本、來源 run／資源、情境內各庫身分、時間、request ID、完整檔案及目錄清單、摘要、主金鑰版本及 HMAC-SHA256 驗證碼 |

封裝與 manifest 使用不同派生金鑰。附件只從未啟用版本控制的私桶備份，未另行收錄 `private/runner/` 工作目錄。腳本完整讀取所有物件，含未被資料庫引用的物件，並核對主庫中未刪除的物件參照，範圍包括所有 `available` 物件，以及 `row_version=2` 的 `pending` 物件。若發現版本控制、未完成 multipart、目錄標記、自訂標籤或超出 V1 寫入契約而無法保真的中繼資料，備份拒絕發布完成清單。私有檔案樹拒絕符號連結、硬連結及非一般檔案。外部版本值只由受控程序在記憶體核對，備份保留參照及摘要。

最後再核對停領、資料庫、物件摘要及檔案，完成後才發布 manifest。成功僅輸出備份 ID，來源維持停領，當次結束稽核在原 run 的 `evidence/ops.jsonl`。備份資料本身仍可能含私人案件、加密欄位與證據，整份目錄須受控傳輸及保存。

### Silo 執行身分與 QA 種子資料

健康檢查以容器 root 使用 `/tmp/mc`。Silo 服務程序與復原用的 `docker exec --user` 採本機 UID:GID。每次執行 `mc` 都以 `umask 077`、`mktemp -d` 另建私有設定目錄，成功後才匯出 `MC_CONFIG_DIR`，由 shell 在結束時清除。不得修改健康檢查目錄權限或停用 TLS 驗證。備份及還原用當次 run 的 S3 管理身分，附件帳號驗證則從 stdin 讀取桶密碼覆寫 `MC_HOST_v1`。本機設定寫入失敗不能當作 S3 拒讀證據。

QA 在隔離容器內沿用 [MC_SCRIPT](../../scripts/ops/recovery.py) 時，前兩個參數依序為 `airedale-attachments`、`airedale-s3`，後接 mc 子命令。寫入時由 stdin 依序送密碼一行和原始內容，`target` 為 `v1/airedale-attachments/{key}`。`mc pipe` 預設寫入 `application/octet-stream`。建立文字測資時，先以桶帳號執行 `pipe "$target"`，再以相同帳號執行 `cp --attr Content-Type=text/plain "$target" "$target"`。用桶帳號 `cat` 讀回內容，從備份的 `objects/index.json` 核對 `contentType`。只對新建、未啟用版本控制的隔離物件操作。還原同樣補寫非預設類型，再核對內容與中繼資料。

## 還原

使用與來源相同 scenario、發行 SHA、manifest 摘要及映像的新隔離 run。目的地只執行 `new`，不得先執行 `up` 或 `init`。確認 phase 為 `new`、尚無容器、端點、停領檔或初始化紀錄，journal 與所有資料掛載目錄均為空。

```sh
new_run_id=$(scripts/release/local.sh new "$scenario" "$release_dir") || exit 1
```

若 `external-refs.json` 列有 Airedale Vault 外部版本，由秘密管理者在還原前將原版本按 `/run/v1/vault-external/` 下的相對路徑提供至目的 run 的 `private/config/vault-external/`。維運者須能讀取私有一般檔案，禁止連結。版本缺失或摘要不符即停。

```sh
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" < "$CUSTODY_KEY_FILE"
```

1. 驗 manifest HMAC、完整清單及每個檔案／目錄摘要與權限，驗原始 init journal 身分、發行版本、加密封裝及外部版本。驗目的資源身分、掛載目錄空白，且 run ID、掛載路徑、裝置號與 inode 組合及網路 ID 均不得與來源重疊。
2. 建立停領檔。啟動目的基礎設施，逐庫確認空庫及不同於來源的 PostgreSQL system identifier，以全新密碼預建獨立 DB 角色及權限。以 pg_restore 單一交易、遇錯即停載入全庫。逐庫驗 Flyway、dbcheck、有效角色、筆數及收據列摘要。寫下目的庫專屬的 init.started 與 init.verified，保留來源識別於復原證據。
3. 初始化新私桶與獨立憑證，確認桶為空後按原 key、位元組及 Content-Type 載入附件。逐件讀回核對摘要、中繼資料及桶帳號讀取權，核對主庫參照並還原執行 journal。空桶無物件可驗讀，單桶情境不驗跨桶拒絕。
4. 原設定解封於記憶體。新 run 沿用其新 DB、S3 及 TLS 身分。原相關憑證仍留在封裝備份。原業務設定與 scope env 欄位置於 `private/recovered-config/` 待受控重綁。啟用資料所需的原 Vault MAC 及各版本金鑰，唯讀核對當前及歷史內建封裝的可解密性與外部版本 MAC。原 init journal、稽核、manifest 與對帳清單保存在 `private/recovery-source/`。
5. 全部檢查成功後寫入 `private/journal/recovery/{backupId}-restore.json`，維持停領。API、Receiver、Worker、native、執行節點均未啟動。遇錯保留現場，另建全新 run 才可再次載入。

Vault 實際服務 UID 對外部版本的存取、授權操作及各情境整站啟動仍待整合驗證。離線金鑰查核不產生新的 Vault 操作或回傳解密原文。

## 對帳與復工

先決定唯一可復工的 run，確認其他副本與所有原執行節點已停止領件與對外寫入。若來源在備份後曾運作，須核對該時間點之後的所有外部副作用，將確認結果依原操作鍵、原租約、原事件及外部收據落入核准的對帳流程。結果不確定者交人工處理並保持停領。禁止為了通過閘門而改狀態、刪除舊收據、重新建 MR、重新送留言或重送外部工作。

在受控隔離環境完成對帳及必要設定重綁後，可產生私有對帳檢視。來源備份演練後要恢復原 run 時，使用對應的 backup 分支。以下兩行擇一執行，review 會確認業務容器已停並啟動所需的基礎設施。

```sh
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" --review < "$CUSTODY_KEY_FILE"
scripts/ops/v1.sh backup "$run_id" --review "$backup_dir" < "$CUSTODY_KEY_FILE"
```

成功輸出 `{requestId}-review.json` 檔名，位於該 run 的 `private/journal/recovery/`。檔案含原備份與當前的 before/after 清單，僅包含識別、摘要及相應狀態。由原授權身分使用私有收據進行唯讀查回，保留去敏核對證據。核准者在私有 proof JSON（0600）旁的 `evidence/`（0700）置放每份去敏證據，檔名為其 SHA-256，受控入口逐一驗檔。

proof JSON 必須包含以下欄位。無原未結列、對帳新增列及執行 journal 時，兩張對帳表可為空物件。

```json
{
  "runId": "<當次 run ID>",
  "backupId": "<備份 ID>",
  "backupManifestSha256": "<review 的備份 manifest 摘要>",
  "sourceFenced": true,
  "postBackupReconciled": true,
  "isolatedConfig": true,
  "fenceEvidenceSha256": "<停領、唯一復工 run、備份後變動及隔離重綁的證據摘要>",
  "items": {},
  "journals": {}
}
```

- items 以 `{db}/{table}/{id}` 為鍵，涵蓋每筆原未結記錄與對帳新增記錄。各值含 `before`（原 fingerprint，新增為 null）、`after`（當前 fingerprint）、`outcome`、`evidenceSha256`。原身分不得改變，原終態收據必須完整保留。outcome 為 terminal 時當前實際記錄必須終結。僅能確認原本從未派送、有相同原列摘要且仍可安全領件時才允許 never-dispatched。逾期或不明租約、未確認外部動作及其他未結收據會拒絕復工。
- journals 以原或當前執行 journal 相對路徑為鍵，需涵蓋兩份清單聯集，各值含 before、after（不存在為 null）、outcome（reconciled）及 evidenceSha256。原始檔案於備份與復原證據保留。
- proof 及其證據是具權維運者對外部事實的核准。腳本核對其摘要、身分、實際 DB 終態／未派送狀態與 journal，外部收據的語意由原授權對帳程序驗證。無法取得這些事實時維持停領。

復工命令只選擇已核准的單一 run。若選定還原目的 run，執行以下命令。

```sh
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" --resume "$PROOF_FILE" < "$CUSTODY_KEY_FILE"
```

若選定原來源 run，執行以下命令。

```sh
scripts/ops/v1.sh backup "$run_id" --resume "$backup_dir" "$PROOF_FILE" < "$CUSTODY_KEY_FILE"
```

再次驗 manifest、原掛載與資料庫身分、物件及 Vault 金鑰，核對 proof 及全部去敏證據後，封存停領識別與對帳核准於私有 journal。腳本先寫入 `recovery-released`，成功稽核落盤後才解除停領。確認 resume 成功且停領檔已解除，再對唯一核准的 run 執行 `scripts/release/local.sh up "$approved_run_id"`，從 state 的 `endpoints` 重取迴環埠。啟用來源、Agent、Runner 等仍依當前有效授權及隔離設定，先驗合成單與收據去重。

## 演練清理與驗收限制

- 對已確認可停的演練 run 執行 `scripts/release/local.sh stop "$test_run_id"`。此命令會保留容器、網路、掛載資料與私有狀態，停領檔也會保留。`local.sh` 只提供 `new`、`up`、`stop`。
- 發生異常、對帳未結、仍需復工或有其他使用者時保留現場。來源 run 內含備份，還原、對帳與保留需求結束前不得刪除。不可手動解除停領來清場。
- 演練驗收完成後，逐一比對 `private/state.json` 的資源 ID、`io.airedale.v1.run-id` 標籤及實際掛載來源。確認專屬且無人使用後，移除該次容器及網路，確認掛載解除，再清理該 run 的資料目錄、私有測試檔、一般日誌及暫存。保留共用實例、工具、映像與其他 run，禁止全域清除。

[復原工具測試](../../scripts/ops/recovery_test.py)與[停領閘門測試](../../scripts/release/test_local_recovery_hold.py)只能驗證局部行為。依[整併驗收矩陣](../tracking/acceptance-u.md)，仍須用同一凍結候選分驗直連與 DMZ 的新裝、同版復工、隔離還原、附件一致性、金鑰與授權、對帳防重送及失敗保留。複製離線包時須保留檔案模式，避免容器無法執行 dbcheck。Silo 本機還原與停領實測見[S9 紀錄](../tracking/devlog/ai-sdlc.md)。還原後解除停領與受控實站待驗。

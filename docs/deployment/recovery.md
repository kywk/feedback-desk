# V1 隔離備份與復原（T25）

依 [layout.json](../../deploy/v1/layout.json) 與[受控維運入口](operations.md)執行。全組合 `all` 包含 airedale、collie、receiver 三庫及兩個 S3 服務的三個私桶。其他組合只處理 layout 所列的完整服務集合。同版發行包、本機 Unix Docker、鎖版映像及已安裝的 Go 工具鏈為必要條件，密碼、封裝金鑰及服務原文均不得輸出到終端或公開報告。

## 停領及鎖順序

- `backup`、`restore`（包含 review、resume）依序以非阻塞方式取得 `private/local.lock`、`private/ops.lock`，持有至稽核及停領閘門處理完成。一般 `init` 仍只取得 ops.lock，因 local up 持有 local.lock 呼叫 init。
- 來源或目的 run 在停止業務程序／載入資料前，新建 `private/recovery-hold.json` 並落盤。檔案含 run、發行摘要、備份 ID、來源、動作及 request ID。
- 編排端的 `local up` 須在持有 local.lock 後、變更 phase、endpoints、失敗紀錄或操作 Docker 前，以 lstat 確認此路徑不存在。存在（含失效連結）或無法確認不存在，一律拒絕。local stop 仍可執行。runtime、Bridge、Runner、排程及任何受控手動啟動也須遵守停領。
- 停領時僅操作已驗證的當次容器與資源。維運者先凍結其他節點的領件、外部執行器及私有檔案寫入，保留節點上尚未移交的 journal 與停止證據。備份與還原均無外部查詢或送件。
- 過程失敗、稽核失敗或結果不明時保留停領檔、私有狀態、已建立的卷、dump 及紀錄。不得手動移除停領檔、重用部分還原的目的 run 或清除舊資源。

## 備份

維運者在所有 run 與備份目錄之外的受保護位置持有 32 隨機位元組的封裝金鑰（64 位小寫十六進位加換行）。私有檔 0600，與備份分開保管，可經受控秘密管理服務提供 stdin。首次產生可用 `openssl rand -hex 32` 寫入全新的私有檔。禁止把金鑰放在命令列、環境變數、備份或稽核。

```sh
unset GOROOT
backup_id=$(scripts/ops/v1.sh backup "$run_id" < "$CUSTODY_KEY_FILE")
backup_dir="$PWD/.feedback-desk/v1/$run_id/private/backups/$backup_id"
```

來源須為已完成逐庫初始化的 ready、stopped 或已解除停領的 run。驗發行完整 SHA、manifest、契約、映像、操作人、資源 ID 及卷建立時間。停業務容器後只保留／啟動基礎設施，再驗各庫 PostgreSQL 身分、Flyway V1、dbcheck 與角色。所有讀取使用該 run 內部資源。

備份目錄 0700，其下保留下列資料。

| 路徑 | 內容 |
| --- | --- |
| `db/{db}.dump` | PostgreSQL custom 格式全庫邏輯 dump，含 schema、ACL、Flyway 歷史、收據、租約、稽核及資料 |
| `objects/{bucket}/`、`objects/index.json` | 每個原有 key、大小、Content-Type、檔案 SHA-256 與完整物件位元組 |
| `files/collie/uploads/`、`files/collie/runner/` | 私有附件與本機修復工作資料 |
| `journal/run/`、`journal/audit/` | 原初始化識別、執行 journal、當次開始及歷史維運／編排稽核 |
| `journal/reconciliation.json` | 各表筆數、操作、工作、嘗試及收件收據的狀態、租約與身分／列摘要，加上執行 journal 摘要 |
| `config/index.json`、`config/release-manifest.json` | 封裝設定路徑索引與原發行清單 |
| `keys.enc` | AES-256-GCM 封裝的完整原設定、env、secrets、TLS、Compose、狀態、Vault MAC 與各歷史主金鑰 |
| `external-refs.json` | 外部秘密的組織、不可變版本參照、掛載路徑及以封裝金鑰派生的摘要 |
| `manifest.json` | 格式及 layout 版本、來源 run／資源、三庫身分、時間、request ID、完整檔案及目錄清單、摘要、主金鑰版本及 HMAC-SHA256 驗證碼 |

封裝與 manifest 使用不同派生金鑰。各桶目前依 V1 設定為未啟用版本控制的普通私桶，完整讀取所有物件，含未被資料庫引用的物件，並核對可用物件的資料庫參照。若發現版本控制、未完成 multipart、目錄標記、自訂標籤或超出 V1 寫入契約而無法保真的中繼資料，備份拒絕發布完成清單。私有檔案樹拒絕符號連結、硬連結及非一般檔案。外部版本值只由受控程序在記憶體核對，備份保留參照及摘要。

最後再核對停領、資料庫、物件摘要及檔案，完成後才發布 manifest。成功僅輸出備份 ID，來源維持停領，當次結束稽核在原 run 的 `evidence/ops.jsonl`。備份資料本身仍可能含私人案件、加密欄位與證據，整份目錄須受控傳輸及保存。

### MinIO 執行身分與 QA 種子資料

健康檢查以容器 root 使用 `/tmp/mc`。MinIO 服務程序與復原用的 `docker exec --user` 採本機 UID:GID。每次執行 `mc` 都以 `umask 077`、`mktemp -d` 另建私有設定目錄，成功後才匯出 `MC_CONFIG_DIR`，由 shell 在結束時清除。不得修改健康檢查目錄權限或停用 TLS 驗證。備份及還原用當次 run 的 S3 管理身分，分桶驗證則從 stdin 讀取各桶密碼覆寫 `MC_HOST_v1`。本機設定寫入失敗不能當作 S3 拒讀證據。

QA 可沿用 [MC_SCRIPT](../../scripts/ops/recovery.py)，以 `sh -ec "$MC_SCRIPT" sh "$bucket" "$service" ...` 傳入參數，stdin 依序送密碼一行和原始內容。鎖版 `mc pipe` 忽略 `--attr Content-Type=...`，預設寫入 `application/octet-stream`。建立文字測資時，先以桶帳號執行 `pipe "$target"`，再以相同帳號執行 `cp --attr Content-Type=text/plain "$target" "$target"`。用桶帳號 `cat` 讀回內容，從備份的 `objects/index.json` 核對 `contentType`。Collie 桶帳號執行 `mc stat` 會因列桶被拒，禁止為此增授權限。只對新建、未啟用版本控制的隔離物件操作。還原同樣補寫非預設類型，再核對內容與中繼資料。

## 還原

使用與來源相同 scenario、發行 SHA、manifest 摘要及映像的新隔離 run。目的地只能經 new 配置，尚無容器、初始化歷史、附件或使用過的卷。不得先執行 up。Collie 外部版本須由秘密管理者依 `external-refs.json` 將原版本掛載於目的 run 的 `private/config/vault-external/`，受控維運者須能以私有檔案驗其版本。若任何版本缺失或有變動，停止。

```sh
new_run_id=$(scripts/release/local.sh new all "$release_dir")
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" < "$CUSTODY_KEY_FILE"
```

1. 驗 manifest HMAC、完整清單及每個檔案／目錄摘要與權限，驗原始 init journal 身分、發行版本、加密封裝及外部版本。驗目的資源身分、卷空白、與來源不同的 run／卷／網路。
2. 建立停領檔。啟動目的基礎設施，逐庫確認空庫及不同於來源的 PostgreSQL system identifier，以全新密碼預建獨立 DB 角色及權限。以 pg_restore 單一交易、遇錯即停載入全庫。逐庫驗 Flyway、dbcheck、有效角色、筆數及收據列摘要。寫下目的庫專屬的 init.started 與 init.verified，保留來源識別於復原證據。
3. 初始化新私桶與獨立憑證，載入精確 key、位元組及 Content-Type，逐桶讀回摘要、核對 DB 物件參照、測試桶身分讀取及 Collie 跨桶拒絕。還原私有附件、本機修復檔及執行 journal。
4. 原設定解封於記憶體。新 run 沿用其新 DB、S3 及 TLS 身分；原相關憑證仍留在封裝備份。原業務設定與 scope env 欄位置於 `private/recovered-config/` 待受控重綁。啟用資料所需的原 Vault MAC 及各版本金鑰，唯讀核對當前及歷史內建封裝的可解密性與外部版本 MAC。原 init journal、稽核、manifest 與對帳清單保存在 `private/recovery-source/`。
5. 全部檢查成功後寫入 `private/journal/recovery/{backupId}-restore.json`，維持停領。API、Receiver、Worker、native、執行節點均未啟動。遇錯保留現場，另建全新 run 才可再次載入。

Vault 實際服務 UID 對外部版本的存取、授權操作、三庫與 S3 整體啟動仍由 V21/V22 驗證。離線金鑰查核不產生新的 Vault 操作或回傳解密原文。

## 對帳與復工

先決定唯一可復工的 run，確認其他副本與所有原執行節點已停止領件與對外寫入。若來源在備份後曾運作，須核對該時間點之後的所有外部副作用，將確認結果依原操作鍵、原租約、原事件及外部收據落入核准的對帳流程。結果不確定者交人工處理並保持停領。禁止為了通過閘門而改狀態、刪除舊收據、重新建 MR、重新送留言或重送外部工作。

在受控隔離環境完成對帳及必要設定重綁後，可產生私有對帳檢視。來源備份演練後要恢復原 run 時，使用對應的 backup 分支。

```sh
scripts/ops/v1.sh restore "$new_run_id" "$backup_dir" --review < "$CUSTODY_KEY_FILE"
scripts/ops/v1.sh backup "$run_id" --review "$backup_dir" < "$CUSTODY_KEY_FILE"
```

成功輸出 `{requestId}-review.json` 檔名，位於該 run 的 `private/journal/recovery/`。檔案含原備份與當前的 before/after 清單，僅包含識別、摘要及相應狀態。由原授權身分使用私有收據進行唯讀查回，保留去敏核對證據。核准者在私有 proof JSON（0600）旁的 `evidence/`（0700）置放每份去敏證據，檔名為其 SHA-256，受控入口逐一驗檔。

proof JSON 必須包含以下欄位。無未結列及執行 journal 時，兩張對帳表可為空物件。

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

- items 以 `{db}/{table}/{id}` 為鍵，涵蓋每筆原未結記錄與對帳新增記錄。各值含 `before`（原 fingerprint，新增為 null）、`after`（當前 fingerprint）、`outcome`、`evidenceSha256`。原身分不得改變，原終態收據必須完整保留。outcome 為 terminal 時當前實際記錄必須終結；僅能確認原本從未派送、有相同原列摘要且仍可安全領件時才允許 never-dispatched。逾期或不明租約、未確認外部動作及其他未結收據會拒絕復工。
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

再次驗 manifest、原卷與資料庫身分、物件及 Vault 金鑰，核對 proof 及全部去敏證據後，封存停領識別與對帳核准於私有 journal。成功稽核落盤後受控解除停領，phase 為 recovery-released。此時由維運者在已整合閘門的版本使用 local up，取得新的實際發布埠。啟用來源、Agent、Runner 等仍依當前有效授權及隔離設定，先驗合成單與收據去重。

## 本卡驗證邊界

`python3 -I scripts/ops/recovery_test.py -v` 使用新暫存私有資料驗加密封裝、歷史／外部秘密、錯誤摘要／身分拒絕、既有容器拒絕、停領檔及鎖與稽核、未結收據拒絕放行。鎖版 PostgreSQL 與 MinIO 的必要指令另以無網路、合成資料的臨時容器查核。

本卡基準的 local up 閘門由 R10 獨立卡接線。整合版才能進行全套 V21/V22 新隔離 run 備份、還原、實際角色及 Vault 授權、外部版本重掛、分桶、對帳及防重送驗收。保留原 run、失敗證據與新卷。完整驗收需由整合 QA 記錄實際版本及結果。

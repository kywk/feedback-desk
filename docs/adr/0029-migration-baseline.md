# W 系列後凍結 Flyway V1，後續採增量遷移

2027-01-01 核定。取代 [ADR 0022](0022-modular-airedale.md) 在重建期反覆整理單一 V1 的做法。主庫及 Receiver 各自維護版本歷史，保留獨立權限、結構指紋與拒絕未知歷史的要求。

## 已定版的起點

以 `c722af3dc1ff502892d06e20b6102881d56c5934` 為準。[建置檢查](../../scripts/build/flyway-baseline.test.mjs) 固定兩份檔案的位元組雜湊。Flyway checksum 和 manifest 的結構指紋各有用途，不能取代原始檔檢查。

| 資料庫 | 固定腳本 | Flyway checksum |
|---|---|---:|
| Airedale | [V1](../../services/airedale/db/migrations/V1__init.sql) | -1977506686 |
| Receiver | [V1](../../services/webhook-receiver/db/migrations/V1__init.sql) | -196038191 |

禁止修改已套用的 SQL、覆寫歷史校驗值或用 repair、clean、重新初始化略過不符。重建期的其他 V1 不屬於這條升級路徑，遇到時停止並保全現場。

## 後續變更

- 優先向後相容。公開 API、CLI、事件、收據與 Webhook 優先新增選填欄位，保留既有值和預設語意。不能避免 Breaking Change 時，先列出受影響版本、替代方式、遷移期及復原方案，取得核定並在發行說明標示。
- 每庫在自己的 migrations 目錄依序新增 `V2__描述.sql`、`V3__描述.sql`。只變更一庫時，另一庫不加空版本。先新增可共存的結構，分批回填並驗證，再於後續版本移除舊結構。
- 目前發行工具只接受單一 V1。第一次新增 V2 時，須同步調整 scripts/release 的封裝及清單、scripts/ops/v1.py、services/dbcheck 的歷史與指紋判定和部署文件。只允許已知且逐版校驗成功的前綴升級，應用啟動前核對完整目標歷史、結構、RLS 和最小權限。不可僅放寬版本檢查。
- 驗證空庫依序安裝與帶資料的前版升級得到相同結構。核對既有用戶端、資料、稽核與收據，再驗同版復工、缺版、校驗錯誤及超前版本拒絕。切換前備份並演練還原。回退使用相符版本及已驗證備份。

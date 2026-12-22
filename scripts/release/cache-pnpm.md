# pnpm 12.30.1 離線快取

發行腳本使用兩種不同版本的目錄。準備端先確認固定工具鏈、實體路徑及快取完整性，僅使用獲准的本機隔離副本。以下路徑相對於已備妥的專用目錄。

| 變數 | 根目錄 | 取用內容 |
| --- | --- | --- |
| AIREDALE_V1_PNPM_STORE | store | v11/files、v11/index.db |
| AIREDALE_V1_PNPM_CACHE | cache/pnpm | v12/metadata、v12/metadata-full |

也可分別指定到 v11、v12 子目錄。建置只讀來源，複製套件內容、SQLite 索引與兩份 metadata，不沿用驗證成功紀錄、專案註冊或認證設定。

在全新隔離原始碼副本，確認 TMPDIR、HOME、XDG 目錄及 pnpm store 均位於專案指定測試區後，可用以下方式驗證私人快取副本。STORE_COPY 與 CACHE_COPY 分別指向表中的根目錄。

```sh
unset GOROOT
PNPM_CONFIG_STORE_DIR="${STORE_COPY:?}" PNPM_CONFIG_CACHE_DIR="${CACHE_COPY:?}" \
  pnpm install --offline --frozen-lockfile
```

套件內容存在時，政策檢查仍可能需要完整發布時間。缺件即停止，保留錯誤與副本，交準備端依鎖檔補齊。禁止改寫 JSONL 或跳過政策。

R13 以 Python 3.13.15 及 pnpm 12.30.1 準備。若已安裝成功，私人副本仍報 ERR_PNPM_NO_OFFLINE_META，先在獲准連線的隔離準備端，用同版 git archive 和空白專用快取執行下列命令。額外檢查會取用完整發布資料。保留既有專案政策。

```sh
pnpm install --frozen-lockfile --ignore-scripts --config.trust-policy=no-downgrade
```

將這次 v12/metadata-full 和同版 v12/metadata 分別複製到全新種子目錄，保留原檔。以私人副本離線驗證，禁止沿用 lockfile-verified.jsonl。準備端與正式離線建置分開。

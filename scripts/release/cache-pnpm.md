# pnpm 12.31.0 離線種子

[正式建置](BUILD.md) 只讀取明確指定的本機快取，不回退到使用者的全域 store。使用同版 Node、pnpm 和相同鎖檔，預先備妥穩定、已完成寫入的專用副本。以下範例假設種子放在本樹 `local/seeds/`，三個變數都使用絕對路徑。

```sh
unset GOROOT
export AIREDALE_V1_PNPM_STORE="$PWD/local/seeds/store"
export AIREDALE_V1_PNPM_CACHE="$PWD/local/seeds/cache/pnpm"
export AIREDALE_V1_GO_MODCACHE="$PWD/local/seeds/go-mod"
```

| 根目錄 | 必要內容 |
| --- | --- |
| store | v11/files、v11/index.db |
| cache/pnpm | v12/metadata、v12/metadata-full |
| go-mod | cache/download |

前兩個變數也可直接指向 v11、v12 子目錄。腳本將套件內容、SQLite 索引及兩份 metadata 複製至全新的私人目錄，再執行 `pnpm install --offline --frozen-lockfile`，不帶入認證設定、專案註冊或 lockfile-verified.jsonl。

若出現 ERR_PNPM_NO_OFFLINE_META，應停止並由準備端核對完整發布時間與鎖檔。保留原種子，不修改驗證紀錄、不放寬政策、不連線補件。只驗來源時可用 `--check-inputs`，只驗 Go 時可用 `--cross-compile`。

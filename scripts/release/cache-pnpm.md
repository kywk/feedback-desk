# R10 離線 bootstrap 的 pnpm 快取

適用 a8920ed3fe397f8ee7099e1c86078c80535cf655 與 pnpm 11.25.0。
store 命中只代表套件內容可用。若一般 metadata 的修改時間太新，離線政策檢查仍可能需要完整發布時間。
本次缺 js-yaml@4.3.3 與 minimatch@5.1.9。快取需求會隨 registry 更新改變。

## 已有補齊的 v11 目錄

在全新原始碼副本操作。先依 README 備妥工具、獨立的 pnpm store 與 Go 模組快取副本。
將 CACHE_V11 指向已補齊的目錄（內含 metadata 與 metadata-full），STORE_COPY 指向私人 store 的 v11 上層。
只複製 metadata，不沿用 lockfile-verified.jsonl。

```sh
set -eu
unset GOROOT
umask 077
export XDG_CACHE_HOME="$(mktemp -d /private/tmp/airedale-cache.XXXXXX)"
mkdir -p "$XDG_CACHE_HOME/pnpm/v11"
cp -R "${CACHE_V11:?}/metadata" "$CACHE_V11/metadata-full" "$XDG_CACHE_HOME/pnpm/v11/"
PNPM_CONFIG_STORE_DIR="${STORE_COPY:?}" GOPROXY=off make bootstrap OFFLINE=1
```

確認有實際驗證 131 筆政策、重用 76 個套件、下載 0 個，且 make 成功。

## 需要重新取得兩份完整 metadata 時

僅在允許連線至官方 registry 的準備環境執行。以下合成專案讓 pnpm 為 optionalDependencies 取得完整 metadata。
只在空目錄建立暫存鎖檔。專案安裝仍使用原鎖檔與全部政策。

```sh
set -eu
unset GOROOT
umask 077
seed=$(mktemp -d /private/tmp/airedale-seed.XXXXXX)
(
  cd "$seed"
  printf '%s\n' '{"private":true,"optionalDependencies":{"js-yaml":"4.3.3","minimatch":"5.1.9"}}' > package.json
  env -i HOME="$seed" PATH="$PATH" CI=true XDG_CACHE_HOME="$seed/cache" \
    pnpm install --lockfile-only --no-frozen-lockfile --registry=https://registry.npmjs.org/
)
full=metadata-full/registry.npmjs.org
src="$seed/cache/pnpm/v11/$full"
test -s "$src/js-yaml.jsonl" && test -s "$src/minimatch.jsonl" || exit 1
CACHE_V11="$seed/reuse/pnpm/v11"
mkdir -p "$CACHE_V11"
cp -R "${BASE_V11:?}/metadata" "$BASE_V11/metadata-full" "$CACHE_V11/"
cp "$src/js-yaml.jsonl" "$src/minimatch.jsonl" "$CACHE_V11/$full/"
printf 'CACHE_V11=%s\n' "$CACHE_V11"
```

BASE_V11 為原始 pnpm v11 快取目錄。使用輸出的 CACHE_V11 依上節離線重驗。
若仍缺資料，保留錯誤與副本，核對鎖定版本及缺少的檔名。禁止改寫 JSONL 或跳過政策。
